package main

import (
	"context"
	"log"
	"net/http"

	"hw4kpo/internal/data"
	"hw4kpo/internal/httpx"
	"hw4kpo/internal/messaging"
	"hw4kpo/internal/orders"
)

func main() {
	if err := httpx.Run(func(ctx context.Context) (string, http.Handler, error) {
		db, err := data.Open(ctx, httpx.Env("DATABASE_URL", "postgres://market:market@localhost:5432/orders?sslmode=disable"))
		if err != nil {
			return "", nil, err
		}
		service := orders.New(db)
		broker := httpx.Env("AMQP_URL", "amqp://market:market@localhost:5672/")
		messaging.Start(ctx, broker, db, messaging.PaymentRequests, messaging.PaymentResults, service.ApplyPayment)
		return httpx.Env("ADDR", ":8081"), service.Handler(), nil
	}); err != nil {
		log.Fatal(err)
	}
}
