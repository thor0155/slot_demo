package callbacks

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"slotdemo/pkg/providerapi"
	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/dao/callbackd"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/model/entity"
	"slotdemo/platform/internal/service/infra"

	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/security"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/utils/tests"
)

func TestBackoff(t *testing.T) {
	for attempts, want := range map[int]time.Duration{
		1: 5 * time.Second, 2: 10 * time.Second, 3: 20 * time.Second, 8: 10 * time.Minute, 50: 10 * time.Minute,
	} {
		if got := Backoff(attempts); got != want {
			t.Errorf("Backoff(%d) = %v, want %v", attempts, got, want)
		}
	}
}

const secret = "0123456789abcdef0123456789abcdef"

func TestPostSigns(t *testing.T) {
	var verified bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		verified = r.Header.Get(providerapi.HeaderProvider) == "acme" && providerapi.Verify(secret, "acme",
			r.Header.Get(providerapi.HeaderTimestamp), r.Method, r.URL.RequestURI(), body,
			r.Header.Get(providerapi.HeaderSignature), time.Now())
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/cb", http.StatusFound)
		}
	}))
	defer srv.Close()
	w := &Worker{cfg: &config.Config{CallbackTimeout: time.Second}, base: http.DefaultTransport}
	c := &entity.ProviderCallback{ProviderCode: "acme", Payload: []byte(`{"ledger_id":"1"}`)}

	if err := w.post(context.Background(), c, &target{url: srv.URL + "/cb?x=1", secret: secret}); err != nil || !verified {
		t.Fatalf("post: %v, verified %v", err, verified)
	}
	// a redirect is not followed: it would be signed for another path
	err := w.post(context.Background(), c, &target{url: srv.URL + "/moved", secret: secret})
	if err == nil || !strings.Contains(err.Error(), "302") {
		t.Fatalf("redirect: %v", err)
	}
	if err := w.post(context.Background(), c, &target{url: srv.URL + "/cb", secret: "wrong" + secret}); err != nil || verified {
		t.Fatalf("wrong secret still verified: %v", err)
	}
}

// ------------------------------------------------------------ fairness

type fakeDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d fakeDB) Session() *gorm.DB { return d.g }

// memCallbacks keeps callbacks in memory, like callbackd does in MySQL.
type memCallbacks struct {
	callbackd.CallbackDao
	mu   sync.Mutex
	list []*entity.ProviderCallback
}

func (m *memCallbacks) DueProviders(_ *gorm.DB, now time.Time, exclude []string, limit int) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, c := range m.list {
		if c.Status == entity.CallbackPending && !c.NextAttemptAt.After(now) &&
			!slices.Contains(exclude, c.ProviderCode) && !slices.Contains(out, c.ProviderCode) && len(out) < limit {
			out = append(out, c.ProviderCode)
		}
	}
	return out, nil
}

func (m *memCallbacks) Claim(_ *gorm.DB, provider string, now time.Time, lease time.Duration, limit int) ([]*entity.ProviderCallback, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*entity.ProviderCallback
	for _, c := range m.list {
		if c.ProviderCode == provider && c.Status == entity.CallbackPending && !c.NextAttemptAt.After(now) && len(out) < limit {
			c.Attempts++
			c.NextAttemptAt = now.Add(lease)
			cp := *c
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (m *memCallbacks) find(id uint64) *entity.ProviderCallback {
	for _, c := range m.list {
		if c.ID == id {
			return c
		}
	}
	return nil
}

func (m *memCallbacks) Delivered(_ *gorm.DB, id uint64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.find(id).Status, m.find(id).DeliveredAt = entity.CallbackDelivered, &at
	return nil
}

func (m *memCallbacks) Retry(_ *gorm.DB, id uint64, next time.Time, lastErr string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.find(id).NextAttemptAt, m.find(id).LastError = next, lastErr
	return nil
}

func (m *memCallbacks) delivered(provider string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, c := range m.list {
		if c.ProviderCode == provider && c.Status == entity.CallbackDelivered {
			n++
		}
	}
	return n
}

type memProviders struct {
	providerd.ProviderDao
	byCode map[string]*entity.Provider
}

func (m memProviders) Find(_ *gorm.DB, code string) (*entity.Provider, error) {
	return m.byCode[code], nil
}

// A provider that does not answer holds back no other provider's callbacks,
// and every claimed callback is sent at once (within its lease).
func TestSlowProviderHoldsBackNoOther(t *testing.T) {
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer slow.Close()
	defer close(release)
	fast := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer fast.Close()

	sb, err := security.NewSecretBox(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	box := &infra.ProviderSecretBox{SecretBox: sb}
	sealed, _ := box.Seal([]byte(secret))
	pd := memProviders{byCode: map[string]*entity.Provider{
		"slow": {Code: "slow", Status: entity.ProviderActive, CallbackURL: slow.URL, SecretEnc: sealed},
		"fast": {Code: "fast", Status: entity.ProviderActive, CallbackURL: fast.URL, SecretEnc: sealed},
	}}
	now := time.Now()
	cbs := &memCallbacks{}
	for i := range 30 { // slow's callbacks come first
		cbs.list = append(cbs.list, &entity.ProviderCallback{ID: uint64(i + 1), ProviderCode: "slow",
			Status: entity.CallbackPending, NextAttemptAt: now.Add(-time.Minute)})
	}
	for i := range 25 {
		cbs.list = append(cbs.list, &entity.ProviderCallback{ID: uint64(100 + i), ProviderCode: "fast",
			Status: entity.CallbackPending, NextAttemptAt: now})
	}
	g, err := gorm.Open(tests.DummyDialector{}, &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	w := &Worker{cfg: &config.Config{CallbackTimeout: 5 * time.Second}, mysql: fakeDB{g: g}, dao: cbs, providers: pd,
		box: box, base: http.DefaultTransport, logger: zap.NewNop(), busy: map[string]bool{}}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.Drain(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for cbs.delivered("fast") < 25 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := cbs.delivered("fast"); n != 25 {
		t.Fatalf("fast provider got %d of 25 while slow hangs", n)
	}
	// slow's first claim is in flight all at once; a second Drain starts
	// nothing more for it
	cbs.mu.Lock()
	claimed := 0
	for _, c := range cbs.list {
		if c.ProviderCode == "slow" && c.Attempts > 0 {
			claimed++
		}
	}
	cbs.mu.Unlock()
	w.Drain(ctx)
	if claimed != perClaim || len(w.busyList()) != 1 {
		t.Fatalf("slow: %d claimed, busy %v", claimed, w.busyList())
	}
}
