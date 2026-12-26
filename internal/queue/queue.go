// Package queue holds the RabbitMQ topology shared by the publisher and the consumer.
package queue

import (
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	// Main is the queue the sender service consumes.
	Main = "notifications"
	// AttemptHeader counts how many retries a message has already had.
	AttemptHeader = "x-attempt"
)

// RetryDelays is the wait before each retry. A message that still fails after the last one is
// marked FAILED.
var RetryDelays = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}

// RetryQueue names the queue holding messages before retry n (starting at 0).
func RetryQueue(n int) string {
	return fmt.Sprintf("%s.retry.%s", Main, RetryDelays[n])
}

// Declare creates the main queue and one delay queue per retry. Nothing consumes the delay
// queues: when a message's TTL runs out RabbitMQ dead-letters it back to the main queue. Each
// delay has its own queue because RabbitMQ only expires messages from the head of a queue.
func Declare(ch *amqp.Channel) error {
	if _, err := ch.QueueDeclare(Main, true, false, false, false, nil); err != nil {
		return err
	}
	for n, delay := range RetryDelays {
		_, err := ch.QueueDeclare(RetryQueue(n), true, false, false, false, amqp.Table{
			"x-message-ttl":             delay.Milliseconds(),
			"x-dead-letter-exchange":    "",
			"x-dead-letter-routing-key": Main,
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Attempt reads the retry count from a message's headers.
func Attempt(headers amqp.Table) int {
	switch n := headers[AttemptHeader].(type) {
	case int32:
		return int(n)
	case int64:
		return int(n)
	}
	return 0
}
