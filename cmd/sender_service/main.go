package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/PrateekKrishna/notification-system/internal/models"
	"github.com/PrateekKrishna/notification-system/internal/queue"
	"github.com/PrateekKrishna/notification-system/internal/utils"
	"github.com/joho/godotenv"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/twilio/twilio-go"
	twilioApi "github.com/twilio/twilio-go/rest/api/v2010"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Global variables for shared resources.
var logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
var twilioClient *twilio.RestClient
var db *gorm.DB
var dryRun bool
var httpClient = &http.Client{Timeout: 10 * time.Second}

// maxInFlight limits how many notifications are processed at once.
const maxInFlight = 20

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func main() {
	// Load environment variables from .env file (ignored if not present in production)
	godotenv.Load("../../.env")
	godotenv.Load(".env") // also try local .env for Docker builds

	// --- Database Connection ---
	dsn := getEnv("DATABASE_URL", "host=localhost user=user password=password dbname=notifications_db port=5432 sslmode=disable")
	var err error
	db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		panic("Failed to connect to database!")
	}
	// This ensures the notification_logs table exists.
	db.AutoMigrate(&models.NotificationLog{})

	dryRun = getEnv("DRY_RUN", "false") == "true"

	// Initialize the Twilio client.
	twilioClient = twilio.NewRestClient()

	// --- RabbitMQ Connection ---
	rabbitmqURL := getEnv("RABBITMQ_URL", "amqp://user:password@localhost:5672/")
	conn, err := amqp.Dial(rabbitmqURL)
	utils.FailOnError(logger, err, "Failed to connect to RabbitMQ")
	defer conn.Close()

	ch, err := conn.Channel()
	utils.FailOnError(logger, err, "Failed to open a channel")
	defer ch.Close()

	utils.FailOnError(logger, queue.Declare(ch), "Failed to declare queues")
	// Without a prefetch limit RabbitMQ hands over the whole backlog, one goroutine per message.
	utils.FailOnError(logger, ch.Qos(maxInFlight, 0, false), "Failed to set prefetch")
	utils.ExitOnClose(logger, conn, ch)

	// The URL this service uses to call the user preference service
	userPrefServiceURL := getEnv("USER_PREF_SERVICE_URL", "http://localhost:8081")

	// Start consuming messages from the queue.
	msgs, err := ch.Consume(queue.Main, "", false, false, false, false, nil)
	utils.FailOnError(logger, err, "Failed to register a consumer")

	logger.Info("Sender Service started. Waiting for messages.")

	// Use a channel to block the main function from exiting.
	forever := make(chan bool)

	// Start a goroutine to process messages from the queue.
	go func() {
		for d := range msgs {
			// Launch a new goroutine for each message to process them concurrently.
			go processMessage(ch, d, userPrefServiceURL)
		}
	}()

	// Block forever.
	<-forever
}

// errUnsupportedType marks failures that retrying cannot fix.
var errUnsupportedType = errors.New("unsupported notification type")

// processMessage handles a single message from the queue.
func processMessage(ch *amqp.Channel, d amqp.Delivery, userPrefServiceURL string) {
	var qm models.QueueMessage
	if err := json.Unmarshal(d.Body, &qm); err != nil {
		logger.Error("Failed to decode queue message", "error", err)
		d.Nack(false, false) // Discard malformed message.
		return
	}

	var logEntry models.NotificationLog
	if err := db.First(&logEntry, qm.NotificationLogID).Error; err != nil {
		logger.Error("Failed to load notification log", "log_id", qm.NotificationLogID, "error", err)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			d.Nack(false, false)
			return
		}
		retryOrFail(ch, d, &models.NotificationLog{Model: gorm.Model{ID: qm.NotificationLogID}}, err)
		return
	}
	// RabbitMQ delivers at least once, so a message can arrive again after it was handled.
	if logEntry.Status == "SENT" || logEntry.Status == "SKIPPED" {
		d.Ack(false)
		return
	}

	enabled, err := channelEnabled(userPrefServiceURL, logEntry.UserID, logEntry.Type)
	if err != nil {
		retryOrFail(ch, d, &logEntry, err)
		return
	}
	if !enabled {
		finish(d, &logEntry, "SKIPPED")
		return
	}
	if err := send(logEntry); err != nil {
		retryOrFail(ch, d, &logEntry, err)
		return
	}
	finish(d, &logEntry, "SENT")
}

// channelEnabled asks the user preference service whether the user still wants this channel.
func channelEnabled(baseURL, userID, channel string) (bool, error) {
	resp, err := httpClient.Get(baseURL + "/v1/users/" + url.PathEscape(userID) + "/preferences")
	if err != nil {
		return false, fmt.Errorf("user preference service: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil // no preferences means no opt-in
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("user preference service returned %d", resp.StatusCode)
	}
	var prefs []models.Preference
	if err := json.NewDecoder(resp.Body).Decode(&prefs); err != nil {
		return false, fmt.Errorf("user preference service: %w", err)
	}
	for _, p := range prefs {
		if p.Channel == channel && p.Enabled {
			return true, nil
		}
	}
	return false, nil
}

// retryOrFail parks the message in the next delay queue, or marks it FAILED once retries run out.
func retryOrFail(ch *amqp.Channel, d amqp.Delivery, logEntry *models.NotificationLog, cause error) {
	attempt := queue.Attempt(d.Headers)
	if attempt >= len(queue.RetryDelays) || errors.Is(cause, errUnsupportedType) {
		logger.Error("Giving up on notification", "log_id", logEntry.ID, "retries", attempt, "error", cause)
		finish(d, logEntry, "FAILED")
		return
	}
	logger.Warn("Send failed, will retry", "log_id", logEntry.ID, "retry", attempt+1,
		"delay", queue.RetryDelays[attempt].String(), "error", cause)
	db.Model(logEntry).Update("Status", "RETRYING")
	err := ch.Publish("", queue.RetryQueue(attempt), false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Headers:      amqp.Table{queue.AttemptHeader: int32(attempt + 1)},
		Body:         d.Body,
	})
	if err != nil {
		logger.Error("Failed to schedule retry", "log_id", logEntry.ID, "error", err)
		d.Nack(false, true)
		return
	}
	d.Ack(false)
}

func finish(d amqp.Delivery, logEntry *models.NotificationLog, status string) {
	if err := db.Model(logEntry).Update("Status", status).Error; err != nil {
		logger.Error("Failed to save status", "log_id", logEntry.ID, "status", status, "error", err)
	}
	logger.Info("Finished processing", "log_id", logEntry.ID, "status", status)
	d.Ack(false)
}

// --- Sender Functions ---

func send(n models.NotificationLog) error {
	if dryRun {
		// Lets a public demo run without messaging anyone. A recipient starting with "fail"
		// simulates a provider error so the retry path can be exercised.
		if strings.HasPrefix(n.Recipient, "fail") {
			return errors.New("dry run: simulated provider failure")
		}
		logger.Info("Dry run: not sending", "log_id", n.ID, "type", n.Type)
		return nil
	}
	switch n.Type {
	case "sms":
		return sendSMS(n)
	case "email":
		return sendEmail(n)
	case "whatsapp":
		return sendWhatsApp(n)
	}
	return errUnsupportedType
}

func sendSMS(n models.NotificationLog) error {
	params := &twilioApi.CreateMessageParams{}
	params.SetTo(n.Recipient)
	params.SetFrom(os.Getenv("TWILIO_PHONE_NUMBER"))
	params.SetBody(n.Message)
	_, err := twilioClient.Api.CreateMessage(params)
	return err
}

func sendWhatsApp(n models.NotificationLog) error {
	params := &twilioApi.CreateMessageParams{}
	params.SetTo("whatsapp:" + n.Recipient)
	params.SetFrom(os.Getenv("TWILIO_WHATSAPP_NUMBER"))
	params.SetBody(n.Message)
	_, err := twilioClient.Api.CreateMessage(params)
	return err
}

func sendEmail(n models.NotificationLog) error {
	from := os.Getenv("GMAIL_ADDRESS")
	password := os.Getenv("GMAIL_APP_PASSWORD")
	to := []string{n.Recipient}
	smtpHost := "smtp.gmail.com"
	smtpPort := "587"
	msg := emailMessage(from, n.Recipient, n.Message)
	auth := smtp.PlainAuth("", from, password, smtpHost)
	err := smtp.SendMail(smtpHost+":"+smtpPort, auth, from, to, msg)
	return err
}

var stripNewlines = strings.NewReplacer("\r", "", "\n", "")

// emailMessage builds the raw email. The recipient cannot add headers and the message cannot add HTML.
func emailMessage(from, to, message string) []byte {
	return []byte("From: " + stripNewlines.Replace(from) + "\r\n" +
		"To: " + stripNewlines.Replace(to) + "\r\n" +
		"Subject: A Notification from Your Project\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/html; charset=\"UTF-8\"\r\n\r\n" +
		"<html><body>" + html.EscapeString(message) + "</body></html>")
}
