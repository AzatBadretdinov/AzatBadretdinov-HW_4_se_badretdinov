package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"hw4kpo/internal/domain"
)

type Problem struct {
	Code    string `json:"error"`
	Message string `json:"message"`
}

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write HTTP response: %v", err)
	}
}

func Fail(w http.ResponseWriter, status int, code, message string) {
	JSON(w, status, Problem{Code: code, Message: message})
}

func DatabaseError(w http.ResponseWriter, err error) {
	log.Printf("database: %v", err)
	Fail(w, http.StatusServiceUnavailable, "database_unavailable", "Не удалось выполнить операцию с данными.")
}

func Health(w http.ResponseWriter, _ *http.Request) {
	JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func User(w http.ResponseWriter, r *http.Request) (string, bool) {
	values := r.Header.Values("X-User-ID")
	if len(values) == 1 {
		id := strings.TrimSpace(values[0])
		if domain.ValidUser(id) {
			return id, true
		}
	}
	Fail(w, http.StatusBadRequest, "invalid_user_id", "Передайте корректный X-User-ID.")
	return "", false
}

func Decode(w http.ResponseWriter, r *http.Request, dest any) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		Fail(w, http.StatusUnsupportedMediaType, "invalid_content_type", "Ожидается application/json.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(dest); err == nil {
		err = decoder.Decode(new(any))
		if err == io.EOF {
			return true
		}
	}
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		Fail(w, http.StatusRequestEntityTooLarge, "body_too_large", "Размер запроса ограничен 16 КиБ.")
		return false
	}
	Fail(w, http.StatusBadRequest, "invalid_json", "Проверьте поля и формат JSON.")
	return false
}

func Env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func Run(makeHandler func(context.Context) (string, http.Handler, error)) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	addr, handler, err := makeHandler(ctx)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second,
		IdleTimeout: 60 * time.Second,
	}
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	log.Printf("listening on %s", addr)
	select {
	case err = <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return fmt.Errorf("shutdown HTTP: %w", err)
		}
		return nil
	}
}
