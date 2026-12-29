package catalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg" // registers the decoders CheckIcon accepts
	_ "image/png"
	"time"

	"slotdemo/platform/internal/model/entity"

	"github.com/thor0155/go-framework/errorx"
	_ "golang.org/x/image/webp"
	"gorm.io/gorm"
)

// Icon limits (docs/13-provider-integration.md#game-icons).
const (
	MaxIconBytes = 256 << 10
	MinIconSide  = 256
	MaxIconSide  = 1024
)

// iconTypes are the formats accepted, by image.DecodeConfig's name. SVG is
// not: it can carry script, and platform serves icons from its own origin.
var iconTypes = map[string]string{"png": "image/png", "jpeg": "image/jpeg", "webp": "image/webp"}

// CheckIcon returns the content type of an acceptable icon: PNG, JPEG or
// WebP by its content (not by what the uploader claims), square, between
// MinIconSide and MaxIconSide pixels a side, at most MaxIconBytes.
func CheckIcon(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "icon: empty")
	}
	if len(data) > MaxIconBytes {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, fmt.Sprintf("icon: larger than %d KB", MaxIconBytes>>10))
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	ctype, ok := iconTypes[format]
	if err != nil || !ok {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest, "icon: not a PNG, JPEG or WebP image")
	}
	if cfg.Width != cfg.Height || cfg.Width < MinIconSide || cfg.Width > MaxIconSide {
		return "", errorx.Errorf(errorx.ErrorCodeInvalidRequest,
			fmt.Sprintf("icon: must be square, %d to %d pixels a side (got %dx%d)", MinIconSide, MaxIconSide, cfg.Width, cfg.Height))
	}
	return ctype, nil
}

// PutIcon replaces the game's icon. With provider set (the provider API),
// the game must be that provider's; empty (the internal API) takes any game.
// The new icon is shown at once, as a new name is.
func (s *Service) PutIcon(ctx context.Context, provider, code string, data []byte) (*entity.Game, error) {
	ctype, err := CheckIcon(data)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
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
		if err := s.dao.PutIcon(tx, &entity.GameIcon{GameCode: code, ContentType: ctype, Data: data, Hash: hash, UpdatedAt: now}); err != nil {
			return err
		}
		if err := s.dao.UpdateGame(tx, code, g.ProviderCode, map[string]any{"icon_hash": hash, "updated_at": now}); err != nil {
			return err
		}
		g.IconHash, g.UpdatedAt = hash, now
		saved = g
		return nil
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// Icon returns a listed game's icon, or nil when the game has none or is
// hidden (its art is not public before it is listed).
func (s *Service) Icon(ctx context.Context, code string) (*entity.GameIcon, error) {
	sess := s.db(ctx)
	g, err := s.dao.FindGame(sess, code)
	if err != nil || g == nil || g.Status == entity.GameHidden || g.IconHash == "" {
		return nil, err
	}
	return s.dao.FindIcon(sess, code)
}
