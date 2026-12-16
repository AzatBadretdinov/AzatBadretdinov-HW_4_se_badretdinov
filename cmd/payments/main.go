package main

import (
	"context"
	"log"
	"net/http"

	"hw4kpo/internal/data"
	"hw4kpo/internal/httpx"
	"hw4kpo/internal/messaging"
	"hw4kpo/internal/payments"
)

func main() {
	if err := httpx.Run(func(ctx context.Context) (string, http.Handler, error) {
		db, err := data.Open(ctx, httpx.Env("DATABASE_URL", "postgres://market:market@localhost:5432/payments?sslmode=disable"))
		if err != nil {
			return "", nil, err
		}
		service := payments.New(db)
		broker := httpx.Env("AMQP_URL", "amqp://market:market@localhost:5672/")
		messaging.Start(ctx, broker, db, messaging.PaymentResults, messaging.PaymentRequests, service.Charge)
		return httpx.Env("ADDR", ":8082"), service.Handler(), nil
	}); err != nil {
		log.Fatal(err)
	}
}
