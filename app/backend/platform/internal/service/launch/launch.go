// Package launch opens games for players (docs/11-platform-web.md): the
// platform site asks for a launch URL carrying a one-time token, and the game
// redeems that token here to learn who the player is.
//
// A token is random, lives 60 seconds in Redis and works once. It keeps the
// token version (tv) of the player JWT that asked for it, and redeeming it is
// refused once auth has moved that version on (ban, password change, sign-out
// everywhere), so a launch asked for with a stolen access token stops working
// with the rest of that player's tokens.
package launch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strconv"
	"time"

	"slotdemo/pkg/apierr"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/model/entity"
	"slotdemo/platform/internal/service/catalog"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/redis/go-redis/v9"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
)

var ProvideSet = wire.NewSet(NewService)

const (
	// keyPrefix + the SHA-256 of the token: a copy of Redis holds no usable token.
	keyPrefix = "platform:launch:"
	TokenTTL  = 60 * time.Second
	// TestTokenTTL is how long a test launch works: it is handed to the
	// provider, another organisation, before it is used.
	TestTokenTTL = time.Hour
)

// Langs are the languages a launch can ask the game to show.
var Langs = []string{"en", "zh-TW"}

// Ticket is what a launch token stands for.
type Ticket struct {
	UserID       string `json:"user_id"`
	TokenVersion uint32 `json:"tv"`
	GameCode     string `json:"game_code"`
	Lang         string `json:"lang"`
}

type Service struct {
	mysql     db.MysqlDB
	rdb       db.RedisDB
	catalog   *catalog.Service
	providers providerd.ProviderDao
	versions  authx.TokenVersionStore
}

func NewService(mysql db.MysqlDB, rdb db.RedisDB, cat *catalog.Service, pd providerd.ProviderDao, versions authx.TokenVersionStore) *Service {
	return &Service{mysql: mysql, rdb: rdb, catalog: cat, providers: pd, versions: versions}
}

func key(token string) string {
	sum := sha256.Sum256([]byte(token))
	return keyPrefix + hex.EncodeToString(sum[:])
}

// playable returns the game if it can be launched now.
func (s *Service) playable(ctx context.Context, code string) (*entity.Game, error) {
	g, err := s.catalog.FindGame(ctx, code)
	if err != nil {
		return nil, err
	}
	switch {
	case g == nil || g.Status == entity.GameHidden || g.LaunchURL == "":
		return nil, errorx.Errorf(errorx.ErrorCodeNotFound, "game not found")
	case g.Status == entity.GameMaintenance:
		return nil, apierr.MaintenanceError
	}
	// a suspended provider's games stay listed but cannot be opened
	p, err := s.providers.Find(s.mysql.Session().WithContext(ctx), g.ProviderCode)
	if err != nil {
		return nil, err
	}
	if p == nil || p.Status != entity.ProviderActive {
		return nil, apierr.MaintenanceError
	}
	return g, nil
}

// Launch issues a launch token for the player, who signed in with token
// version tv, and returns the game's launch URL carrying it.
func (s *Service) Launch(ctx context.Context, userID uint64, tv uint32, code, lang string) (*model.LaunchView, error) {
	g, err := s.playable(ctx, code)
	if err != nil {
		return nil, err
	}
	return s.issue(ctx, g, userID, tv, lang, TokenTTL)
}

// TestLaunch issues a launch for a test player chosen by an admin, so a
// provider can test a game before it is listed (onboarding step 4): the
// game may be hidden or in maintenance, but its provider must be active.
// The token keeps the player's current token version, works once like any
// launch token, and lives TestTokenTTL.
func (s *Service) TestLaunch(ctx context.Context, userID uint64, code, lang string) (*model.LaunchView, error) {
	g, err := s.catalog.FindGame(ctx, code)
	if err != nil {
		return nil, err
	}
	if g == nil || g.LaunchURL == "" {
		return nil, errorx.Errorf(errorx.ErrorCodeNotFound, "game not found")
	}
	p, err := s.providers.Find(s.mysql.Session().WithContext(ctx), g.ProviderCode)
	if err != nil {
		return nil, err
	}
	if p == nil || p.Status != entity.ProviderActive {
		return nil, apierr.MaintenanceError
	}
	tv, found, err := s.versions.GetVersion(ctx, strconv.FormatUint(userID, 10))
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errorx.Errorf(errorx.ErrorCodeNotFound, "player not found")
	}
	return s.issue(ctx, g, userID, tv, lang, TestTokenTTL)
}

func (s *Service) issue(ctx context.Context, g *entity.Game, userID uint64, tv uint32, lang string, ttl time.Duration) (*model.LaunchView, error) {
	code := g.Code
	u, err := url.Parse(g.LaunchURL)
	if err != nil {
		return nil, errors.Wrapf(err, "launch url of %s", code)
	}
	token, err := security.RandomToken(32)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(Ticket{UserID: strconv.FormatUint(userID, 10), TokenVersion: tv, GameCode: code, Lang: lang})
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if err := s.rdb.Client().Set(ctx, key(token), b, ttl).Err(); err != nil {
		return nil, errors.WithStack(err)
	}
	q := u.Query()
	q.Set("launch", token)
	q.Set("lang", lang)
	u.RawQuery = q.Encode()
	return &model.LaunchView{URL: u.String(), ExpiresIn: int(ttl.Seconds())}, nil
}

// Redeem uses up a launch token. An unknown, used or expired token, and one
// whose player's token version has moved on, is InvalidToken. The game's
// status was checked at launch, a minute at most before; game enforces its
// own maintenance on every spin.
func (s *Service) Redeem(ctx context.Context, token string) (*Ticket, error) {
	raw, err := s.rdb.Client().GetDel(ctx, key(token)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, errorx.InvalidTokenError
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var t Ticket
	if err := json.Unmarshal(raw, &t); err != nil {
		return nil, errors.WithStack(err)
	}
	current, found, err := s.versions.GetVersion(ctx, t.UserID)
	if err != nil {
		return nil, err
	}
	if !found || current != t.TokenVersion {
		return nil, errorx.InvalidTokenError
	}
	return &t, nil
}
