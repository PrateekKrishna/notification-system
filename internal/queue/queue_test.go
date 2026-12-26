package queue

import (
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestAttempt(t *testing.T) {
	cases := []struct {
		headers amqp.Table
		want    int
	}{
		{nil, 0},
		{amqp.Table{AttemptHeader: int32(2)}, 2},
		{amqp.Table{AttemptHeader: int64(3)}, 3},
		{amqp.Table{AttemptHeader: "junk"}, 0},
	}
	for _, c := range cases {
		if got := Attempt(c.headers); got != c.want {
			t.Errorf("Attempt(%v) = %d, want %d", c.headers, got, c.want)
		}
	}
}

func TestRetryQueuesAreDistinct(t *testing.T) {
	seen := map[string]bool{Main: true}
	for n := range RetryDelays {
		if name := RetryQueue(n); seen[name] {
			t.Errorf("duplicate queue name %q", name)
		} else {
			seen[name] = true
		}
	}
}
