package payments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"hw4kpo/internal/domain"
	"hw4kpo/internal/httpx"
	"hw4kpo/internal/messaging"
)

var errBalanceLimit = errors.New("balance limit exceeded")

type Service struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) Service { return Service{db: db} }

func (s Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", httpx.Health)
	mux.HandleFunc("POST /accounts", s.create)
	mux.HandleFunc("GET /accounts/me", s.balance)
	mux.HandleFunc("POST /accounts/me/top-ups", s.topUp)
	return mux
}

func (s Service) create(w http.ResponseWriter, r *http.Request) {
	user, ok := httpx.User(w, r)
	if !ok {
		return
	}
	tag, err := s.db.Exec(r.Context(), "INSERT INTO accounts (user_id) VALUES ($1) ON CONFLICT DO NOTHING", user)
	if err != nil {
		httpx.DatabaseError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.Fail(w, http.StatusConflict, "account_exists", "У пользователя уже есть счёт.")
		return
	}
	w.Header().Set("Location", "/accounts/me")
	httpx.JSON(w, http.StatusCreated, domain.Account{UserID: user})
}

func (s Service) balance(w http.ResponseWriter, r *http.Request) {
	user, ok := httpx.User(w, r)
	if !ok {
		return
	}
	account := domain.Account{UserID: user}
	err := s.db.QueryRow(r.Context(), "SELECT balance FROM accounts WHERE user_id = $1", user).Scan(&account.Balance)
	if accountError(w, err) {
		return
	}
	httpx.JSON(w, http.StatusOK, account)
}

func (s Service) topUp(w http.ResponseWriter, r *http.Request) {
	user, ok := httpx.User(w, r)
	if !ok {
		return
	}
	var body struct {
		Amount int64 `json:"amount"`
	}
	if !httpx.Decode(w, r, &body) {
		return
	}
	if !domain.ValidAmount(body.Amount) {
		httpx.Fail(w, http.StatusBadRequest, "invalid_amount", "Укажите положительную целую сумму в копейках.")
		return
	}
	ctx := r.Context()
	account := domain.Account{UserID: user}
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		balance, err := lockBalance(ctx, tx, user)
		if err != nil {
			return err
		}
		if balance > domain.MaxAmount-body.Amount {
			return errBalanceLimit
		}
		account.Balance = balance + body.Amount
		_, err = tx.Exec(ctx, "UPDATE accounts SET balance = $1 WHERE user_id = $2", account.Balance, user)
		return err
	})
	if accountError(w, err) {
		return
	}
	httpx.JSON(w, http.StatusOK, account)
}

func accountError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "account_not_found", "Счёт не найден.")
	case errors.Is(err, errBalanceLimit):
		httpx.Fail(w, http.StatusConflict, "balance_limit", "Превышен допустимый баланс.")
	default:
		httpx.DatabaseError(w, err)
	}
	return true
}

func (s Service) Charge(ctx context.Context, id string, body []byte) error {
	var request domain.PaymentRequest
	if err := json.Unmarshal(body, &request); err != nil || !domain.ValidID(id) || !request.Valid() {
		return messaging.ErrInvalidMessage
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO inbox (order_id, event_id, user_id, amount)
			VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING
		`, request.OrderID, id, request.UserID, request.Amount)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		result, err := chargeAccount(ctx, tx, request)
		if err != nil {
			return err
		}
		resultID, err := domain.NewID()
		if err != nil {
			return err
		}
		return messaging.Enqueue(ctx, tx, resultID, result)
	})
}

func chargeAccount(ctx context.Context, tx pgx.Tx, request domain.PaymentRequest) (domain.PaymentResult, error) {
	result := domain.PaymentResult{PaymentRequest: request}
	balance, err := lockBalance(ctx, tx, request.UserID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		result.Reason = domain.NoAccount
	case err != nil:
		return result, err
	case balance < request.Amount:
		result.Reason = domain.InsufficientFunds
	default:
		result.Success = true
		_, err = tx.Exec(ctx, "UPDATE accounts SET balance = $1 WHERE user_id = $2", balance-request.Amount, request.UserID)
		return result, err
	}
	return result, nil
}

func lockBalance(ctx context.Context, tx pgx.Tx, user string) (int64, error) {
	var balance int64
	err := tx.QueryRow(ctx, "SELECT balance FROM accounts WHERE user_id = $1 FOR UPDATE", user).Scan(&balance)
	return balance, err
}
