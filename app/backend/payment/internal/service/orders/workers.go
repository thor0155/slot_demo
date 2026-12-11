package orders

import (
	"context"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/dao/orderd"

	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/ticker"
	"go.uber.org/zap"
)

// CreditWorker retries paid orders that platform has not credited yet.
type CreditWorker struct{ *ticker.Loop }

func NewCreditWorker(cfg *config.Config, s *Service) *CreditWorker {
	return &CreditWorker{ticker.New("payment-credit-worker", cfg.CreditInterval, s.CreditDue)}
}

// ExpiryWorker marks orders still pending after the order TTL as expired,
// once a minute.
type ExpiryWorker struct{ *ticker.Loop }

func NewExpiryWorker(cfg *config.Config, mysql db.MysqlDB, dao orderd.OrderDao, logger *zap.Logger) *ExpiryWorker {
	logger = logger.Named("payment-expiry")
	ttl := cfg.OrderTTL
	return &ExpiryWorker{ticker.New("payment-expiry-worker", time.Minute, func(ctx context.Context) {
		n, err := dao.ExpirePending(mysql.Session().WithContext(ctx), time.Now().Add(-ttl))
		if err != nil {
			logger.Warn("expire orders", zap.Error(err))
		} else if n > 0 {
			logger.Info("expired orders", zap.Int64("count", n))
		}
	})}
}
