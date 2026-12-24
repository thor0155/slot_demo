package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/cockroachdb/errors"
	"github.com/spf13/cobra"
	"github.com/thor0155/go-framework/security"
	"go.yaml.in/yaml/v3"
)

// Spec is an apply file: the providers, games and test players to put in
// place. Applying it again puts the same values back. Nothing it does not
// name is changed or removed.
type Spec struct {
	Providers   []ProviderSpec   `yaml:"providers"`
	Games       []GameSpec       `yaml:"games"`
	TestPlayers []TestPlayerSpec `yaml:"test_players"`
}

// ProviderSpec is a provider. SecretFile, when set, holds the secret it signs
// with, imported on every apply; without it the provider's secret is left as
// it is (`platformctl provider secret` makes one).
type ProviderSpec struct {
	Code        string `yaml:"code"`
	Name        string `yaml:"name"`
	Status      string `yaml:"status"` // active (default) or suspended
	CallbackURL string `yaml:"callback_url"`
	SecretFile  string `yaml:"secret_file"`
}

// GameSpec is a game. Icon, when set, is an image file, relative to the
// apply file, set as the game's icon; Info, when set, is set as its info
// for players.
type GameSpec struct {
	Code      string        `yaml:"code"`
	Provider  string        `yaml:"provider"`
	Name      string        `yaml:"name"`
	Status    string        `yaml:"status"` // active (default), maintenance or hidden
	Sort      int32         `yaml:"sort"`
	LaunchURL string        `yaml:"launch_url"`
	Icon      string        `yaml:"icon"`
	Info      *GameInfoSpec `yaml:"info"`
}

// GameInfoSpec is a game's info for players (docs/13-provider-integration.md#game-info).
type GameInfoSpec struct {
	RTPBP       int32             `yaml:"rtp_bp"` // basis points: 9600 is 96.00%
	Volatility  string            `yaml:"volatility"`
	MaxWinX     int32             `yaml:"max_win_x"`
	Description map[string]string `yaml:"description"`
}

// TestPlayerSpec is a player account kept for testing providers' games.
type TestPlayerSpec struct {
	UserID   uint64 `yaml:"user_id"`
	Operator string `yaml:"operator"`
	Note     string `yaml:"note"`
}

// expandEnv replaces ${VAR} and ${VAR:-default} with the environment's
// values, as a shell or docker compose does; $$ is a $.
func expandEnv(s string) string {
	s = strings.ReplaceAll(s, "$$", "\x00")
	s = os.Expand(s, func(v string) string {
		name, def, hasDef := strings.Cut(v, ":-")
		if val := os.Getenv(name); val != "" || !hasDef {
			return val
		}
		return def
	})
	return strings.ReplaceAll(s, "\x00", "$")
}

// LoadSpec reads an apply file, with the environment's values in place of
// ${VAR} and ${VAR:-default}. An unknown key is an error, so a typo is not
// silently ignored. Icon paths become relative to the working directory.
func LoadSpec(file string) (*Spec, error) {
	raw, err := os.ReadFile(file) //nolint:gosec // the operator's own file
	if err != nil {
		return nil, errors.WithStack(err)
	}
	dec := yaml.NewDecoder(bytes.NewReader([]byte(expandEnv(string(raw)))))
	dec.KnownFields(true)
	var s Spec
	if err := dec.Decode(&s); err != nil {
		return nil, errors.Wrapf(err, "read %s", file)
	}
	dir := filepath.Dir(file)
	for i := range s.Games {
		if icon := s.Games[i].Icon; icon != "" && !filepath.IsAbs(icon) {
			s.Games[i].Icon = filepath.Join(dir, icon)
		}
	}
	return &s, nil
}

// Apply puts the spec in place: providers first, then games (which need
// their provider), then test players. It stops at the first refusal.
func Apply(ctx context.Context, c *clients, s *Spec, log func(...any)) error {
	for _, p := range s.Providers {
		status, err := providerStatus(p.Status)
		if err != nil {
			return errors.Wrapf(err, "provider %s: status", p.Code)
		}
		if status == 0 {
			status = platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE
		}
		if _, err := c.providers.PutProvider(ctx, &platformv1.PutProviderRequest{Code: p.Code, Name: p.Name,
			Status: status, CallbackUrl: p.CallbackURL}); err != nil {
			return errors.Wrapf(err, "provider %s", p.Code)
		}
		if p.SecretFile != "" {
			secret, err := security.ReadSecretFile(p.SecretFile)
			if err != nil {
				return errors.Wrapf(err, "provider %s: secret_file", p.Code)
			}
			if _, err := c.providers.SetProviderSecret(ctx, &platformv1.SetProviderSecretRequest{Code: p.Code, Secret: secret}); err != nil {
				return errors.Wrapf(err, "provider %s: secret", p.Code)
			}
		}
		log("provider", p.Code)
	}
	for _, g := range s.Games {
		status, err := gameStatus(g.Status)
		if err != nil {
			return errors.Wrapf(err, "game %s: status", g.Code)
		}
		if status == 0 {
			status = platformv1.GameStatus_GAME_STATUS_ACTIVE
		}
		if _, err := c.games.PutGame(ctx, &platformv1.PutGameRequest{Code: g.Code, Provider: g.Provider, Name: g.Name,
			Status: status, Sort: g.Sort, LaunchUrl: g.LaunchURL}); err != nil {
			return errors.Wrapf(err, "game %s", g.Code)
		}
		if g.Icon != "" {
			if _, err := setIcon(ctx, c, g.Code, g.Icon); err != nil {
				return errors.Wrapf(err, "game %s: icon", g.Code)
			}
		}
		if i := g.Info; i != nil {
			if _, err := c.games.SetGameInfo(ctx, &platformv1.SetGameInfoRequest{Code: g.Code, Info: &platformv1.GameInfo{
				RtpBp: i.RTPBP, Volatility: i.Volatility, MaxWinX: i.MaxWinX, Description: i.Description}}); err != nil {
				return errors.Wrapf(err, "game %s: info", g.Code)
			}
		}
		log("game", g.Code)
	}
	for _, tp := range s.TestPlayers {
		if _, err := c.providers.PutTestPlayer(ctx, &platformv1.PutTestPlayerRequest{UserId: tp.UserID,
			Operator: tp.Operator, Note: tp.Note}); err != nil {
			return errors.Wrapf(err, "test player %d", tp.UserID)
		}
		log("test player", tp.UserID)
	}
	return nil
}

func applyCmd(x *cli) *cobra.Command {
	var file string
	var wait time.Duration
	cmd := &cobra.Command{
		Use:   "apply -f FILE",
		Short: "Put the providers, games and test players of a file in place",
		Long: "Put the providers, games and test players of a file in place; running it again puts the same " +
			"values back, and nothing the file does not name is changed. ${VAR} and ${VAR:-default} take the " +
			"environment's values. It first waits for platform to answer, for up to --wait.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := LoadSpec(file)
			if err != nil {
				return err
			}
			if err := waitReady(cmd.Context(), x.c, wait); err != nil {
				return err
			}
			if err := Apply(cmd.Context(), x.c, s, func(a ...any) { cmd.Println(append([]any{"applied"}, a...)...) }); err != nil {
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "the apply file (YAML)")
	cmd.Flags().DurationVar(&wait, "wait", time.Minute, "how long to wait for platform to answer")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}
