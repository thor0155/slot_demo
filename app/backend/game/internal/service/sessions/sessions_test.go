package sessions

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"testing"
	"time"

	"slotdemo/game/internal/service/demo"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/platformclient"
	"slotdemo/pkg/platform"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

type fakePlatform struct{ mock.Mock }

func (f *fakePlatform) RedeemLaunch(ctx context.Context, token string) (*platformclient.Launch, error) {
	args := f.Called(ctx, token)
	l, _ := args.Get(0).(*platformclient.Launch)
	return l, args.Error(1)
}

// redeems returns a platform that answers any launch token with l and err.
func redeems(t *testing.T, l *platformclient.Launch, err error) *fakePlatform {
	f := &fakePlatform{}
	f.On("RedeemLaunch", mock.Anything, mock.Anything).Return(l, err)
	t.Cleanup(func() { f.AssertExpectations(t) })
	return f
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

func setup(t *testing.T, f *fakePlatform) (*Service, *authx.Verifier, binder) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	issuer := &infra.SessionIssuer{Issuer: authx.NewIssuer(priv, "slotdemo-game", platform.AudienceGameSession, 2*time.Hour)}
	verifier := authx.NewVerifier(pub, "slotdemo-game", platform.AudienceGameSession, versions{"42": 5})
	b := binder{}
	demoIssuer := &demo.Issuer{Issuer: authx.NewIssuer(priv, "slotdemo-game", platform.AudienceGameDemo, 2*time.Hour)}
	return &Service{platform: f, issuer: issuer, demoIssuer: demoIssuer, wallets: demoWallets{}, games: b}, verifier, b
}

// demoWallets opens demo wallets named demo-<n>.
type demoWallets struct{}

func (demoWallets) NewDemo(_ context.Context, ttl time.Duration) (string, error) {
	if ttl != 2*time.Hour {
		return "", fmt.Errorf("ttl %s", ttl)
	}
	return "wallet-1", nil
}

func TestStartDemo(t *testing.T) {
	f := redeems(t, &platformclient.Launch{GameCode: "cosmic-cascade", Lang: "en", Demo: true}, nil)
	s, verifier, bound := setup(t, f)
	got, err := s.Start(context.Background(), "launch-demo")
	require.NoError(t, err)
	assert.True(t, got.Demo)
	assert.Empty(t, got.UserID)
	assert.Equal(t, "cosmic-cascade", got.GameCode)
	assert.Equal(t, binder{got.Token: "cosmic-cascade"}, bound)

	// a demo token is not a player's: the player verifier refuses it
	_, err = verifier.Verify(context.Background(), got.Token)
	assert.Equal(t, errorx.ErrorCodeInvalidToken, errorx.GetCode(err))
}

func TestDemoTokenNamesItsWallet(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	s, _, _ := setup(t, redeems(t, &platformclient.Launch{GameCode: "cosmic-cascade", Demo: true}, nil))
	s.demoIssuer = &demo.Issuer{Issuer: authx.NewIssuer(priv, "slotdemo-game", platform.AudienceGameDemo, 2*time.Hour)}
	got, err := s.Start(context.Background(), "launch-demo")
	require.NoError(t, err)

	claims, err := authx.NewVerifier(pub, "slotdemo-game", platform.AudienceGameDemo, versions{"wallet-1": demo.TokenVersion}).
		Verify(context.Background(), got.Token)
	require.NoError(t, err)
	assert.Equal(t, "wallet-1", claims.Subject)
	// the wallet gone (expired): the token is refused
	_, err = authx.NewVerifier(pub, "slotdemo-game", platform.AudienceGameDemo, versions{}).Verify(context.Background(), got.Token)
	assert.Equal(t, errorx.ErrorCodeInvalidToken, errorx.GetCode(err))
}

func TestStartSignsTheLaunchTokenVersion(t *testing.T) {
	f := &fakePlatform{}
	f.On("RedeemLaunch", mock.Anything, "launch-abc").
		Return(&platformclient.Launch{UserID: "42", TokenVersion: 5, GameCode: "cosmic-cascade", Lang: "zh-TW"}, nil).Once()
	s, verifier, bound := setup(t, f)

	got, err := s.Start(context.Background(), "launch-abc")
	require.NoError(t, err)
	f.AssertExpectations(t)
	assert.Equal(t, "42", got.UserID)
	assert.Equal(t, "cosmic-cascade", got.GameCode)
	assert.Equal(t, "zh-TW", got.Lang)
	assert.Equal(t, "Bearer", got.TokenType)
	assert.EqualValues(t, 7200, got.ExpiresIn)

	claims, err := verifier.Verify(context.Background(), got.Token)
	require.NoError(t, err)
	assert.Equal(t, "42", claims.Subject)
	assert.EqualValues(t, 5, claims.TokenVersion)
	assert.Equal(t, binder{got.Token: "cosmic-cascade"}, bound)
}

func TestStartRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		launch *platformclient.Launch
		err    error
		code   errorx.ErrorCode
	}{
		"refused by platform": {nil, &httpx.Refused{Status: 401, Code: "InvalidToken"}, errorx.ErrorCodeInvalidToken},
		"unknown game":        {&platformclient.Launch{UserID: "42", GameCode: "other"}, nil, errorx.ErrorCodeNotFound},
		"bad user id":         {&platformclient.Launch{UserID: "x", GameCode: "cosmic-cascade"}, nil, errorx.ErrorCodeInvalidToken},
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := setup(t, redeems(t, c.launch, c.err))
			_, err := s.Start(context.Background(), "t")
			assert.Equal(t, c.code, errorx.GetCode(err))
		})
	}
	// platform unreachable: not a refusal, so not reported as a bad token
	s, _, _ := setup(t, redeems(t, nil, context.DeadlineExceeded))
	_, err := s.Start(context.Background(), "t")
	require.Error(t, err)
	assert.NotEqual(t, errorx.ErrorCodeInvalidToken, errorx.GetCode(err))
}
