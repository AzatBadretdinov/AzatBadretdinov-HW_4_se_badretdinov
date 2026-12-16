package gateway

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	"hw4kpo/internal/httpx"
)

func New(ordersURL, paymentsURL string) (http.Handler, error) {
	orders, err := proxy(ordersURL, "orders")
	if err != nil {
		return nil, err
	}
	payments, err := proxy(paymentsURL, "payments")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpx.Health)
	mux.Handle("/orders", orders)
	mux.Handle("/orders/", orders)
	mux.Handle("/accounts", payments)
	mux.Handle("/accounts/", payments)
	return mux, nil
}

func proxy(address, service string) (*httputil.ReverseProxy, error) {
	target, err := url.Parse(address)
	if err != nil || target.Host == "" || target.Scheme != "http" {
		return nil, fmt.Errorf("invalid %s service URL", service)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialContext = (&net.Dialer{Timeout: 3 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = 8 * time.Second
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log.Printf("%s: %v", service, err)
			var timeout net.Error
			if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
				httpx.Fail(w, http.StatusGatewayTimeout, "service_timeout", "Истекло время ожидания сервиса "+service+".")
				return
			}
			httpx.Fail(w, http.StatusBadGateway, "service_unavailable", "Сервис "+service+" недоступен.")
		},
	}, nil
}
