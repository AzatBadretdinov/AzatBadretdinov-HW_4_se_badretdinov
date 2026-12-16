package domain

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxAmount int64 = 1_000_000_000_000_000

const (
	NewOrder          = "NEW"
	Finished          = "FINISHED"
	Cancelled         = "CANCELLED"
	NoAccount         = "NO_ACCOUNT"
	InsufficientFunds = "INSUFFICIENT_FUNDS"
)

var userID = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}._-]{0,63}$`)
var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type Order struct {
	ID          string    `json:"id"`
	UserID      string    `json:"user_id"`
	Amount      int64     `json:"amount"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Reason      *string   `json:"reason,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Account struct {
	UserID  string `json:"user_id"`
	Balance int64  `json:"balance"`
}

type PaymentRequest struct {
	OrderID string `json:"order_id"`
	UserID  string `json:"user_id"`
	Amount  int64  `json:"amount"`
}

type PaymentResult struct {
	PaymentRequest
	Success bool   `json:"success"`
	Reason  string `json:"reason,omitempty"`
}

func NewID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	bytes[6] = (bytes[6] & 0x0f) | 0x40
	bytes[8] = (bytes[8] & 0x3f) | 0x80
	s := hex.EncodeToString(bytes[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], nil
}

func ValidID(id string) bool { return uuid.MatchString(id) }

func ValidUser(id string) bool { return utf8.ValidString(id) && userID.MatchString(id) }

func ValidAmount(amount int64) bool { return amount > 0 && amount <= MaxAmount }

func ValidDescription(s string) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= 500 &&
		strings.IndexFunc(s, unicode.IsControl) == -1
}

func (request PaymentRequest) Valid() bool {
	return ValidID(request.OrderID) && ValidUser(request.UserID) && ValidAmount(request.Amount)
}

func (result PaymentResult) Valid() bool {
	if !result.PaymentRequest.Valid() {
		return false
	}
	if result.Success {
		return result.Reason == ""
	}
	return result.Reason == NoAccount || result.Reason == InsufficientFunds
}
