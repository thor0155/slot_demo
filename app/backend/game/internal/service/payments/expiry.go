package payments

import (
	"context"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/dao/paymentd"

	"github.com/thor0155/frameworks/db"
	"github.com/thor0155/frameworks/ticker"
	"go.uber.org/zap"
)

// ExpiryWorker marks orders still pending after the order TTL as expired,
// once a minute; it runs as a lifecycle server.
type ExpiryWorker struct{ *ticker.Loop }

func NewExpiryWorker(cfg *config.Config, mysql db.MysqlDB, dao paymentd.PaymentDao, logger *zap.Logger) *ExpiryWorker {
	logger = logger.Named("payment-expiry")
	ttl := cfg.Payment.OrderTTL
	return &ExpiryWorker{ticker.New("payment-expiry-worker", time.Minute, func(ctx context.Context) {
		n, err := dao.ExpirePending(mysql.Session().WithContext(ctx), time.Now().Add(-ttl))
		if err != nil {
			logger.Warn("expire orders", zap.Error(err))
		} else if n > 0 {
			logger.Info("expired orders", zap.Int64("count", n))
		}
	})}
}
