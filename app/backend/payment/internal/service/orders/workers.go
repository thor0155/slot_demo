package orders

import (
	"time"

	"slotdemo/payment/internal/config"

	"github.com/thor0155/go-framework/ticker"
)

// CreditWorker retries paid orders that platform has not credited yet.
type CreditWorker struct{ *ticker.Loop }

func NewCreditWorker(cfg *config.Config, s *Service) *CreditWorker {
	return &CreditWorker{ticker.New("payment-credit-worker", cfg.CreditInterval, s.CreditDue)}
}

// ExpiryWorker settles orders still pending after the order TTL, once a
// minute: paid or failed if the provider says so, expired otherwise.
type ExpiryWorker struct{ *ticker.Loop }

func NewExpiryWorker(s *Service) *ExpiryWorker {
	return &ExpiryWorker{ticker.New("payment-expiry-worker", time.Minute, s.ExpireDue)}
}
