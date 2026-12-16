package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Enqueue(ctx context.Context, tx pgx.Tx, id string, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO outbox (id, body) VALUES ($1, $2)", id, body)
	return err
}

func relay(ctx context.Context, db *pgxpool.Pool, publisher publisher) error {
	for ctx.Err() == nil {
		sent, err := relayOne(ctx, db, publisher)
		if err != nil {
			return err
		}
		if !sent {
			if err := pause(ctx, 200*time.Millisecond); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

func relayOne(ctx context.Context, db *pgxpool.Pool, publisher publisher) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var sent bool
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var id string
		var body []byte
		err := tx.QueryRow(ctx, `
			SELECT id::text, body FROM outbox WHERE published_at IS NULL
			ORDER BY created_at, id LIMIT 1 FOR UPDATE SKIP LOCKED
		`).Scan(&id, &body)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		confirmCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if err := publisher.send(confirmCtx, id, body); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE outbox SET published_at = now() WHERE id = $1", id)
		sent = err == nil
		return err
	})
	return sent, err
}
