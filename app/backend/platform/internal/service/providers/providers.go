// Package providers manages the game providers that bring games to the
// platform (docs/13-provider-integration.md): their codes, statuses and API
// secrets, which games are theirs and which players they may reach.
//
// A provider reaches a player's wallet only after that player opened one of
// its games: the launch token it redeems links the two. A provider's calls on
// a game that is not its own, or on a player it was never sent, are refused
// as not found, so one provider learns nothing about another's games or
// players.
package providers

import (
	"context"
	"time"

	"slotdemo/platform/internal/dao/catalogd"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/model/entity"
	"slotdemo/platform/internal/service/infra"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
	"gorm.io/gorm"
)

var ProvideSet = wire.NewSet(NewService)

// Secret lengths: a generated secret has 43 characters (32 random bytes).
const (
	MinSecretLen = 32
	MaxSecretLen = 128
)

var (
	GameNotFoundError   = errorx.NewCodeError(errorx.ErrorCodeNotFound, "game not found")
	PlayerNotFoundError = errorx.NewCodeError(errorx.ErrorCodeNotFound, "player not found")
)

type Service struct {
	mysql   db.MysqlDB
	dao     providerd.ProviderDao
	catalog catalogd.CatalogDao
	box     *infra.ProviderSecretBox
}

func NewService(mysql db.MysqlDB, dao providerd.ProviderDao, cat catalogd.CatalogDao, box *infra.ProviderSecretBox) *Service {
	return &Service{mysql: mysql, dao: dao, catalog: cat, box: box}
}

func (s *Service) db(ctx context.Context) *gorm.DB { return s.mysql.Session().WithContext(ctx) }

func (s *Service) List(ctx context.Context) ([]*model.ProviderView, error) {
	list, err := s.dao.List(s.db(ctx))
	if err != nil {
		return nil, err
	}
	out := make([]*model.ProviderView, len(list))
	for i, p := range list {
		out[i] = model.NewProviderView(p)
	}
	return out, nil
}

// Put adds the provider or replaces its name, status and callback URL.
func (s *Service) Put(ctx context.Context, code, name, status, callbackURL string) (*model.ProviderView, error) {
	if !entity.ValidGameCode(code) { // provider codes follow the game code rule
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "code: "+entity.GameCodeRule)
	}
	now := time.Now()
	if err := s.dao.Save(s.db(ctx), &entity.Provider{Code: code, Name: name, Status: status,
		CallbackURL: callbackURL, CreatedAt: now, UpdatedAt: now}); err != nil {
		return nil, err
	}
	p, err := s.dao.Find(s.db(ctx), code)
	if err != nil {
		return nil, err
	}
	return model.NewProviderView(p), nil
}

// SetSecret replaces the provider's API secret and returns it. An empty
// secret asks for a new random one; a given one is imported (it must be
// MinSecretLen to MaxSecretLen printable ASCII characters). The previous
// secret stops working at once.
func (s *Service) SetSecret(ctx context.Context, code, secret string) (string, error) {
	if secret == "" {
		t, err := security.RandomToken(32)
		if err != nil {
			return "", err
		}
		secret = t
	} else if !validSecret(secret) {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "secret: 32-128 printable ASCII characters")
	}
	sealed, err := s.box.Seal([]byte(secret))
	if err != nil {
		return "", err
	}
	ok, err := s.dao.SetSecret(s.db(ctx), code, sealed)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errorx.Errorf(errorx.ErrorCodeNotFound, "provider not found")
	}
	return secret, nil
}

func validSecret(s string) bool {
	if len(s) < MinSecretLen || len(s) > MaxSecretLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] <= ' ' || s[i] > '~' {
			return false
		}
	}
	return true
}

// Credential returns the secret of an active provider, or ok false when the
// provider is unknown, suspended or has no secret yet.
func (s *Service) Credential(ctx context.Context, code string) (secret string, ok bool, err error) {
	p, err := s.dao.Find(s.db(ctx), code)
	if err != nil || p == nil || p.Status != entity.ProviderActive || len(p.SecretEnc) == 0 {
		return "", false, err
	}
	b, err := s.box.Open(p.SecretEnc)
	if err != nil {
		return "", false, err
	}
	return string(b), true, nil
}

// Delete removes a provider that has no games left.
func (s *Service) Delete(ctx context.Context, code string) error {
	games, err := s.catalog.ProviderGames(s.db(ctx), code)
	if err != nil {
		return err
	}
	if len(games) > 0 {
		return errorx.Errorf(errorx.ErrorCodeConflict, "provider still has games")
	}
	ok, err := s.dao.Delete(s.db(ctx), code)
	if err != nil {
		return err
	}
	if !ok {
		return errorx.Errorf(errorx.ErrorCodeNotFound, "provider not found")
	}
	return nil
}

// Link records that the player opened one of the provider's games.
func (s *Service) Link(ctx context.Context, code string, userID uint64) error {
	return s.dao.Link(s.db(ctx), code, userID)
}

// CheckPlayer refuses a player the provider was never sent.
func (s *Service) CheckPlayer(ctx context.Context, code string, userID uint64) error {
	ok, err := s.dao.Linked(s.db(ctx), code, userID)
	if err != nil {
		return err
	}
	if !ok {
		return PlayerNotFoundError
	}
	return nil
}

// CheckGame refuses a game that is not the provider's. A game of the
// provider's is accepted whatever its status, so rounds started before it
// went into maintenance or was hidden can still be paid.
func (s *Service) CheckGame(ctx context.Context, code, gameCode string) error {
	g, err := s.catalog.FindGame(s.db(ctx), gameCode)
	if err != nil {
		return err
	}
	if g == nil || g.ProviderCode != code {
		return GameNotFoundError
	}
	return nil
}

// OpenRoundsError: unlinking would leave the provider unable to finish the
// player's open rounds (credit and rollback need the link).
var OpenRoundsError = errorx.NewCodeError(errorx.ErrorCodeConflict, "player has open rounds on this provider's games")

// Unlink takes a player away from a provider: its calls on that player are
// refused again until the player opens one of its games. A player with open
// rounds on the provider's games is refused: the provider must finish them
// first, or their bets could be neither paid nor refunded.
func (s *Service) Unlink(ctx context.Context, code string, userID uint64) error {
	open, err := s.dao.OpenRounds(s.db(ctx), code, userID)
	if err != nil {
		return err
	}
	if open > 0 {
		return OpenRoundsError
	}
	ok, err := s.dao.Unlink(s.db(ctx), code, userID)
	if err != nil {
		return err
	}
	if !ok {
		return PlayerNotFoundError
	}
	return nil
}

func (s *Service) TestPlayers(ctx context.Context) ([]*model.TestPlayerView, error) {
	list, err := s.dao.TestPlayers(s.db(ctx))
	if err != nil {
		return nil, err
	}
	out := make([]*model.TestPlayerView, len(list))
	for i, p := range list {
		out[i] = model.NewTestPlayerView(p)
	}
	return out, nil
}

// PutTestPlayer marks a player account as one kept for testing.
func (s *Service) PutTestPlayer(ctx context.Context, userID uint64, operator, note string) error {
	return s.dao.PutTestPlayer(s.db(ctx), &entity.TestPlayer{UserID: userID, Operator: operator, Note: note, CreatedAt: time.Now()})
}

func (s *Service) DeleteTestPlayer(ctx context.Context, userID uint64) error {
	ok, err := s.dao.DeleteTestPlayer(s.db(ctx), userID)
	if err != nil {
		return err
	}
	if !ok {
		return PlayerNotFoundError
	}
	return nil
}
