// Package callbacks tells providers of the balance changes made outside
// their rounds (docs/13-provider-integration.md, phase 4.6.4b).
//
// A ledger entry that is not a round's (a top-up, an admin adjustment) gets
// one callback per active provider with a callback URL that the player is
// linked to, written in the entry's transaction: the callback exists if and
// only if the change committed. A Worker then POSTs each one, signed with the
// provider's secret, and retries it with a growing delay until the provider
// answers 2xx or the callback expires.
//
// This is an outbox per provider rather than go-framework's outbox: that one
// hands messages over in order, so one provider that is down would hold back
// every other provider's callbacks.
package callbacks

import (
	"context"
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/pkg/providerapi"
	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/dao/callbackd"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService, NewWorker)

type Service struct {
	cfg       *config.Config
	mysql     db.MysqlDB
	dao       callbackd.CallbackDao
	providers providerd.ProviderDao
}

func NewService(cfg *config.Config, mysql db.MysqlDB, dao callbackd.CallbackDao, pd providerd.ProviderDao) *Service {
	return &Service{cfg: cfg, mysql: mysql, dao: dao, providers: pd}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// Enqueue writes the callbacks of ledger entry e inside its transaction tx.
// A round's entries get none: the provider playing the round has the answer
// of its own call.
func (s *Service) Enqueue(tx *gorm.DB, e *entity.LedgerEntry) error {
	if e.RefType == entity.RefRound {
		return nil
	}
	receivers, err := s.providers.Receivers(tx, e.UserID)
	if err != nil || len(receivers) == 0 {
		return err
	}
	payload, err := json.Marshal(providerapi.BalanceChanged{
		Event: providerapi.EventBalanceChanged, LedgerID: strconv.FormatUint(e.ID, 10),
		UserID: strconv.FormatUint(e.UserID, 10), Type: e.Type, Amount: e.Amount, BalanceAfter: e.BalanceAfter,
		RefType: e.RefType, RefID: e.RefID, CreatedAt: e.CreatedAt,
	})
	if err != nil {
		return errors.WithStack(err)
	}
	now := time.Now()
	list := make([]*entity.ProviderCallback, len(receivers))
	for i, p := range receivers {
		list[i] = &entity.ProviderCallback{ProviderCode: p.Code, LedgerID: e.ID, Payload: payload,
			Status: entity.CallbackPending, NextAttemptAt: now, ExpiresAt: now.Add(s.cfg.CallbackMaxAge), CreatedAt: now}
	}
	return s.dao.Add(tx, list)
}

// List lists a provider's latest callbacks; status "" for all.
func (s *Service) List(ctx context.Context, provider, status string, limit int) ([]*model.CallbackView, error) {
	list, err := s.dao.List(s.db(ctx), provider, status, limit)
	if err != nil {
		return nil, err
	}
	out := make([]*model.CallbackView, len(list))
	for i, c := range list {
		out[i] = model.NewCallbackView(c)
	}
	return out, nil
}

// Resend sends a failed callback again, for another CallbackMaxAge.
func (s *Service) Resend(ctx context.Context, provider string, id uint64) error {
	now := time.Now()
	ok, err := s.dao.Resend(s.db(ctx), provider, id, now, now.Add(s.cfg.CallbackMaxAge))
	if err != nil {
		return err
	}
	if !ok {
		return errorx.Errorf(errorx.ErrorCodeNotFound, "no failed callback with this id")
	}
	return nil
}
