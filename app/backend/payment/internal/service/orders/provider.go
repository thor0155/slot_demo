package orders

import (
	"context"
	"net/http"

	"slotdemo/payment/internal/model/entity"
)

// Provider is a payment provider. Only the mock exists; a sandbox of a real
// provider (e.g. ECPay) would implement the same interface.
type Provider interface {
	Name() string
	// CreatePayment returns the URL the player is sent to.
	CreatePayment(ctx context.Context, order *entity.PaymentOrder) (payURL string, err error)
	// ParseNotify parses and verifies a provider callback.
	ParseNotify(r *http.Request) (*Notify, error)
	// AckBody is returned to the provider when a callback is accepted.
	AckBody() string
}

// Notify is a verified provider callback.
type Notify struct {
	OrderID uint64
	Amount  int64
	Success bool
	TradeNo string
}
