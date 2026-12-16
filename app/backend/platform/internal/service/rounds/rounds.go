// Package rounds moves money for game rounds: a single settle call, or the
// debit, credit and rollback calls of the seamless wallet model (see
// docs/10-platform.md). Every call is idempotent: settle on its round ID,
// the others on their transaction ID. A retry answers what the first call
// did, and the same ID with other values is a conflict.
//
// Every call locks the player's wallet first and the round second, the same
// order everywhere, so calls of one player are serialised and cannot deadlock.
package rounds

import (
	"context"
	"regexp"
	"time"

	"slotdemo/pkg/apierr"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/dao/roundd"
	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/model/entity"
	"slotdemo/platform/internal/service/events"
	"slotdemo/platform/internal/service/wallets"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

// idPattern is what callers may use as round and transaction IDs. It has no
// ":", which keeps the IDs settle stores for itself apart from them.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type Service struct {
	mysql     db.MysqlDB
	dao       roundd.RoundDao
	wallets   *wallets.Service
	providers providerd.ProviderDao
	events    *events.Writer
}

func NewService(mysql db.MysqlDB, dao roundd.RoundDao, w *wallets.Service, pd providerd.ProviderDao, ev *events.Writer) *Service {
	return &Service{mysql: mysql, dao: dao, wallets: w, providers: pd, events: ev}
}

// PlayerNotLinkedError: the provider was never sent the player, or it was
// taken away from it.
var PlayerNotLinkedError = errorx.NewCodeError(errorx.ErrorCodeNotFound, "player not found")

// checkLink refuses, inside tx, a call of a provider on a player not linked
// to it. The link row stays locked FOR SHARE until tx ends, so an Unlink
// cannot slip between this check and the round tx creates.
func (s *Service) checkLink(tx *gorm.DB, provider string, userID uint64) error {
	if provider == "" {
		return nil
	}
	ok, err := s.providers.LinkedForShare(tx, provider, userID)
	if err != nil {
		return err
	}
	if !ok {
		return PlayerNotLinkedError
	}
	return nil
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

func conflict(msg string) error { return errorx.Errorf(errorx.ErrorCodeConflict, msg) }

func invalid(msg string) error { return errorx.Errorf(errorx.ErrorCodeInvalidRequest, msg) }

func checkIDs(gameCode string, ids ...string) error {
	if !entity.ValidGameCode(gameCode) {
		return invalid("game_code: " + entity.GameCodeRule)
	}
	for _, id := range ids {
		if !idPattern.MatchString(id) {
			return invalid("round_id, tx_id and ref_tx_id: 1-64 characters of [A-Za-z0-9_-]")
		}
	}
	return nil
}

// ledgerRef is the ledger reference of a round.
func ledgerRef(gameCode, roundID string) string { return gameCode + ":" + roundID }

// ---- settle ----

// SettleInput is one game round: what it charged and what it paid.
type SettleInput struct {
	UserID   uint64
	GameCode string
	RoundID  string // unique per game and stable across retries
	Bet      int64  // cents, >= 0 (0 for a free spin)
	Win      int64  // cents, >= 0
	Provider string // the calling provider, whose link to the player is checked; "" for none
}

func settleTxID(roundID, part string) string { return "settle:" + roundID + ":" + part }

// Settle debits the bet and credits the win of a round in one transaction and
// closes it, so a round is either fully settled or not at all. Every settled
// round is recorded, even one that moved no money: a retry answers the first
// settlement, and the same round with another player or amounts, or a round
// played with the other calls, is a conflict. An insufficient balance
// settles nothing, so the round can be settled later.
func (s *Service) Settle(ctx context.Context, in SettleInput) (*model.SettleView, error) {
	if in.Bet < 0 || in.Win < 0 {
		return nil, invalid("bet and win must not be negative")
	}
	if err := checkIDs(in.GameCode, in.RoundID); err != nil {
		return nil, err
	}
	ref := ledgerRef(in.GameCode, in.RoundID)
	var out *model.SettleView
	err := db.Transaction(s.db(ctx), func(tx *gorm.DB) error {
		w, err := s.wallets.Lock(tx, in.UserID)
		if err != nil {
			return err
		}
		if err := s.checkLink(tx, in.Provider, in.UserID); err != nil {
			return err
		}
		now := time.Now()
		r := &entity.Round{GameCode: in.GameCode, RoundID: in.RoundID, UserID: in.UserID, Status: entity.RoundClosed,
			Mode: entity.RoundModeSettle, Bet: in.Bet, Win: in.Win, BalanceAfter: w.Balance, CreatedAt: now, UpdatedAt: now}
		// Insert first, then read under lock (as in wallets.Lock): the unique
		// key makes a concurrent settlement of the same round, even for
		// another player, wait for this one and then see it.
		created, err := s.dao.CreateIfMissing(tx, r)
		if err != nil {
			return err
		}
		if !created {
			if r, err = s.dao.FindForUpdate(tx, in.GameCode, in.RoundID); err != nil {
				return err
			}
			if r == nil || r.Mode != entity.RoundModeSettle || r.UserID != in.UserID || r.Bet != in.Bet || r.Win != in.Win {
				return conflict("round already settled with another player or amounts")
			}
			out, err = s.settleView(tx, r) // a retry answers the first settlement
			return err
		}
		out = &model.SettleView{}
		for _, part := range []struct {
			name, txType, ledgerType string
			amount                   int64
		}{
			{"bet", entity.TxDebit, entity.LedgerBet, -in.Bet},
			{"win", entity.TxCredit, entity.LedgerPayout, in.Win},
		} {
			if part.amount == 0 {
				continue
			}
			txID := settleTxID(in.RoundID, part.name)
			e, err := s.wallets.Apply(tx, w, wallets.Change{Type: part.ledgerType, Amount: part.amount,
				RefType: entity.RefRound, RefID: ref, GameCode: in.GameCode, IdempotencyKey: "round:" + ref + ":" + part.name})
			if err != nil {
				return err
			}
			t := &entity.RoundTx{GameCode: in.GameCode, TxID: txID, RoundID: in.RoundID, UserID: in.UserID,
				Type: part.txType, Amount: abs(part.amount), Final: part.name == "win", LedgerID: e.ID,
				BalanceAfter: w.Balance, CreatedAt: now}
			if err := s.dao.AddTx(tx, t); err != nil {
				return err
			}
			if part.name == "bet" {
				out.BetEntry = model.ID(e.ID)
			} else {
				out.WinEntry = model.ID(e.ID)
			}
		}
		r.BalanceAfter = w.Balance
		out.Balance = w.Balance
		if err := s.dao.Save(tx, r); err != nil {
			return err
		}
		return s.events.RoundClosed(tx, r)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// settleView answers a settled round with the balance right after it and the
// ledger entries it wrote, not the current balance.
func (s *Service) settleView(tx *gorm.DB, r *entity.Round) (*model.SettleView, error) {
	v := &model.SettleView{Balance: r.BalanceAfter}
	for part, dst := range map[string]*string{"bet": &v.BetEntry, "win": &v.WinEntry} {
		t, err := s.dao.FindTx(tx, r.GameCode, settleTxID(r.RoundID, part))
		if err != nil {
			return nil, err
		}
		if t != nil && t.LedgerID != 0 {
			*dst = model.ID(t.LedgerID)
		}
	}
	return v, nil
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// ---- debit, credit, rollback ----

// TxInput is one debit, credit or rollback call.
type TxInput struct {
	UserID   uint64
	GameCode string
	RoundID  string
	TxID     string // unique per game and stable across retries
	Amount   int64  // cents: debit > 0, credit >= 0, unused by rollback
	Final    bool   // credit: close the round
	RefTxID  string // rollback: the debit to reverse
	Provider string // the calling provider, whose link to the player is checked; "" for none
}

// run locks the player's wallet, answers a retry of in.TxID from its stored
// answer (after same checks that it is the same call), and otherwise runs fn
// and stores the transaction fn returns.
func (s *Service) run(ctx context.Context, in TxInput, same func(*entity.RoundTx) bool,
	fn func(tx *gorm.DB, w *entity.Wallet) (*entity.RoundTx, error)) (*model.RoundTxView, error) {
	var out *entity.RoundTx
	err := db.Transaction(s.db(ctx), func(tx *gorm.DB) error {
		w, err := s.wallets.Lock(tx, in.UserID)
		if err != nil {
			return err
		}
		if err := s.checkLink(tx, in.Provider, in.UserID); err != nil {
			return err
		}
		prev, err := s.dao.FindTx(tx, in.GameCode, in.TxID)
		if err != nil {
			return err
		}
		if prev != nil {
			if prev.UserID != in.UserID || prev.RoundID != in.RoundID || !same(prev) {
				return conflict("tx_id already used for another call")
			}
			out = prev
			return nil
		}
		if out, err = fn(tx, w); err != nil {
			return err
		}
		out.GameCode, out.TxID, out.RoundID, out.UserID = in.GameCode, in.TxID, in.RoundID, in.UserID
		out.BalanceAfter, out.CreatedAt = w.Balance, time.Now()
		if err := s.dao.AddTx(tx, out); err != nil {
			if errors.Is(err, roundd.ErrDuplicate) {
				return conflict("tx_id already used for another call")
			}
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return model.NewRoundTxView(out), nil
}

// openRound returns the round of in locked for update, creating it open on
// first use. It must belong to the player and be played with these calls.
func (s *Service) openRound(tx *gorm.DB, in TxInput, w *entity.Wallet) (*entity.Round, error) {
	now := time.Now()
	r := &entity.Round{GameCode: in.GameCode, RoundID: in.RoundID, UserID: in.UserID, Status: entity.RoundOpen,
		Mode: entity.RoundModeTx, BalanceAfter: w.Balance, CreatedAt: now, UpdatedAt: now}
	created, err := s.dao.CreateIfMissing(tx, r)
	if err != nil || created {
		return r, err
	}
	if r, err = s.dao.FindForUpdate(tx, in.GameCode, in.RoundID); err != nil {
		return nil, err
	}
	if r == nil || r.UserID != in.UserID || r.Mode != entity.RoundModeTx {
		return nil, conflict("round belongs to another player or was settled")
	}
	return r, nil
}

// apply moves money for a call on round r and returns the ledger entry ID.
func (s *Service) apply(tx *gorm.DB, w *entity.Wallet, in TxInput, ledgerType string, amount int64) (uint64, error) {
	ref := ledgerRef(in.GameCode, in.RoundID)
	// A prefix of its own: under "round:" a tx_id could produce the same key
	// as a settle call ("round:{game}:{round_id}:bet" with round_id "tx").
	e, err := s.wallets.Apply(tx, w, wallets.Change{Type: ledgerType, Amount: amount, RefType: entity.RefRound,
		RefID: ref, GameCode: in.GameCode, IdempotencyKey: "roundtx:" + in.GameCode + ":" + in.TxID})
	if err != nil {
		return 0, err
	}
	return e.ID, nil
}

func (s *Service) saveRound(tx *gorm.DB, r *entity.Round, w *entity.Wallet) error {
	r.BalanceAfter, r.UpdatedAt = w.Balance, time.Now()
	return s.dao.Save(tx, r)
}

// Debit takes a bet. It opens the round if it is new. An insufficient balance
// writes nothing. A closed round, or a debit already rolled back (the rollback
// arrived first), is refused.
func (s *Service) Debit(ctx context.Context, in TxInput) (*model.RoundTxView, error) {
	if in.Amount <= 0 {
		return nil, invalid("amount must be positive")
	}
	if err := checkIDs(in.GameCode, in.RoundID, in.TxID); err != nil {
		return nil, err
	}
	same := func(t *entity.RoundTx) bool { return t.Type == entity.TxDebit && t.Amount == in.Amount }
	return s.run(ctx, in, same, func(tx *gorm.DB, w *entity.Wallet) (*entity.RoundTx, error) {
		rb, err := s.dao.FindRollbackOf(tx, in.GameCode, in.TxID)
		if err != nil {
			return nil, err
		}
		if rb != nil {
			return nil, apierr.TransactionRolledBackError
		}
		r, err := s.openRound(tx, in, w)
		if err != nil {
			return nil, err
		}
		if r.Status != entity.RoundOpen {
			return nil, apierr.RoundClosedError
		}
		ledgerID, err := s.apply(tx, w, in, entity.LedgerBet, -in.Amount)
		if err != nil {
			return nil, err
		}
		r.Bet += in.Amount
		if err := s.saveRound(tx, r, w); err != nil {
			return nil, err
		}
		return &entity.RoundTx{Type: entity.TxDebit, Amount: in.Amount, LedgerID: ledgerID}, nil
	})
}

// Credit pays a win; it is never refused for the balance. It opens the round
// if it is new (a free round has no debit), and Final closes it.
func (s *Service) Credit(ctx context.Context, in TxInput) (*model.RoundTxView, error) {
	if in.Amount < 0 {
		return nil, invalid("amount must not be negative")
	}
	if err := checkIDs(in.GameCode, in.RoundID, in.TxID); err != nil {
		return nil, err
	}
	same := func(t *entity.RoundTx) bool {
		return t.Type == entity.TxCredit && t.Amount == in.Amount && t.Final == in.Final
	}
	return s.run(ctx, in, same, func(tx *gorm.DB, w *entity.Wallet) (*entity.RoundTx, error) {
		r, err := s.openRound(tx, in, w)
		if err != nil {
			return nil, err
		}
		if r.Status != entity.RoundOpen {
			return nil, apierr.RoundClosedError
		}
		var ledgerID uint64
		if in.Amount > 0 {
			if ledgerID, err = s.apply(tx, w, in, entity.LedgerPayout, in.Amount); err != nil {
				return nil, err
			}
		}
		r.Win += in.Amount
		if in.Final {
			r.Status = entity.RoundClosed
		}
		if err := s.saveRound(tx, r, w); err != nil {
			return nil, err
		}
		if in.Final {
			if err := s.events.RoundClosed(tx, r); err != nil {
				return nil, err
			}
		}
		return &entity.RoundTx{Type: entity.TxCredit, Amount: in.Amount, Final: in.Final, LedgerID: ledgerID}, nil
	})
}

// Rollback reverses one debit of an open round and refunds it. A debit is
// rolled back once: rolling it back again answers the first rollback. A
// rollback of a debit platform has not seen (it may still be in flight) is
// recorded with no refund, and refuses that debit when it arrives.
func (s *Service) Rollback(ctx context.Context, in TxInput) (*model.RoundTxView, error) {
	if err := checkIDs(in.GameCode, in.RoundID, in.TxID, in.RefTxID); err != nil {
		return nil, err
	}
	same := func(t *entity.RoundTx) bool {
		return t.Type == entity.TxRollback && t.RefTxID != nil && *t.RefTxID == in.RefTxID
	}
	var first *entity.RoundTx // an earlier rollback of the same debit, under another tx_id
	view, err := s.run(ctx, in, same, func(tx *gorm.DB, w *entity.Wallet) (*entity.RoundTx, error) {
		prev, err := s.dao.FindRollbackOf(tx, in.GameCode, in.RefTxID)
		if err != nil {
			return nil, err
		}
		if prev != nil {
			if prev.UserID != in.UserID || prev.RoundID != in.RoundID {
				return nil, conflict("ref_tx_id was rolled back for another player or round")
			}
			first = prev
			return nil, errAnswered
		}
		debit, err := s.dao.FindTx(tx, in.GameCode, in.RefTxID)
		if err != nil {
			return nil, err
		}
		if debit != nil && (debit.Type != entity.TxDebit || debit.UserID != in.UserID || debit.RoundID != in.RoundID) {
			return nil, conflict("ref_tx_id is not a debit of this round")
		}
		r, err := s.openRound(tx, in, w)
		if err != nil {
			return nil, err
		}
		if r.Status != entity.RoundOpen {
			return nil, apierr.RoundClosedError
		}
		ref := in.RefTxID
		t := &entity.RoundTx{Type: entity.TxRollback, RefTxID: &ref}
		if debit != nil {
			if t.LedgerID, err = s.apply(tx, w, in, entity.LedgerBetRollback, debit.Amount); err != nil {
				return nil, err
			}
			t.Amount = debit.Amount
			r.Bet -= debit.Amount
		}
		if err := s.saveRound(tx, r, w); err != nil {
			return nil, err
		}
		return t, nil
	})
	if errors.Is(err, errAnswered) {
		return model.NewRoundTxView(first), nil
	}
	return view, err
}

// errAnswered ends a transaction that found its answer and has nothing to write.
var errAnswered = errors.New("answered by an earlier transaction")

// List lists a player's rounds, newest first: what the platform site shows as
// bet history. The game keeps each round's detail.
func (s *Service) List(ctx context.Context, f roundd.RoundFilter) ([]*model.RoundView, int64, error) {
	list, total, err := s.dao.List(s.db(ctx), f)
	if err != nil {
		return nil, 0, err
	}
	views := make([]*model.RoundView, len(list))
	for i, r := range list {
		views[i] = model.NewRoundView(r)
	}
	return views, total, nil
}
