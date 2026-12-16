package main

import (
	"context"
	"log"
	"net/http"

	"hw4kpo/internal/gateway"
	"hw4kpo/internal/httpx"
)

func main() {
	if err := httpx.Run(func(_ context.Context) (string, http.Handler, error) {
		handler, err := gateway.New(
			httpx.Env("ORDERS_URL", "http://localhost:8081"),
			httpx.Env("PAYMENTS_URL", "http://localhost:8082"),
		)
		return httpx.Env("ADDR", ":8080"), handler, err
	}); err != nil {
		log.Fatal(err)
	}
}
