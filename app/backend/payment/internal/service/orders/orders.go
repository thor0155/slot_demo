// Package orders sells virtual credit packs through a payment provider
// (docs/03-payment.md). Only a verified provider callback marks an order
// paid; the platform service then credits the wallet. That credit crosses
// services, so it cannot share the order's transaction: a paid order is
// retried (sync first, then by the credit worker) until platform confirms it,
// and platform's deposit is idempotent on the order ID.
package orders

import (
	"context"
	"strconv"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/dao/limitd"
	"slotdemo/payment/internal/dao/orderd"
	"slotdemo/payment/internal/model"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/payment/internal/service/platformclient"
	"slotdemo/pkg/apierr"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(
	NewMockProvider,
	wire.Bind(new(Provider), new(*MockProvider)),
	NewService,
	NewCreditWorker,
	NewExpiryWorker,
)

// creditBatch is how many paid orders one credit worker tick handles.
const creditBatch = 20

// expiryBatch is how many overdue pending orders one expiry tick queries.
const expiryBatch = 50

// maxBackoff caps the wait between credit attempts of one order.
const maxBackoff = 5 * time.Minute

type Service struct {
	cfg      *config.Config
	mysql    db.MysqlDB
	dao      orderd.OrderDao
	limits   limitd.LimitDao
	provider Provider
	wallets  platformclient.Wallets
	logger   *zap.Logger
	now      func() time.Time
}

func NewService(cfg *config.Config, mysql db.MysqlDB, dao orderd.OrderDao, ld limitd.LimitDao, p Provider, w platformclient.Wallets,
	logger *zap.Logger) *Service {
	return &Service{cfg: cfg, mysql: mysql, dao: dao, limits: ld, provider: p, wallets: w, logger: logger.Named("orders"), now: time.Now}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

func (s *Service) Provider() Provider { return s.provider }

func (s *Service) Packs() []model.PackView {
	out := make([]model.PackView, len(s.cfg.Packs))
	for i, p := range s.cfg.Packs {
		out[i] = model.PackView{Code: p.Code, Price: p.Price, Credits: p.Credits * config.CreditCents}
	}
	return out
}

// Create opens a pending order and returns it with the provider's pay URL.
// An order that would take the player past a deposit limit is refused
// (DepositLimitExceeded, docs/03-payment.md#deposit-limits).
func (s *Service) Create(ctx context.Context, userID uint64, packCode string) (*model.OrderView, error) {
	pack, ok := s.cfg.FindPack(packCode)
	if !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "unknown pack")
	}
	now := s.now()
	o := &entity.PaymentOrder{UserID: userID, PackCode: pack.Code, Amount: pack.Price, Credits: pack.Credits * config.CreditCents,
		Status: entity.OrderPending, Provider: s.provider.Name(), CreatedAt: now, UpdatedAt: now}
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		l, err := s.lockLimits(tx, userID, now)
		if err != nil {
			return err
		}
		if err := s.checkLimits(tx, l, pack.Price, now); err != nil {
			return err
		}
		return s.dao.Create(tx, o)
	})
	if err != nil {
		return nil, err
	}
	url, err := s.provider.CreatePayment(ctx, o)
	if err != nil {
		return nil, err
	}
	v := model.NewOrderView(o)
	v.PayURL = url
	return v, nil
}

// Get returns an order; with ownerID set, other players' orders are not found.
func (s *Service) Get(ctx context.Context, id, ownerID uint64) (*model.OrderView, error) {
	o, err := s.dao.FindByID(s.db(ctx), id)
	if err != nil {
		return nil, err
	}
	if o == nil || (ownerID != 0 && o.UserID != ownerID) {
		return nil, errorx.NotFoundError
	}
	return model.NewOrderView(o), nil
}

// Order returns the raw order (for the mock checkout page).
func (s *Service) Order(ctx context.Context, id uint64) (*entity.PaymentOrder, error) {
	o, err := s.dao.FindByID(s.db(ctx), id)
	if err == nil && o == nil {
		err = errorx.NotFoundError
	}
	return o, err
}

func (s *Service) List(ctx context.Context, userID uint64, offset, limit int) ([]*model.OrderView, int64, error) {
	list, total, err := s.dao.ListByUser(s.db(ctx), userID, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	views := make([]*model.OrderView, len(list))
	for i, o := range list {
		views[i] = model.NewOrderView(o)
	}
	return views, total, nil
}

// Search lists every player's orders for admin.
func (s *Service) Search(ctx context.Context, f orderd.Filter) ([]*model.AdminOrderView, int64, error) {
	list, total, err := s.dao.List(s.db(ctx), f)
	if err != nil {
		return nil, 0, err
	}
	views := make([]*model.AdminOrderView, len(list))
	for i, o := range list {
		views[i] = model.NewAdminOrderView(o)
	}
	return views, total, nil
}

// NotConfirmedError: the provider's records do not match the callback, which
// is then refused: a callback alone never marks an order paid.
var NotConfirmedError = errorx.Errorf(errorx.ErrorCodeInvalidRequest, "callback not confirmed by the provider")

// HandleNotify applies a signed callback once the provider confirms it.
// Only pending orders change; a repeated callback is accepted without a
// query or a change. The signature only shows who sent the callback: the
// order moves only when a query to the provider finds the same trade, so a
// forged or replayed callback (a leaked secret, say) moves no money. A paid
// order is credited right away; if platform cannot be reached it stays paid
// and the credit worker retries. The callback is acknowledged either way:
// crediting is our job, not the provider's.
func (s *Service) HandleNotify(ctx context.Context, n *Notify) error {
	o, err := s.dao.FindByID(s.db(ctx), n.OrderID)
	if err != nil {
		return err
	}
	if o == nil {
		return errorx.NotFoundError
	}
	if n.Amount != o.Amount {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "amount mismatch")
	}
	if o.Status != entity.OrderPending && o.Status != entity.OrderExpired {
		return nil // already settled: acknowledge, change nothing
	}
	// an expired order is asked about too: the player may have paid just as
	// it expired, and money taken must still be credited (settle)
	t, err := s.query(ctx, o)
	if err != nil {
		// 503: the provider sends the callback again later
		return apierr.ProviderUnavailableError
	}
	if !t.Confirms(n) {
		s.logger.Warn("callback not confirmed by the provider", zap.Uint64("order", o.ID),
			zap.String("claimed_trade", n.TradeNo), zap.String("provider_status", t.Status))
		return NotConfirmedError
	}
	return s.settle(ctx, o.ID, t)
}

// query asks the provider for the order's trade, within QueryTimeout.
func (s *Service) query(ctx context.Context, o *entity.PaymentOrder) (*Trade, error) {
	qctx, cancel := context.WithTimeout(ctx, s.cfg.QueryTimeout)
	defer cancel()
	t, err := s.provider.Query(qctx, o)
	if err != nil {
		s.logger.Warn("query provider", zap.Uint64("order", o.ID), zap.Error(err))
	}
	return t, err
}

// settle moves a pending order to what the provider's trade says, paid or
// failed (a trade of TradeNone changes nothing), and credits a paid one.
// An expired order the provider says was paid is a late payment: paid and
// credited all the same (the money was taken), and logged.
func (s *Service) settle(ctx context.Context, id uint64, t *Trade) error {
	if t.Status == TradeNone {
		return nil
	}
	var paid *entity.PaymentOrder
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		o, err := s.dao.FindForUpdate(tx, id)
		if err != nil {
			return err
		}
		late := o != nil && o.Status == entity.OrderExpired && t.Status == TradePaid
		if o == nil || (o.Status != entity.OrderPending && !late) || t.Amount != o.Amount {
			return nil // settled meanwhile, or a trade for another amount
		}
		if late {
			s.logger.Warn("payment after the order expired, crediting it", zap.Uint64("order", o.ID),
				zap.String("trade", t.TradeNo))
		}
		if t.Status == TradeFailed {
			return s.dao.Update(tx, o.ID, map[string]any{"status": entity.OrderFailed, "provider_trade_no": t.TradeNo})
		}
		now := s.now()
		// the lease keeps the credit worker off this order while we try now
		lease := now.Add(s.lease())
		if err := s.dao.Update(tx, o.ID, map[string]any{"status": entity.OrderPaid, "provider_trade_no": t.TradeNo,
			"paid_at": now, "next_credit_at": lease}); err != nil {
			return err
		}
		o.Status, o.PaidAt, o.NextCreditAt = entity.OrderPaid, &now, &lease
		paid = o
		return nil
	})
	if err != nil || paid == nil {
		return err
	}
	// not tied to the caller: a provider that hangs up must not cancel it
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.cfg.CreditTimeout)
	defer cancel()
	s.credit(cctx, paid)
	return nil
}

// ExpireDue settles the pending orders older than the order TTL (expiry
// worker): each is first queried, so an order paid at the provider whose
// callback never arrived is paid and credited rather than expired. One the
// provider has no payment for, or a trade for another amount (which settle
// would never accept), expires; one it cannot be asked about now is tried
// again on the next run.
func (s *Service) ExpireDue(ctx context.Context) {
	list, err := s.dao.ListPendingBefore(s.db(ctx), s.now().Add(-s.cfg.OrderTTL), expiryBatch)
	if err != nil {
		s.logger.Warn("list pending orders", zap.Error(err))
		return
	}
	for _, o := range list {
		if ctx.Err() != nil {
			return
		}
		t, err := s.query(ctx, o)
		if err != nil {
			continue
		}
		if t.Status != TradeNone && t.Amount != o.Amount {
			// the provider took another amount: settle never moves such an
			// order, so it expires; reconciliation reports the charge
			s.logger.Warn("provider trade for another amount, expiring the order", zap.Uint64("order", o.ID),
				zap.String("trade", t.TradeNo), zap.Int64("amount", o.Amount), zap.Int64("charged", t.Amount))
		} else if t.Status != TradeNone {
			s.logger.Info("pending order settled by query", zap.Uint64("order", o.ID), zap.String("status", t.Status))
			if err := s.settle(ctx, o.ID, t); err != nil {
				s.logger.Warn("settle order", zap.Uint64("order", o.ID), zap.Error(err))
			}
			continue
		}
		if _, err := s.dao.Expire(s.db(ctx), o.ID); err != nil {
			s.logger.Warn("expire order", zap.Uint64("order", o.ID), zap.Error(err))
		}
	}
}

// CreditDue credits the paid orders whose next attempt is due (credit worker).
func (s *Service) CreditDue(ctx context.Context) {
	list, err := s.dao.ClaimDue(s.db(ctx), s.now(), s.lease(), creditBatch)
	if err != nil {
		s.logger.Warn("claim paid orders", zap.Error(err))
		return
	}
	for _, o := range list {
		if ctx.Err() != nil {
			return // shutting down; the lease expires and the order is retried
		}
		s.credit(ctx, o)
	}
}

// credit asks platform to credit o once and records the outcome.
func (s *Service) credit(ctx context.Context, o *entity.PaymentOrder) {
	id := strconv.FormatUint(o.ID, 10)
	err := s.wallets.Deposit(ctx, o.UserID, id, o.Credits, o.PackCode)
	// record with a fresh context: the outcome must be saved even when ctx
	// has run out (e.g. platform answered just before the timeout)
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err == nil {
		if _, err := s.dao.MarkCredited(s.db(rctx), o.ID, s.now()); err != nil {
			// credited in platform but not marked here: the worker retries,
			// and platform answers the retry with the first entry
			s.logger.Warn("mark order credited", zap.String("order", id), zap.Error(err))
		}
		return
	}
	attempts := o.CreditAttempts + 1
	next := s.now().Add(Backoff(attempts))
	s.logger.Warn("credit order", zap.String("order", id), zap.Int("attempts", attempts), zap.Time("next", next), zap.Error(err))
	if rerr := s.dao.RecordCreditFailure(s.db(rctx), o.ID, attempts, next, err.Error()); rerr != nil {
		s.logger.Warn("record credit failure", zap.String("order", id), zap.Error(rerr))
	}
}

// lease is how long a claimed order is left alone: longer than one call.
func (s *Service) lease() time.Duration { return 2*s.cfg.CreditTimeout + time.Second }

// Backoff is the wait after the n-th failed credit attempt: 1s, 2s, 4s, …
// capped at 5 minutes.
func Backoff(n int) time.Duration {
	if n < 1 {
		n = 1
	}
	if n > 20 {
		return maxBackoff
	}
	return min(time.Second<<(n-1), maxBackoff)
}
