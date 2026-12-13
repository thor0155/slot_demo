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
	// Query asks the provider what it recorded for the order: a callback is
	// trusted only once the provider confirms it this way.
	Query(ctx context.Context, order *entity.PaymentOrder) (*Trade, error)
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

// Trade statuses a query answers.
const (
	TradePaid   = "paid"
	TradeFailed = "failed"
	TradeNone   = "none" // the provider has no payment for the order (yet)
)

// Trade is the provider's record of an order's payment, from a query.
type Trade struct {
	Status  string
	Amount  int64
	TradeNo string
}

// Confirms reports whether the trade is what the callback n claims.
func (t *Trade) Confirms(n *Notify) bool {
	want := TradeFailed
	if n.Success {
		want = TradePaid
	}
	return t.Status == want && t.Amount == n.Amount && t.TradeNo == n.TradeNo
}
