// Package wallets is the only writer of player balances. Every change locks
// the wallet row, checks the balance, updates it and appends a ledger entry
// (with its outbox event) in one transaction. Every write is idempotent on a
// key the caller supplies, so callers retry until they get an answer.
//
// Those transactions run through db.Transaction, which runs one again when
// InnoDB rolls it back for a deadlock: concurrent first uses of a wallet (the
// insert in Lock, then the signup bonus with its outbox rows) can deadlock
// however the locks are ordered. They write only to the database, so running
// one again is safe.
package wallets

import (
	"context"
	"regexp"
	"strconv"
	"time"

	"slotdemo/pkg/apierr"
	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/dao/walletd"
	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/model/entity"
	"slotdemo/platform/internal/service/callbacks"
	"slotdemo/platform/internal/service/events"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

// refPattern is what callers may use as order IDs inside idempotency keys.
var refPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Service struct {
	mysql       db.MysqlDB
	dao         walletd.WalletDao
	events      *events.Writer
	callbacks   *callbacks.Service
	signupBonus int64
}

func NewService(cfg *config.Config, mysql db.MysqlDB, dao walletd.WalletDao, ev *events.Writer, cb *callbacks.Service) *Service {
	return &Service{mysql: mysql, dao: dao, events: ev, callbacks: cb, signupBonus: cfg.SignupBonus * config.CreditCents}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// Change is one balance change.
type Change struct {
	Type           string
	Amount         int64 // signed, cents
	RefType        string
	RefID          string
	GameCode       string // a round's entry: its game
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
// writes the ledger entry, its event and its provider callbacks. A debit beyond the balance fails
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
		GameCode: c.GameCode, IdempotencyKey: c.IdempotencyKey, Operator: c.Operator, Remark: c.Remark, CreatedAt: time.Now(),
	}
	if err := s.dao.AddEntry(tx, e); err != nil {
		return nil, err
	}
	if err := s.events.LedgerEntry(tx, e); err != nil {
		return nil, err
	}
	if err := s.callbacks.Enqueue(tx, e); err != nil {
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
		err = db.Transaction(s.db(ctx), func(tx *gorm.DB) error {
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

// once applies c to the player's wallet unless an entry with its key exists,
// and returns the entry either way. The key is checked under the wallet lock,
// so concurrent retries apply once.
func (s *Service) once(ctx context.Context, userID uint64, c Change) (e *entity.LedgerEntry, err error) {
	err = db.Transaction(s.db(ctx), func(tx *gorm.DB) error {
		w, err := s.Lock(tx, userID)
		if err != nil {
			return err
		}
		if e, err = s.dao.FindEntryByKey(tx, c.IdempotencyKey); err != nil || e != nil {
			return err
		}
		e, err = s.Apply(tx, w, c)
		return err
	})
	return e, err
}

// DepositInput credits a paid top-up order (called by the payment service).
type DepositInput struct {
	UserID  uint64
	OrderID string
	Amount  int64 // cents, > 0
	Remark  string
}

// Deposit credits a paid order of the payment service once. A retry returns
// the first entry; the same order with another player or amount is a conflict.
func (s *Service) Deposit(ctx context.Context, in DepositInput) (*model.LedgerView, error) {
	if in.Amount <= 0 {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "amount must be positive")
	}
	if !refPattern.MatchString(in.OrderID) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "order_id: 1-64 characters of [A-Za-z0-9_-]")
	}
	e, err := s.once(ctx, in.UserID, Change{
		Type: entity.LedgerDeposit, Amount: in.Amount, RefType: entity.RefPayment, RefID: in.OrderID,
		IdempotencyKey: "payment:" + in.OrderID, Remark: in.Remark,
	})
	if err != nil {
		return nil, err
	}
	if e.UserID != in.UserID || e.Amount != in.Amount {
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "order already credited with another player or amount")
	}
	return model.NewLedgerView(e), nil
}

// Adjustment kinds: a bonus is credits the operator gives away, which the
// reports count against NGR; a correction puts a balance right and is
// reported apart.
const (
	AdjustBonus      = "bonus"
	AdjustCorrection = "correction"
)

// AdjustInput is an admin credit (positive) or debit (negative).
type AdjustInput struct {
	UserID         uint64
	Kind           string // AdjustBonus or AdjustCorrection
	Amount         int64
	Reason         string
	IdempotencyKey string
	Operator       string
}

// Adjust credits or debits a player on behalf of an admin: a bonus (a
// credit only) or a correction. Retrying with the same idempotency key
// returns the first entry; reusing a key for a different adjustment is a
// conflict.
func (s *Service) Adjust(ctx context.Context, in AdjustInput) (*model.LedgerView, error) {
	if in.Amount == 0 {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "amount must not be zero")
	}
	typ := entity.LedgerAdminAdjust
	switch in.Kind {
	case AdjustBonus:
		if in.Amount < 0 {
			return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "a bonus is a credit")
		}
		typ = entity.LedgerBonus
	case AdjustCorrection:
	default:
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "kind: bonus or correction")
	}
	e, err := s.once(ctx, in.UserID, Change{
		Type: typ, Amount: in.Amount, RefType: entity.RefAdmin, RefID: in.IdempotencyKey,
		IdempotencyKey: "admin:" + in.IdempotencyKey, Operator: in.Operator, Remark: in.Reason,
	})
	if err != nil {
		return nil, err
	}
	if e.UserID != in.UserID || e.Amount != in.Amount || e.Type != typ {
		return nil, errorx.Errorf(errorx.ErrorCodeConflict, "idempotency key already used for another adjustment")
	}
	return model.NewLedgerView(e), nil
}
