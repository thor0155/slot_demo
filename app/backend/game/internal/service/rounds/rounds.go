// Package rounds serves round history to players (member center) and to
// admins (bet search, statistics).
package rounds

import (
	"context"
	"time"

	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/model"
	"slotdemo/game/internal/model/entity"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
)

var ProvideSet = wire.NewSet(NewService)

type Service struct {
	mysql db.MysqlDB
	dao   roundd.RoundDao
}

func NewService(mysql db.MysqlDB, dao roundd.RoundDao) *Service {
	return &Service{mysql: mysql, dao: dao}
}

// List returns rounds without their result details, newest first.
func (s *Service) List(ctx context.Context, f roundd.RoundFilter) ([]*model.RoundView, int64, error) {
	list, total, err := s.dao.List(s.mysql.Session().WithContext(ctx), f)
	if err != nil {
		return nil, 0, err
	}
	views := make([]*model.RoundView, len(list))
	for i, r := range list {
		views[i] = model.NewRoundView(r, false)
	}
	return views, total, nil
}

// Get returns one settled round with its full result. With ownerID set, a round of
// another player is reported as not found.
func (s *Service) Get(ctx context.Context, id, ownerID uint64) (*model.RoundView, error) {
	r, err := s.dao.FindByID(s.mysql.Session().WithContext(ctx), id)
	if err != nil {
		return nil, err
	}
	if r == nil || r.Status != entity.RoundSettled || (ownerID != 0 && r.UserID != ownerID) {
		return nil, errorx.NotFoundError
	}
	return model.NewRoundView(r, true), nil
}

// SummaryView adds derived figures to the totals.
type SummaryView struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	*roundd.Summary
	GGR int64   `json:"ggr"` // gross gaming revenue: bets - wins
	RTP float64 `json:"rtp"` // wins / bets (0 without bets)
}

func (s *Service) Summary(ctx context.Context, from, to time.Time) (*SummaryView, error) {
	sum, err := s.dao.Summary(s.mysql.Session().WithContext(ctx), from, to)
	if err != nil {
		return nil, err
	}
	v := &SummaryView{From: from, To: to, Summary: sum, GGR: sum.TotalBet - sum.TotalWin}
	if sum.TotalBet > 0 {
		v.RTP = float64(sum.TotalWin) / float64(sum.TotalBet)
	}
	return v, nil
}
