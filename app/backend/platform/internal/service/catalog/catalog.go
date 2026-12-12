// Package catalog serves the lobby: the games platform offers and its
// announcements (docs/10-platform.md). Admins edit both through the internal
// API; players read them with their balance in one lobby call.
package catalog

import (
	"context"
	"time"

	"slotdemo/platform/internal/dao/catalogd"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/model/entity"
	"slotdemo/platform/internal/service/wallets"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

type Service struct {
	mysql     db.MysqlDB
	dao       catalogd.CatalogDao
	providers providerd.ProviderDao
	wallets   *wallets.Service
}

func NewService(mysql db.MysqlDB, dao catalogd.CatalogDao, pd providerd.ProviderDao, w *wallets.Service) *Service {
	return &Service{mysql: mysql, dao: dao, providers: pd, wallets: w}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

// Lobby returns what a player's lobby shows: the listed games, the
// announcements shown now and the player's balance.
func (s *Service) Lobby(ctx context.Context, userID uint64) (*model.LobbyView, error) {
	games, err := s.dao.ListGames(s.db(ctx), false)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	anns, err := s.dao.ListAnnouncements(s.db(ctx), &now)
	if err != nil {
		return nil, err
	}
	w, err := s.wallets.Get(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := &model.LobbyView{Games: make([]*model.LobbyGameView, len(games)),
		Announcements: make([]*model.LobbyAnnouncementView, len(anns)), Balance: w.Balance}
	for i, g := range games {
		out.Games[i] = model.NewLobbyGameView(g)
	}
	for i, a := range anns {
		out.Announcements[i] = model.NewLobbyAnnouncementView(a)
	}
	return out, nil
}

// FindGame returns the game, or nil when there is none.
func (s *Service) FindGame(ctx context.Context, code string) (*entity.Game, error) {
	return s.dao.FindGame(s.db(ctx), code)
}

// Games lists every game, hidden ones included.
func (s *Service) Games(ctx context.Context) ([]*model.GameView, error) {
	list, err := s.dao.ListGames(s.db(ctx), true)
	if err != nil {
		return nil, err
	}
	out := make([]*model.GameView, len(list))
	for i, g := range list {
		out[i] = model.NewGameView(g)
	}
	return out, nil
}

type GameInput struct {
	Provider  string
	Name      string
	Status    string
	Sort      int
	LaunchURL string
}

// GameOfAnotherProviderError: a game code is taken by another provider.
var GameOfAnotherProviderError = errorx.NewCodeError(errorx.ErrorCodeConflict, "game code taken by another provider")

// PutGame adds the game or replaces its name, status, sort and launch URL.
// The provider must exist; a game never moves to another provider.
func (s *Service) PutGame(ctx context.Context, code string, in GameInput) (*model.GameView, error) {
	if !entity.ValidGameCode(code) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "code: "+entity.GameCodeRule)
	}
	p, err := s.providers.Find(s.db(ctx), in.Provider)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "provider: not found")
	}
	old, err := s.dao.FindGame(s.db(ctx), code)
	if err != nil {
		return nil, err
	}
	if old != nil && old.ProviderCode != in.Provider {
		return nil, GameOfAnotherProviderError
	}
	now := time.Now()
	g := &entity.Game{Code: code, ProviderCode: in.Provider, Name: in.Name, Status: in.Status, Sort: in.Sort,
		LaunchURL: in.LaunchURL, CreatedAt: now, UpdatedAt: now}
	if err := s.dao.SaveGame(s.db(ctx), g); err != nil {
		return nil, err
	}
	saved, err := s.dao.FindGame(s.db(ctx), code)
	if err != nil {
		return nil, err
	}
	return model.NewGameView(saved), nil
}

// ProviderGames lists a provider's games.
func (s *Service) ProviderGames(ctx context.Context, provider string) ([]*model.ProviderGameView, error) {
	list, err := s.dao.ProviderGames(s.db(ctx), provider)
	if err != nil {
		return nil, err
	}
	out := make([]*model.ProviderGameView, len(list))
	for i, g := range list {
		out[i] = model.NewProviderGameView(g)
	}
	return out, nil
}

// RegisterGame is a provider adding or updating one of its own games: its
// name and launch URL. A new game is hidden until the platform lists it;
// the provider never changes a game's status or sort.
func (s *Service) RegisterGame(ctx context.Context, provider, code, name, launchURL string) (*model.ProviderGameView, error) {
	if !entity.ValidGameCode(code) {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "code: "+entity.GameCodeRule)
	}
	g, err := s.dao.FindGame(s.db(ctx), code)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	switch {
	case g == nil:
		g = &entity.Game{Code: code, ProviderCode: provider, Status: entity.GameHidden, CreatedAt: now}
	case g.ProviderCode != provider:
		return nil, GameOfAnotherProviderError
	}
	g.Name, g.LaunchURL, g.UpdatedAt = name, launchURL, now
	if err := s.dao.SaveGame(s.db(ctx), g); err != nil {
		return nil, err
	}
	return model.NewProviderGameView(g), nil
}

func (s *Service) DeleteGame(ctx context.Context, code string) error {
	ok, err := s.dao.DeleteGame(s.db(ctx), code)
	if err != nil {
		return err
	}
	if !ok {
		return errorx.Errorf(errorx.ErrorCodeNotFound, "game not found")
	}
	return nil
}

// Announcements lists every announcement, past and future ones included.
func (s *Service) Announcements(ctx context.Context) ([]*model.AnnouncementView, error) {
	list, err := s.dao.ListAnnouncements(s.db(ctx), nil)
	if err != nil {
		return nil, err
	}
	out := make([]*model.AnnouncementView, len(list))
	for i, a := range list {
		out[i] = model.NewAnnouncementView(a)
	}
	return out, nil
}

type AnnouncementInput struct {
	Text     string
	Sort     int
	StartsAt *time.Time
	EndsAt   *time.Time
	Operator string
}

func (in AnnouncementInput) check() error {
	if in.StartsAt != nil && in.EndsAt != nil && !in.EndsAt.After(*in.StartsAt) {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "ends_at must be after starts_at")
	}
	return nil
}

func (s *Service) CreateAnnouncement(ctx context.Context, in AnnouncementInput) (*model.AnnouncementView, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	now := time.Now()
	a := &entity.Announcement{Text: in.Text, Sort: in.Sort, StartsAt: in.StartsAt, EndsAt: in.EndsAt,
		Operator: in.Operator, CreatedAt: now, UpdatedAt: now}
	if err := s.dao.SaveAnnouncement(s.db(ctx), a); err != nil {
		return nil, err
	}
	return model.NewAnnouncementView(a), nil
}

// UpdateAnnouncement replaces every field of the announcement.
func (s *Service) UpdateAnnouncement(ctx context.Context, id uint64, in AnnouncementInput) (*model.AnnouncementView, error) {
	if err := in.check(); err != nil {
		return nil, err
	}
	a, err := s.dao.FindAnnouncement(s.db(ctx), id)
	if err != nil {
		return nil, err
	}
	if a == nil {
		return nil, errorx.Errorf(errorx.ErrorCodeNotFound, "announcement not found")
	}
	a.Text, a.Sort, a.StartsAt, a.EndsAt, a.Operator, a.UpdatedAt = in.Text, in.Sort, in.StartsAt, in.EndsAt, in.Operator, time.Now()
	if err := s.dao.SaveAnnouncement(s.db(ctx), a); err != nil {
		return nil, err
	}
	return model.NewAnnouncementView(a), nil
}

func (s *Service) DeleteAnnouncement(ctx context.Context, id uint64) error {
	ok, err := s.dao.DeleteAnnouncement(s.db(ctx), id)
	if err != nil {
		return err
	}
	if !ok {
		return errorx.Errorf(errorx.ErrorCodeNotFound, "announcement not found")
	}
	return nil
}
