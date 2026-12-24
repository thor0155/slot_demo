package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"slotdemo/platform/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/errorx"
	"gorm.io/gorm"
)

// Game info limits (docs/13-provider-integration.md#game-info).
const (
	MaxInfoRTPBP     = 10000 // 100.00%
	MaxInfoMaxWinX   = 1_000_000
	MaxInfoDescRunes = 400
)

// Volatilities are the volatility levels a provider can give.
var Volatilities = []string{"low", "medium", "high", "very_high"}

// InfoLangs are the languages a description can be in: those of the sites
// and the launch (launch.Langs).
var InfoLangs = []string{"en", "zh-TW"}

// GameInfo is a game's info for players, as its provider gives it.
type GameInfo struct {
	RTPBP       int               // return to player in basis points, 1 to MaxInfoRTPBP
	Volatility  string            // one of Volatilities
	MaxWinX     int               // in total bets, 1 to MaxInfoMaxWinX
	Description map[string]string // by language of InfoLangs; en is required
}

func invalidInfo(msg string) error {
	return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "info: "+msg)
}

// Check refuses info that is out of range, of an unknown volatility, or
// without an English description; each description is 1 to
// MaxInfoDescRunes characters.
func (in GameInfo) Check() error {
	switch {
	case in.RTPBP < 1 || in.RTPBP > MaxInfoRTPBP:
		return invalidInfo(fmt.Sprintf("rtp_bp: 1 to %d", MaxInfoRTPBP))
	case !slices.Contains(Volatilities, in.Volatility):
		return invalidInfo(fmt.Sprintf("volatility: one of %v", Volatilities))
	case in.MaxWinX < 1 || in.MaxWinX > MaxInfoMaxWinX:
		return invalidInfo(fmt.Sprintf("max_win_x: 1 to %d", MaxInfoMaxWinX))
	case in.Description["en"] == "":
		return invalidInfo("description: en is required")
	}
	for lang, text := range in.Description {
		if !slices.Contains(InfoLangs, lang) {
			return invalidInfo(fmt.Sprintf("description: languages are %v", InfoLangs))
		}
		if n := utf8.RuneCountInString(text); n < 1 || n > MaxInfoDescRunes {
			return invalidInfo(fmt.Sprintf("description %s: 1 to %d characters", lang, MaxInfoDescRunes))
		}
	}
	return nil
}

// SetInfo replaces the game's info. With provider set (the provider API),
// the game must be that provider's; empty (the internal API) takes any game.
func (s *Service) SetInfo(ctx context.Context, provider, code string, in GameInfo) (*entity.Game, error) {
	if err := in.Check(); err != nil {
		return nil, err
	}
	desc, err := json.Marshal(in.Description)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var saved *entity.Game
	err = s.db(ctx).Transaction(func(tx *gorm.DB) error {
		g, err := s.dao.FindGameForUpdate(tx, code)
		if err != nil {
			return err
		}
		if g == nil || (provider != "" && g.ProviderCode != provider) {
			return errorx.Errorf(errorx.ErrorCodeNotFound, "game not found")
		}
		now := time.Now()
		if err := s.dao.UpdateGame(tx, code, g.ProviderCode, map[string]any{"rtp_bp": in.RTPBP,
			"volatility": in.Volatility, "max_win_x": in.MaxWinX, "description": string(desc), "updated_at": now}); err != nil {
			return err
		}
		g.RTPBP, g.Volatility, g.MaxWinX, g.Description, g.UpdatedAt = in.RTPBP, in.Volatility, in.MaxWinX, in.Description, now
		saved = g
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}
