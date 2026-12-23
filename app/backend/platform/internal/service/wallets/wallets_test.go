package wallets

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"

	"slotdemo/platform/cmd/migrate/migration"
	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/dao/callbackd"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/dao/walletd"
	"slotdemo/platform/internal/service/callbacks"
	"slotdemo/platform/internal/service/events"

	"github.com/go-gormigrate/gormigrate/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/outbox"
	"github.com/thor0155/go-framework/testenv"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var mysqlEnv = testenv.MySQL{Init: func(g *gorm.DB) error {
	return gormigrate.New(g, gormigrate.DefaultOptions, migration.GetGormMigrations()).Migrate()
}}

func TestMain(m *testing.M) {
	code := m.Run()
	mysqlEnv.Stop()
	os.Exit(code)
}

// testDB serves the container's connection as the service's MysqlDB.
type testDB struct {
	db.MysqlDB
	g *gorm.DB
}

func (d testDB) Session() *gorm.DB { return d.g.Session(&gorm.Session{NewDB: true}) }

func newService(t *testing.T) *Service {
	mysql := testDB{g: mysqlEnv.DB(t)}
	cfg := &config.Config{SignupBonus: 100}
	store := events.ProvideStore(nil)
	// The outbox worker runs alongside, as in the service: its locks on the
	// outbox table take part in the deadlocks.
	ctx, cancel := context.WithCancel(context.Background())
	worker := outbox.NewWorker(store, outbox.Config{}, mysql.Session,
		outbox.HandlerFunc(func(_ context.Context, msgs []*outbox.Message) (int, error) { return len(msgs), nil }), zap.NewNop())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			worker.Drain(ctx)
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	return NewService(cfg, mysql, walletd.NewWalletDao(), events.NewWriter(store),
		callbacks.NewService(cfg, mysql, callbackd.NewCallbackDao(), providerd.NewProviderDao()))
}

// Concurrent first uses of wallets create each once, credit the signup bonus
// once and apply every deposit. InnoDB may break a deadlock between them (the
// platform e2e suite has met one, rarely); db.Transaction retries it, so no
// call fails. db.Transaction's own tests force a deadlock every time.
func TestConcurrentFirstUse(t *testing.T) {
	s := newService(t)
	const players, deposits = 10, 8
	var wg sync.WaitGroup
	errs := make([]error, players*deposits)
	for p := range players {
		for i := range deposits {
			wg.Add(1)
			go func() {
				defer wg.Done()
				user := uint64(900_000 + p)
				_, errs[p*deposits+i] = s.Deposit(context.Background(), DepositInput{
					UserID: user, OrderID: fmt.Sprintf("first-use-%d-%d", user, i), Amount: 1,
				})
			}()
		}
	}
	wg.Wait()
	for i, err := range errs {
		require.NoError(t, err, "deposit %d", i)
	}
	for p := range players {
		user := uint64(900_000 + p)
		w, err := s.Get(context.Background(), user)
		require.NoError(t, err)
		assert.EqualValues(t, 100*config.CreditCents+deposits, w.Balance, "player %d: one bonus and every deposit", user)
	}
}
