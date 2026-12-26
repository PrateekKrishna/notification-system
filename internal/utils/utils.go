package utils

import (
	"log/slog"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	amqp "github.com/rabbitmq/amqp091-go"
)

func FailOnError(logger *slog.Logger, err error, msg string) {
	if err != nil {
		logger.Error(msg, "error", err)
		panic(err)
	}
}

// ExitOnClose stops the process when RabbitMQ drops the connection or channel. Neither recovers by
// itself, so exiting lets the platform restart the service instead of leaving it running but idle.
func ExitOnClose(logger *slog.Logger, conn *amqp.Connection, ch *amqp.Channel) {
	connClosed := conn.NotifyClose(make(chan *amqp.Error, 1))
	chClosed := ch.NotifyClose(make(chan *amqp.Error, 1))
	go func() {
		var reason *amqp.Error
		select {
		case reason = <-connClosed:
		case reason = <-chClosed:
		}
		logger.Error("RabbitMQ connection lost, exiting", "reason", reason)
		os.Exit(1)
	}()
}

// TrustProxies sets which proxies may supply the client IP through X-Forwarded-For. Gin trusts
// everyone by default, which lets a caller dodge the rate limit by inventing IP addresses.
// TRUSTED_PROXIES is a comma-separated list of IPs or CIDRs; empty means trust none.
// CLIENT_IP_HEADER names a header the hosting platform always sets to the visitor's IP, such as
// X-Real-IP on Railway. It takes priority. Only set it where callers cannot supply it themselves.
func TrustProxies(router *gin.Engine) error {
	router.TrustedPlatform = strings.TrimSpace(os.Getenv("CLIENT_IP_HEADER"))

	var proxies []string
	for _, p := range strings.Split(os.Getenv("TRUSTED_PROXIES"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			proxies = append(proxies, p)
		}
	}
	return router.SetTrustedProxies(proxies)
}
