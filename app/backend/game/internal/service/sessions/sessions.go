// Package sessions starts game sessions from platform launches
// (docs/11-platform-web.md): the game client brings the one-time launch token
// from its URL, platform says who the player is, and game hands out its own
// session token. Game never sees the player's auth token on this path.
package sessions

import (
	"context"
	"strconv"

	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/platformclient"
	"slotdemo/game/internal/service/spins"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

var ProvideSet = wire.NewSet(NewService)

// Redeemer is the platform call a session starts with.
type Redeemer interface {
	RedeemLaunch(ctx context.Context, token string) (*platformclient.Launch, error)
}

type Service struct {
	platform Redeemer
	issuer   *infra.SessionIssuer
}

func NewService(p *platformclient.Client, issuer *infra.SessionIssuer) *Service {
	return &Service{platform: p, issuer: issuer}
}

// Session is a started game session.
type Session struct {
	Token     string `json:"token"`
	TokenType string `json:"token_type"`
	ExpiresIn int    `json:"expires_in"` // seconds
	UserID    string `json:"user_id"`
	GameCode  string `json:"game_code"`
	Lang      string `json:"lang"`
}

// Start redeems the launch token and signs a session token for its player,
// at the token version the launch was asked with. A token platform refuses
// (unknown, used, expired, or the player's tokens revoked since) is
// InvalidToken.
func (s *Service) Start(ctx context.Context, launchToken string) (*Session, error) {
	l, err := s.platform.RedeemLaunch(ctx, launchToken)
	if _, ok := httpx.AsRefused(err); ok {
		return nil, errorx.InvalidTokenError
	}
	if err != nil {
		return nil, err
	}
	if _, ok := spins.Games[l.GameCode]; !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeNotFound, "game not found")
	}
	if _, err := strconv.ParseUint(l.UserID, 10, 64); err != nil {
		return nil, errorx.InvalidTokenError
	}
	token, _, err := s.issuer.Issue(l.UserID, l.TokenVersion)
	if err != nil {
		return nil, err
	}
	return &Session{Token: token, TokenType: "Bearer", ExpiresIn: int(s.issuer.TTL().Seconds()),
		UserID: l.UserID, GameCode: l.GameCode, Lang: l.Lang}, nil
}
