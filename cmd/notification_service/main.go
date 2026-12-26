package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/PrateekKrishna/notification-system/internal/models"
	"github.com/PrateekKrishna/notification-system/internal/queue"
	"github.com/PrateekKrishna/notification-system/internal/utils"
	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var logger = slog.New(slog.NewJSONHandler(os.Stdout, nil))
var redisClient *redis.Client

const (
	rateLimitPerMinute = 20
	rateLimitWindow    = time.Minute
)

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func main() {
	// --- Database Connection ---
	dsn := getEnv("DATABASE_URL", "host=localhost user=user password=password dbname=notifications_db port=5432 sslmode=disable")
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		panic("Failed to connect to database!")
	}
	// This service now needs to know about both tables.
	db.AutoMigrate(&models.NotificationLog{}, &models.Preference{})

	// --- RabbitMQ Connection ---
	rabbitmqURL := getEnv("RABBITMQ_URL", "amqp://user:password@localhost:5672/")
	conn, err := amqp.Dial(rabbitmqURL)
	utils.FailOnError(logger, err, "Failed to connect to RabbitMQ")
	defer conn.Close()
	ch, err := conn.Channel()
	utils.FailOnError(logger, err, "Failed to open a channel")
	defer ch.Close()
	utils.FailOnError(logger, queue.Declare(ch), "Failed to declare queues")
	utils.ExitOnClose(logger, conn, ch)

	// --- Redis Connection ---
	// Supports both full URL (redis://user:pass@host:port) and plain host:port
	redisURL := getEnv("REDIS_URL", "redis://localhost:6379")
	// If it's a plain host:port (local dev fallback), prefix it
	if len(redisURL) > 0 && redisURL[0] != 'r' {
		redisURL = "redis://" + redisURL
	}
	redisOpts, err := redis.ParseURL(redisURL)
	if err != nil {
		panic("Failed to parse REDIS_URL: " + err.Error())
	}
	redisClient = redis.NewClient(redisOpts)

	// --- Gin Router ---
	router := gin.Default()
	utils.FailOnError(logger, utils.TrustProxies(router), "Invalid TRUSTED_PROXIES")
	router.Use(cors.Default())
	v1 := router.Group("/v1")
	{
		v1.POST("/notifications", rateLimiter(), sendNotificationHandler(ch, db))
	}

	port := getEnv("PORT", "8082")
	logger.Info("Notification Service running", "port", port)
	router.Run(":" + port)
}

// sendNotificationHandler processes the request and publishes to RabbitMQ.
func sendNotificationHandler(ch *amqp.Channel, db *gorm.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var request models.NotificationRequest
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "user_id, recipient, message and a type of sms, email or whatsapp are required"})
			return
		}

		// 1. Check if the user exists AND has enabled the specific notification type.
		var preferenceCount int64
		err := db.Model(&models.Preference{}).
			Where("user_id = ? AND channel = ? AND enabled = ?", request.UserID, request.Type, true).
			Count(&preferenceCount).Error
		if err != nil {
			logger.Error("Failed to read preferences", "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process request"})
			return
		}
		if preferenceCount == 0 {
			logger.Warn("Validation failed: User has not opted-in for this notification type or does not exist", "user_id", request.UserID, "type", request.Type)
			c.JSON(http.StatusBadRequest, gin.H{"error": "User does not exist or has not enabled this notification type"})
			return
		}
		// 2. Create the log entry in the database (only if user is valid and has opted-in)
		logEntry := models.NotificationLog{
			UserID:    request.UserID,
			Type:      request.Type,
			Message:   request.Message,
			Recipient: request.Recipient,
			Status:    "PENDING",
		}
		result := db.Create(&logEntry)
		if result.Error != nil {
			logger.Error("Failed to save notification to DB", "error", result.Error)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process request"})
			return
		}

		// 3. Publish the ID to the queue
		queueMsg := models.QueueMessage{NotificationLogID: logEntry.ID}
		body, err := json.Marshal(queueMsg)
		if err != nil {
			logger.Error("Failed to marshal queue message", "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to process request"})
			return
		}

		err = ch.PublishWithContext(c.Request.Context(), "", queue.Main, false, false,
			amqp.Publishing{ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: body},
		)
		if err != nil {
			logger.Error("Failed to publish message to RabbitMQ", "error", err)
			db.Model(&logEntry).Update("Status", "FAILED")
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to publish notification"})
			return
		}

		logger.Info("Notification logged and queued successfully", "log_id", logEntry.ID)
		c.JSON(http.StatusAccepted, gin.H{"status": "Notification accepted", "log_id": logEntry.ID})
	}
}

// rateLimiter middleware for rate limiting.
func rateLimiter() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		// One counter per IP per minute. The window is part of the key, so a counter can never
		// outlive its window even if setting the expiry fails.
		window := time.Now().Unix() / int64(rateLimitWindow.Seconds())
		key := fmt.Sprintf("ratelimit:%s:%d", c.ClientIP(), window)

		count, err := redisClient.Incr(ctx, key).Result()
		if err != nil {
			logger.Error("Could not increment rate limit key", "error", err)
			c.AbortWithStatus(http.StatusInternalServerError)
			return
		}

		if count == 1 {
			redisClient.Expire(ctx, key, rateLimitWindow)
		}

		if count > rateLimitPerMinute {
			c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"error": "Too Many Requests"})
			return
		}

		c.Next()
	}
}
