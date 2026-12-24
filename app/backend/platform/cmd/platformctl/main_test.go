package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// providers and games are platform's services, as mocks.
type providers struct {
	platformv1.ProviderServiceClient
	mock.Mock
}

func (m *providers) ListProviders(_ context.Context, req *platformv1.ListProvidersRequest, _ ...grpc.CallOption) (*platformv1.ListProvidersResponse, error) {
	args := m.Called(req)
	return args.Get(0).(*platformv1.ListProvidersResponse), args.Error(1)
}

func (m *providers) PutProvider(_ context.Context, req *platformv1.PutProviderRequest, _ ...grpc.CallOption) (*platformv1.PutProviderResponse, error) {
	args := m.Called(req)
	return &platformv1.PutProviderResponse{}, args.Error(0)
}

func (m *providers) SetProviderSecret(_ context.Context, req *platformv1.SetProviderSecretRequest, _ ...grpc.CallOption) (*platformv1.SetProviderSecretResponse, error) {
	args := m.Called(req)
	return &platformv1.SetProviderSecretResponse{Secret: req.GetSecret()}, args.Error(0)
}

func (m *providers) PutTestPlayer(_ context.Context, req *platformv1.PutTestPlayerRequest, _ ...grpc.CallOption) (*platformv1.PutTestPlayerResponse, error) {
	args := m.Called(req)
	return &platformv1.PutTestPlayerResponse{}, args.Error(0)
}

type games struct {
	platformv1.GameServiceClient
	mock.Mock
}

func (m *games) PutGame(_ context.Context, req *platformv1.PutGameRequest, _ ...grpc.CallOption) (*platformv1.PutGameResponse, error) {
	args := m.Called(req)
	return &platformv1.PutGameResponse{}, args.Error(0)
}

func (m *games) SetGameIcon(_ context.Context, req *platformv1.SetGameIconRequest, _ ...grpc.CallOption) (*platformv1.SetGameIconResponse, error) {
	args := m.Called(req)
	return &platformv1.SetGameIconResponse{}, args.Error(0)
}

func (m *games) SetGameInfo(_ context.Context, req *platformv1.SetGameInfoRequest, _ ...grpc.CallOption) (*platformv1.SetGameInfoResponse, error) {
	args := m.Called(req)
	return &platformv1.SetGameInfoResponse{}, args.Error(0)
}

// is matches a request equal to want.
func is[T proto.Message](want T) any {
	return mock.MatchedBy(func(got T) bool { return proto.Equal(want, got) })
}

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
	return p
}

func TestLoadSpec(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CTL_TEST_URL", "https://play.example")
	file := write(t, dir, "spec.yaml", `
providers:
  - code: acme
    name: Acme $$1
    callback_url: ${CTL_TEST_CALLBACK:-http://game:8080/cb}
games:
  - code: acme-slots
    provider: acme
    name: Acme Slots
    sort: 10
    launch_url: ${CTL_TEST_URL:-http://localhost}
    icon: icons/acme.png
    info:
      rtp_bp: 9600
      volatility: high
      max_win_x: 5000
      description: { en: A slot., zh-TW: 老虎機。 }
test_players:
  - { user_id: 42, operator: ops }
`)
	s, err := LoadSpec(file)
	require.NoError(t, err)
	assert.Equal(t, "Acme $1", s.Providers[0].Name)
	assert.Equal(t, "http://game:8080/cb", s.Providers[0].CallbackURL, "unset: the default")
	assert.Equal(t, "https://play.example", s.Games[0].LaunchURL, "set: the environment's")
	assert.Equal(t, filepath.Join(dir, "icons", "acme.png"), s.Games[0].Icon, "relative to the file")
	assert.EqualValues(t, 10, s.Games[0].Sort)
	assert.Equal(t, &GameInfoSpec{RTPBP: 9600, Volatility: "high", MaxWinX: 5000,
		Description: map[string]string{"en": "A slot.", "zh-TW": "老虎機。"}}, s.Games[0].Info)
	assert.Equal(t, []TestPlayerSpec{{UserID: 42, Operator: "ops"}}, s.TestPlayers)

	_, err = LoadSpec(write(t, dir, "typo.yaml", "games:\n  - code: x\n    launchURL: http://x\n"))
	assert.ErrorContains(t, err, "launchURL", "an unknown key is an error")
}

// Apply puts every provider (with its secret), game (with its icon and info) and
// test player in place, in that order.
func TestApply(t *testing.T) {
	dir := t.TempDir()
	secret := write(t, dir, "acme.key", "s3cret-acme-secret-acme-secret-00\n")
	icon := write(t, dir, "acme.png", "png bytes")
	s := &Spec{
		Providers: []ProviderSpec{
			{Code: "acme", Name: "Acme", CallbackURL: "http://cb", SecretFile: secret},
			{Code: "beta", Name: "Beta", Status: "suspended"},
		},
		Games: []GameSpec{{Code: "acme-slots", Provider: "acme", Name: "Acme Slots", Sort: 10, LaunchURL: "http://play", Icon: icon,
			Info: &GameInfoSpec{RTPBP: 9600, Volatility: "high", MaxWinX: 5000, Description: map[string]string{"en": "A slot."}}},
			{Code: "acme-hidden", Provider: "acme", Name: "Hidden", Status: "hidden"}},
		TestPlayers: []TestPlayerSpec{{UserID: 42, Operator: "ops", Note: "QA"}},
	}
	p, g := &providers{}, &games{}
	p.On("PutProvider", is(&platformv1.PutProviderRequest{Code: "acme", Name: "Acme",
		Status: platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE, CallbackUrl: "http://cb"})).Return(nil).Once()
	p.On("SetProviderSecret", is(&platformv1.SetProviderSecretRequest{Code: "acme", Secret: "s3cret-acme-secret-acme-secret-00"})).Return(nil).Once()
	p.On("PutProvider", is(&platformv1.PutProviderRequest{Code: "beta", Name: "Beta",
		Status: platformv1.ProviderStatus_PROVIDER_STATUS_SUSPENDED})).Return(nil).Once()
	g.On("PutGame", is(&platformv1.PutGameRequest{Code: "acme-slots", Provider: "acme", Name: "Acme Slots",
		Status: platformv1.GameStatus_GAME_STATUS_ACTIVE, Sort: 10, LaunchUrl: "http://play"})).Return(nil).Once()
	g.On("SetGameIcon", is(&platformv1.SetGameIconRequest{Code: "acme-slots", Image: []byte("png bytes")})).Return(nil).Once()
	g.On("SetGameInfo", is(&platformv1.SetGameInfoRequest{Code: "acme-slots", Info: &platformv1.GameInfo{RtpBp: 9600,
		Volatility: "high", MaxWinX: 5000, Description: map[string]string{"en": "A slot."}}})).Return(nil).Once()
	g.On("PutGame", is(&platformv1.PutGameRequest{Code: "acme-hidden", Provider: "acme", Name: "Hidden",
		Status: platformv1.GameStatus_GAME_STATUS_HIDDEN})).Return(nil).Once()
	p.On("PutTestPlayer", is(&platformv1.PutTestPlayerRequest{UserId: 42, Operator: "ops", Note: "QA"})).Return(nil).Once()

	var logged []string
	err := Apply(context.Background(), &clients{providers: p, games: g}, s, func(a ...any) { logged = append(logged, a[0].(string)) })
	require.NoError(t, err)
	assert.Equal(t, []string{"provider", "provider", "game", "game", "test player"}, logged)
	p.AssertExpectations(t)
	g.AssertExpectations(t)

	_, err = LoadSpec(filepath.Join(dir, "missing.yaml"))
	require.Error(t, err)
	err = Apply(context.Background(), &clients{providers: p, games: g}, &Spec{Games: []GameSpec{{Code: "x", Status: "lost"}}}, func(...any) {})
	assert.ErrorContains(t, err, "game x: status")
}

// provider put changes only the flags given, keeping the provider's other
// values.
func TestProviderPutKeepsValues(t *testing.T) {
	dir := t.TempDir()
	p := &providers{}
	p.On("ListProviders", mock.Anything).Return(&platformv1.ListProvidersResponse{Providers: []*platformv1.Provider{
		{Code: "acme", Name: "Acme", Status: platformv1.ProviderStatus_PROVIDER_STATUS_ACTIVE, CallbackUrl: "http://cb"}}}, nil)
	p.On("PutProvider", is(&platformv1.PutProviderRequest{Code: "acme", Name: "Acme",
		Status: platformv1.ProviderStatus_PROVIDER_STATUS_SUSPENDED, CallbackUrl: "http://cb"})).Return(nil).Once()
	root := newRootWith(&cli{dial: func(string, string, time.Duration) (*clients, func(), error) {
		return &clients{providers: p, games: &games{}}, func() {}, nil
	}})
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetArgs([]string{"--token-file", write(t, dir, "token", "tok"), "provider", "put", "acme", "--status", "suspended"})
	require.NoError(t, root.Execute())
	p.AssertExpectations(t)
}

// provider put stops when the provider cannot be looked up: putting the
// defaults would reactivate a suspended provider and drop its callback URL.
func TestProviderPutStopsOnLookupError(t *testing.T) {
	dir := t.TempDir()
	p := &providers{}
	p.On("ListProviders", mock.Anything).Return((*platformv1.ListProvidersResponse)(nil), status.Error(codes.Unavailable, "restarting"))
	root := newRootWith(&cli{dial: func(string, string, time.Duration) (*clients, func(), error) {
		return &clients{providers: p, games: &games{}}, func() {}, nil
	}})
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"--token-file", write(t, dir, "token", "tok"), "provider", "put", "acme", "--name", "Acme"})
	require.ErrorContains(t, root.Execute(), "restarting")
	p.AssertNotCalled(t, "PutProvider", mock.Anything)
}

// Answers go to stdout (cobra's Println writes to stderr unless told), so
// they can be piped and captured, as the UI tests capture a new secret.
func TestAnswersGoToStdout(t *testing.T) {
	root := newRoot()
	assert.Same(t, os.Stdout, root.OutOrStderr())
	assert.Same(t, os.Stderr, root.ErrOrStderr())
}
