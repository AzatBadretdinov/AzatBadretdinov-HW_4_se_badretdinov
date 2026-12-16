package messaging

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	PaymentRequests = "market.payment.requested"
	PaymentResults  = "market.payment.completed"
)

var ErrInvalidMessage = errors.New("invalid message")

type Handler func(context.Context, string, []byte) error

type publisher struct {
	channel  *amqp.Channel
	returned <-chan amqp.Return
	queue    string
}

func Start(ctx context.Context, address string, db *pgxpool.Pool, outgoing, incoming string, handle Handler) {
	go retry(ctx, address, "outbox "+outgoing, func(channel *amqp.Channel) error {
		if err := channel.Confirm(false); err != nil {
			return err
		}
		p := publisher{channel: channel, returned: channel.NotifyReturn(make(chan amqp.Return, 1)), queue: outgoing}
		return relay(ctx, db, p)
	})
	go retry(ctx, address, "consumer "+incoming, func(channel *amqp.Channel) error {
		return consume(ctx, channel, incoming, handle)
	})
}

func retry(ctx context.Context, address, worker string, run func(*amqp.Channel) error) {
	for ctx.Err() == nil {
		err := connect(address, run)
		if ctx.Err() != nil {
			return
		}
		log.Printf("%s: %v; retrying", worker, err)
		if pause(ctx, time.Second) != nil {
			return
		}
	}
}

func connect(address string, run func(*amqp.Channel) error) error {
	conn, err := amqp.DialConfig(address, amqp.Config{
		Heartbeat: 10 * time.Second,
		Dial: func(network, address string) (net.Conn, error) {
			connection, err := net.DialTimeout(network, address, 3*time.Second)
			if err != nil {
				return nil, err
			}
			if err := connection.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
				connection.Close()
				return nil, err
			}
			return connection, nil
		},
	})
	if err != nil {
		return err
	}
	defer func() { _ = conn.CloseDeadline(time.Now().Add(2 * time.Second)) }()
	channel, err := conn.Channel()
	if err != nil {
		return err
	}
	for _, name := range []string{PaymentRequests, PaymentResults} {
		if _, err := channel.QueueDeclare(name+".dead", true, false, false, false, nil); err != nil {
			return err
		}
		params := amqp.Table{"x-dead-letter-exchange": "", "x-dead-letter-routing-key": name + ".dead"}
		if _, err := channel.QueueDeclare(name, true, false, false, false, params); err != nil {
			return err
		}
	}
	return run(channel)
}

func (p publisher) send(ctx context.Context, id string, body []byte) error {
	confirm, err := p.channel.PublishWithDeferredConfirmWithContext(ctx, "", p.queue, true, false, amqp.Publishing{
		MessageId: id, ContentType: "application/json", DeliveryMode: amqp.Persistent, Body: body,
	})
	if err != nil {
		return err
	}
	ok, err := confirm.WaitContext(ctx)
	if err != nil {
		return err
	}
	select {
	case returned, open := <-p.returned:
		if !open {
			return errors.New("broker channel closed")
		}
		return fmt.Errorf("message %s was returned: %s", returned.MessageId, returned.ReplyText)
	default:
	}
	if !ok {
		return errors.New("broker did not confirm delivery")
	}
	return nil
}

func consume(ctx context.Context, channel *amqp.Channel, queue string, handle Handler) error {
	if err := channel.Qos(1, 0, false); err != nil {
		return err
	}
	deliveries, err := channel.Consume(queue, "", false, false, false, false, nil)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case delivery, ok := <-deliveries:
			if !ok {
				return errors.New("broker closed deliveries")
			}
			if err := process(ctx, delivery, handle); err != nil {
				return err
			}
		}
	}
}

func process(ctx context.Context, delivery amqp.Delivery, handle Handler) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	err := handle(ctx, delivery.MessageId, delivery.Body)
	if errors.Is(err, ErrInvalidMessage) {
		log.Printf("reject message %q: %v", delivery.MessageId, err)
		return delivery.Reject(false)
	}
	if err != nil {
		return fmt.Errorf("handle message %s: %w", delivery.MessageId, err)
	}
	return delivery.Ack(false)
}

func pause(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
