// Package payments sells virtual credit packs through a payment provider
// (docs/03-payment.md). The order status change and the wallet credit happen
// in one transaction, and only a verified provider callback credits.
package payments

import (
	"context"
	"strconv"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/dao/paymentd"
	"slotdemo/game/internal/model"
	"slotdemo/game/internal/model/entity"
	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/notify"
	"slotdemo/game/internal/service/wallets"

	"github.com/google/wire"
	"github.com/thor0155/frameworks/db"
	"github.com/thor0155/frameworks/errorx"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(
	NewMockProvider,
	wire.Bind(new(Provider), new(*MockProvider)),
	NewService,
	NewExpiryWorker,
)

type Service struct {
	cfg      *config.PaymentConfig
	mysql    db.MysqlDB
	dao      paymentd.PaymentDao
	wallets  *wallets.Service
	provider Provider
	notifier *notify.Notifier
}

func NewService(cfg *config.Config, mysql db.MysqlDB, dao paymentd.PaymentDao, w *wallets.Service, p Provider, n *notify.Notifier) *Service {
	return &Service{cfg: &cfg.Payment, mysql: mysql, dao: dao, wallets: w, provider: p, notifier: n}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

func (s *Service) Provider() Provider { return s.provider }

// PackView is a top-up pack with credits in cents.
type PackView struct {
	Code    string `json:"code"`
	Price   int64  `json:"price"`
	Credits int64  `json:"credits"`
}

func (s *Service) Packs() []PackView {
	out := make([]PackView, len(s.cfg.Packs))
	for i, p := range s.cfg.Packs {
		out[i] = PackView{Code: p.Code, Price: p.Price, Credits: p.Credits * config.CreditCents}
	}
	return out
}

// Create opens a pending order and returns it with the provider's pay URL.
func (s *Service) Create(ctx context.Context, userID uint64, packCode string) (*model.OrderView, error) {
	pack, ok := s.cfg.FindPack(packCode)
	if !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "unknown pack")
	}
	now := time.Now()
	o := &entity.PaymentOrder{UserID: userID, PackCode: pack.Code, Amount: pack.Price, Credits: pack.Credits * config.CreditCents,
		Status: entity.OrderPending, Provider: s.provider.Name(), CreatedAt: now, UpdatedAt: now}
	if err := s.dao.Create(s.db(ctx), o); err != nil {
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

// HandleNotify applies a verified callback. Only pending orders change; a
// repeated callback is accepted without crediting again.
func (s *Service) HandleNotify(ctx context.Context, n *Notify) error {
	var credited *entity.LedgerEntry
	var userID uint64
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		o, err := s.dao.FindForUpdate(tx, n.OrderID)
		if err != nil {
			return err
		}
		if o == nil {
			return errorx.NotFoundError
		}
		if n.Amount != o.Amount {
			return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "amount mismatch")
		}
		if o.Status != entity.OrderPending {
			return nil // already settled (or expired): acknowledge, change nothing
		}
		if !n.Success {
			return s.dao.Update(tx, o.ID, map[string]any{"status": entity.OrderFailed, "provider_trade_no": n.TradeNo})
		}
		w, err := s.wallets.Lock(tx, o.UserID)
		if err != nil {
			return err
		}
		oid := strconv.FormatUint(o.ID, 10)
		if credited, err = s.wallets.Apply(tx, w, wallets.Change{Type: entity.LedgerDeposit, Amount: o.Credits,
			RefType: entity.RefPayment, RefID: oid, IdempotencyKey: "deposit:" + oid, Remark: o.PackCode}); err != nil {
			return err
		}
		userID = o.UserID
		return s.dao.Update(tx, o.ID, map[string]any{"status": entity.OrderPaid, "provider_trade_no": n.TradeNo, "paid_at": time.Now()})
	})
	if err == nil && credited != nil {
		s.notifier.Balance(ctx, userID, credited.BalanceAfter, protocol.ReasonDeposit, strconv.FormatUint(n.OrderID, 10))
	}
	return err
}
