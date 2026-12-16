package orders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hw4kpo/internal/domain"
	"hw4kpo/internal/httpx"
	"hw4kpo/internal/messaging"
)

const fields = "id::text, user_id, amount, description, status, reason, created_at, updated_at"

type Service struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) Service { return Service{db: db} }

func (s Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpx.Health)
	mux.HandleFunc("POST /orders", s.create)
	mux.HandleFunc("GET /orders", s.list)
	mux.HandleFunc("GET /orders/{id}", s.get)
	return mux
}

func (s Service) create(w http.ResponseWriter, r *http.Request) {
	user, ok := httpx.User(w, r)
	if !ok {
		return
	}
	var body struct {
		Amount      int64  `json:"amount"`
		Description string `json:"description"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	body.Description = strings.TrimSpace(body.Description)
	if !domain.ValidAmount(body.Amount) || !domain.ValidDescription(body.Description) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_order", "Укажите положительную целую сумму в копейках и описание до 500 символов.")
		return
	}
	id, err := domain.NewID()
	if err != nil {
		httpx.DatabaseError(w, err)
		return
	}
	var order domain.Order
	ctx := r.Context()
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var err error
		order, err = scanOrder(tx.QueryRow(ctx, `
			INSERT INTO orders (id, user_id, amount, description)
			VALUES ($1, $2, $3, $4) RETURNING `+fields, id, user, body.Amount, body.Description))
		if err != nil {
			return err
		}
		event := domain.PaymentRequest{OrderID: id, UserID: user, Amount: body.Amount}
		return messaging.Enqueue(ctx, tx, id, event)
	})
	if err != nil {
		httpx.DatabaseError(w, err)
		return
	}
	w.Header().Set("Location", "/orders/"+order.ID)
	httpx.JSON(w, http.StatusCreated, order)
}

func (s Service) list(w http.ResponseWriter, r *http.Request) {
	user, ok := httpx.User(w, r)
	if !ok {
		return
	}
	rows, err := s.db.Query(r.Context(), "SELECT "+fields+
		" FROM orders WHERE user_id = $1 ORDER BY created_at DESC, id DESC", user)
	if err != nil {
		httpx.DatabaseError(w, err)
		return
	}
	orders, err := pgx.CollectRows(rows, scanOrder)
	if err != nil {
		httpx.DatabaseError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, orders)
}

func (s Service) get(w http.ResponseWriter, r *http.Request) {
	user, ok := httpx.User(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !domain.ValidID(id) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_order_id", "Ожидается идентификатор заказа в формате UUID.")
		return
	}
	order, err := scanOrder(s.db.QueryRow(r.Context(),
		"SELECT "+fields+" FROM orders WHERE id = $1 AND user_id = $2", id, user))
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "order_not_found", "Заказ не найден.")
		return
	}
	if err != nil {
		httpx.DatabaseError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, order)
}

func (s Service) ApplyPayment(ctx context.Context, id string, body []byte) error {
	var event domain.PaymentResult
	if err := json.Unmarshal(body, &event); err != nil || !domain.ValidID(id) || !event.Valid() {
		return messaging.ErrInvalidMessage
	}
	status := domain.Finished
	var reason *string
	if !event.Success {
		status = domain.Cancelled
		reason = &event.Reason
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE orders SET status = $1, reason = $2, updated_at = clock_timestamp()
		WHERE id = $3 AND user_id = $4 AND amount = $5 AND status = 'NEW'
	`, status, reason, event.OrderID, event.UserID, event.Amount)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	var exists bool
	err = s.db.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM orders WHERE id = $1 AND user_id = $2 AND amount = $3 AND status = $4
		AND reason IS NOT DISTINCT FROM $5::text
	)`, event.OrderID, event.UserID, event.Amount, status, reason).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%w: result does not match order %s", messaging.ErrInvalidMessage, event.OrderID)
	}
	return nil
}

func scanOrder[T interface{ Scan(...any) error }](row T) (domain.Order, error) {
	var order domain.Order
	err := row.Scan(&order.ID, &order.UserID, &order.Amount, &order.Description, &order.Status,
		&order.Reason, &order.CreatedAt, &order.UpdatedAt)
	return order, err
}
