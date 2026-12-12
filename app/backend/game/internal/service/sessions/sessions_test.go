package sessions

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/platformclient"
	"slotdemo/pkg/platform"

	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

type fakePlatform struct {
	launch *platformclient.Launch
	err    error
	got    string
}

func (f *fakePlatform) RedeemLaunch(_ context.Context, token string) (*platformclient.Launch, error) {
	f.got = token
	return f.launch, f.err
}

type binder map[string]string

func (b binder) Bind(_ context.Context, token, game string, ttl time.Duration) error {
	if ttl != 2*time.Hour {
		return fmt.Errorf("ttl %s", ttl)
	}
	b[token] = game
	return nil
}

type versions map[string]uint32

func (v versions) GetVersion(_ context.Context, s string) (uint32, bool, error) {
	n, ok := v[s]
	return n, ok, nil
}
func (v versions) SetVersion(_ context.Context, s string, n uint32) error { v[s] = n; return nil }

func setup(t *testing.T, f *fakePlatform) (*Service, *authx.Verifier) {
	s, v, _ := setupWithBinder(t, f)
	return s, v
}

func setupWithBinder(t *testing.T, f *fakePlatform) (*Service, *authx.Verifier, binder) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	issuer := &infra.SessionIssuer{Issuer: authx.NewIssuer(priv, "slotdemo-game", platform.AudienceGameSession, 2*time.Hour)}
	verifier := authx.NewVerifier(pub, "slotdemo-game", platform.AudienceGameSession, versions{"42": 5})
	b := binder{}
	return &Service{platform: f, issuer: issuer, games: b}, verifier, b
}

func TestStartSignsTheLaunchTokenVersion(t *testing.T) {
	f := &fakePlatform{launch: &platformclient.Launch{UserID: "42", TokenVersion: 5, GameCode: "cosmic-cascade", Lang: "zh-TW"}}
	s, verifier, bound := setupWithBinder(t, f)
	got, err := s.Start(context.Background(), "launch-abc")
	if err != nil {
		t.Fatal(err)
	}
	if f.got != "launch-abc" || got.UserID != "42" || got.GameCode != "cosmic-cascade" || got.Lang != "zh-TW" ||
		got.TokenType != "Bearer" || got.ExpiresIn != 7200 {
		t.Fatalf("session %+v (redeemed %q)", got, f.got)
	}
	claims, err := verifier.Verify(context.Background(), got.Token)
	if err != nil || claims.Subject != "42" || claims.TokenVersion != 5 {
		t.Fatalf("token: %v %+v", err, claims)
	}
	if bound[got.Token] != "cosmic-cascade" || len(bound) != 1 {
		t.Fatalf("session bound to %v", bound)
	}
}

func TestStartRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		f    *fakePlatform
		code errorx.ErrorCode
	}{
		"refused by platform": {&fakePlatform{err: &httpx.Refused{Status: 401, Code: "InvalidToken"}}, errorx.ErrorCodeInvalidToken},
		"unknown game":        {&fakePlatform{launch: &platformclient.Launch{UserID: "42", GameCode: "other"}}, errorx.ErrorCodeNotFound},
		"bad user id":         {&fakePlatform{launch: &platformclient.Launch{UserID: "x", GameCode: "cosmic-cascade"}}, errorx.ErrorCodeInvalidToken},
	} {
		s, _ := setup(t, c.f)
		if _, err := s.Start(context.Background(), "t"); errorx.GetCode(err) != c.code {
			t.Errorf("%s: want %s, got %v", name, c.code, err)
		}
	}
	// platform unreachable: not a refusal, so not reported as a bad token
	s, _ := setup(t, &fakePlatform{err: context.DeadlineExceeded})
	if _, err := s.Start(context.Background(), "t"); err == nil || errorx.GetCode(err) == errorx.ErrorCodeInvalidToken {
		t.Fatalf("network failure: %v", err)
	}
}
