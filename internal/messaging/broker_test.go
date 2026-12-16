package messaging

import (
	"context"
	"errors"
	"testing"

	amqp "github.com/rabbitmq/amqp091-go"
)

type acknowledgement struct {
	action string
}

func (a *acknowledgement) Ack(uint64, bool) error {
	a.action = "ack"
	return nil
}

func (a *acknowledgement) Nack(uint64, bool, bool) error {
	a.action = "nack"
	return nil
}

func (a *acknowledgement) Reject(_ uint64, requeue bool) error {
	if requeue {
		a.action = "requeue"
	} else {
		a.action = "reject"
	}
	return nil
}

func TestProcessAcknowledgesOnlyCommittedOrRejectedMessages(t *testing.T) {
	unavailable := errors.New("database unavailable")
	for _, test := range []struct {
		name         string
		handlerError error
		wantError    error
		wantAction   string
	}{
		{"committed", nil, nil, "ack"},
		{"invalid message", ErrInvalidMessage, nil, "reject"},
		{"temporary database error", unavailable, unavailable, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			ack := &acknowledgement{}
			delivery := amqp.Delivery{Acknowledger: ack, MessageId: "payment-1", Body: []byte("body")}
			err := process(context.Background(), delivery, func(_ context.Context, id string, body []byte) error {
				if ack.action != "" || id != "payment-1" || string(body) != "body" {
					t.Fatalf("premature acknowledgement or incorrect delivery: %v, %q, %q", ack.action, id, body)
				}
				return test.handlerError
			})
			if !errors.Is(err, test.wantError) || ack.action != test.wantAction {
				t.Fatalf("got error %v and action %q, want %v and %q", err, ack.action, test.wantError, test.wantAction)
			}
		})
	}
}
