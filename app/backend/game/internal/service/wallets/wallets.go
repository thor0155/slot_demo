// Package wallets is the only writer of player balances. Every change locks
// the wallet row, checks the balance, updates it and appends a ledger entry
// (with its outbox event) in the caller's transaction.
package wallets

import (
	"context"
	"strconv"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/dao/walletd"
	"slotdemo/game/internal/model"
	"slotdemo/game/internal/model/entity"
	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/events"
	"slotdemo/game/internal/service/notify"
	"slotdemo/pkg/apierr"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

type Service struct {
	mysql       db.MysqlDB
	dao         walletd.WalletDao
	events      *events.Writer
	notifier    *notify.Notifier
	signupBonus int64
}

func NewService(cfg *config.Config, mysql db.MysqlDB, dao walletd.WalletDao, ev *events.Writer, n *notify.Notifier) *Service {
	return &Service{mysql: mysql, dao: dao, events: ev, notifier: n, signupBonus: cfg.SignupBonus * config.CreditCents}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// Change is one balance change.
type Change struct {
	Type           string
	Amount         int64 // signed, cents
	RefType        string
	RefID          string
	IdempotencyKey string
	Operator       string
	Remark         string
}

// Lock returns the player's wallet locked FOR UPDATE, creating it with the
// signup bonus on first use.
//
// Insert first, then lock: a SELECT ... FOR UPDATE on a missing row takes a
// gap lock under REPEATABLE READ, and two such transactions deadlock on their
// INSERTs. An insert that hits the existing row locks it instead, so a
// concurrent first use waits for the creator to commit.
func (s *Service) Lock(tx *gorm.DB, userID uint64) (*entity.Wallet, error) {
	now := time.Now()
	created, err := s.dao.CreateIfMissing(tx, &entity.Wallet{UserID: userID, CreatedAt: now, UpdatedAt: now})
	if err != nil {
		return nil, err
	}
	w, err := s.dao.FindForUpdate(tx, userID)
	if err != nil {
		return nil, err
	}
	if w == nil {
		return nil, errorx.NotFoundError
	}
	if created && s.signupBonus > 0 {
		uid := strconv.FormatUint(userID, 10)
		if _, err := s.Apply(tx, w, Change{
			Type: entity.LedgerSignupBonus, Amount: s.signupBonus, RefType: entity.RefWallet, RefID: uid,
			IdempotencyKey: "signup:" + uid, Remark: "trial credits",
		}); err != nil {
			return nil, err
		}
	}
	return w, nil
}

// Apply changes the balance of w, which the caller holds locked (Lock), and
// writes the ledger entry and its event. A debit beyond the balance fails
// with InsufficientBalance. w.Balance is updated in place.
func (s *Service) Apply(tx *gorm.DB, w *entity.Wallet, c Change) (*entity.LedgerEntry, error) {
	balance := w.Balance + c.Amount
	if balance < 0 {
		return nil, apierr.InsufficientBalanceError
	}
	if err := s.dao.UpdateBalance(tx, w.UserID, balance); err != nil {
		return nil, err
	}
	e := &entity.LedgerEntry{
		UserID: w.UserID, Type: c.Type, Amount: c.Amount, BalanceAfter: balance, RefType: c.RefType, RefID: c.RefID,
		IdempotencyKey: c.IdempotencyKey, Operator: c.Operator, Remark: c.Remark, CreatedAt: time.Now(),
	}
	if err := s.dao.AddEntry(tx, e); err != nil {
		return nil, err
	}
	if err := s.events.LedgerEntry(tx, e); err != nil {
		return nil, err
	}
	w.Balance = balance
	return e, nil
}

// Get returns the player's wallet, creating it on first use.
func (s *Service) Get(ctx context.Context, userID uint64) (*model.WalletView, error) {
	w, err := s.dao.Find(s.db(ctx), userID)
	if err != nil {
		return nil, err
	}
	if w == nil {
		err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
			w, err = s.Lock(tx, userID)
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return model.NewWalletView(w), nil
}

// Ledger lists ledger entries, newest first.
func (s *Service) Ledger(ctx context.Context, f walletd.LedgerFilter) ([]*model.LedgerView, int64, error) {
	list, total, err := s.dao.ListEntries(s.db(ctx), f)
	if err != nil {
		return nil, 0, err
	}
	views := make([]*model.LedgerView, len(list))
	for i, e := range list {
		views[i] = model.NewLedgerView(e)
	}
	return views, total, nil
}

// DepositInput credits a paid top-up order (called by the payment service).
type DepositInput struct {
	UserID  uint64
	OrderID string
	Amount  int64 // cents, > 0
	Remark  string
}

// Deposit credits a paid order of the payment service once. The idempotency
// key is the order ID, so the payment service may retry until it gets an
// answer: a retry returns the first entry without crediting or pushing again,
// and the same order with a different player or amount is a conflict.
//
// The key prefix is "payment:", not "deposit:": before the payment service,
// game sold packs itself and its ledger still holds those deposits under
// "deposit:{id}". The payment service numbers its orders independently, so
// its order N must not be mistaken for an already credited old order N.
func (s *Service) Deposit(ctx context.Context, in DepositInput) (*model.LedgerView, error) {
	if in.Amount <= 0 {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "amount must be positive")
	}
	key := "payment:" + in.OrderID
	var entry *entity.LedgerEntry
	fresh := false
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		w, err := s.Lock(tx, in.UserID)
		if err != nil {
			return err
		}
		// checked under the wallet lock, so two concurrent retries cannot both apply
		if entry, err = s.dao.FindEntryByKey(tx, key); err != nil || entry != nil {
			return err
		}
		entry, err = s.Apply(tx, w, Change{
			Type: entity.LedgerDeposit, Amount: in.Amount, RefType: entity.RefPayment, RefID: in.OrderID,
			IdempotencyKey: key, Remark: in.Remark,
		})
		fresh = err == nil
		return err
	})
	if err != nil {
		return nil, err
	}
	if entry.UserID != in.UserID || entry.Amount != in.Amount {
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "order already credited with another player or amount")
	}
	if fresh {
		s.notifier.Balance(ctx, in.UserID, entry.BalanceAfter, protocol.ReasonDeposit, in.OrderID)
	}
	return model.NewLedgerView(entry), nil
}

// AdjustInput is an admin credit (positive) or debit (negative).
type AdjustInput struct {
	UserID         uint64
	Amount         int64
	Reason         string
	IdempotencyKey string
	Operator       string
}

// Adjust credits or debits a player on behalf of an admin. Retrying with the
// same idempotency key returns the first entry; reusing a key for a different
// adjustment is a conflict.
func (s *Service) Adjust(ctx context.Context, in AdjustInput) (*model.LedgerView, error) {
	if in.Amount == 0 {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "amount must not be zero")
	}
	key := "admin:" + in.IdempotencyKey
	var entry *entity.LedgerEntry
	fresh := false
	err := s.db(ctx).Transaction(func(tx *gorm.DB) error {
		w, err := s.Lock(tx, in.UserID)
		if err != nil {
			return err
		}
		// checked under the wallet lock, so two concurrent retries cannot both apply
		if entry, err = s.dao.FindEntryByKey(tx, key); err != nil || entry != nil {
			return err
		}
		entry, err = s.Apply(tx, w, Change{
			Type: entity.LedgerAdminAdjust, Amount: in.Amount, RefType: entity.RefAdmin, RefID: in.IdempotencyKey,
			IdempotencyKey: key, Operator: in.Operator, Remark: in.Reason,
		})
		fresh = err == nil
		return err
	})
	if err != nil {
		return nil, err
	}
	if entry.UserID != in.UserID || entry.Amount != in.Amount {
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "idempotency key already used for another adjustment")
	}
	if fresh {
		s.notifier.Balance(ctx, in.UserID, entry.BalanceAfter, protocol.ReasonAdminAdjust, strconv.FormatUint(entry.ID, 10))
	}
	return model.NewLedgerView(entry), nil
}
