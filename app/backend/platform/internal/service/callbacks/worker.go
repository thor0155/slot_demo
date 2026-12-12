package callbacks

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"slotdemo/pkg/providerapi"
	"slotdemo/platform/internal/config"
	"slotdemo/platform/internal/dao/callbackd"
	"slotdemo/platform/internal/dao/providerd"
	"slotdemo/platform/internal/model/entity"
	"slotdemo/platform/internal/service/infra"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/ticker"
	"go.uber.org/zap"
)

const (
	// perClaim is how many of one provider's callbacks are claimed and sent
	// at once. They are all sent together, so the lease covers one attempt.
	perClaim = 10
	// maxProviders is how many providers are delivered to at the same time.
	maxProviders  = 32
	firstRetry    = 5 * time.Second
	maxRetry      = 10 * time.Minute
	retention     = 7 * 24 * time.Hour // delivered callbacks are deleted after this
	purgeInterval = time.Minute
	markTimeout   = 5 * time.Second
)

// Worker delivers the pending callbacks. It is a lifecycle server; several
// replicas may run one, as each claims its callbacks.
//
// Each provider with due callbacks gets a goroutine of its own, which claims
// and sends that provider's callbacks until none is due: a provider that
// does not answer keeps only its own goroutine waiting, and the others' are
// delivered meanwhile.
type Worker struct {
	*ticker.Loop
	cfg       *config.Config
	mysql     db.MysqlDB
	dao       callbackd.CallbackDao
	providers providerd.ProviderDao
	box       *infra.ProviderSecretBox
	base      http.RoundTripper
	logger    *zap.Logger
	lastPurge time.Time

	mu      sync.Mutex
	busy    map[string]bool // providers being delivered to
	running sync.WaitGroup
}

func NewWorker(cfg *config.Config, mysql db.MysqlDB, dao callbackd.CallbackDao, pd providerd.ProviderDao,
	box *infra.ProviderSecretBox, logger *zap.Logger) *Worker {
	w := &Worker{cfg: cfg, mysql: mysql, dao: dao, providers: pd, box: box, base: http.DefaultTransport,
		logger: logger.Named("callbacks"), busy: map[string]bool{}}
	w.Loop = ticker.New("provider-callbacks", cfg.CallbackInterval, w.tick)
	return w
}

// Close stops the loop and waits for the deliveries under way, which the
// loop's cancelled context cuts short.
func (w *Worker) Close(ctx context.Context) error {
	if err := w.Loop.Close(ctx); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { w.running.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *Worker) tick(ctx context.Context) {
	w.Drain(ctx)
	if time.Since(w.lastPurge) >= purgeInterval {
		w.lastPurge = time.Now()
		if _, err := w.dao.Purge(w.mysql.Session().WithContext(ctx), time.Now().Add(-retention), 1000); err != nil {
			w.logger.Warn("purge callbacks", zap.Error(err))
		}
	}
}

// Drain starts delivering to every provider with due callbacks that is not
// being delivered to already. It does not wait for the deliveries.
func (w *Worker) Drain(ctx context.Context) {
	busy := w.busyList()
	if len(busy) >= maxProviders {
		return
	}
	codes, err := w.dao.DueProviders(w.mysql.Session().WithContext(ctx), time.Now(), busy, maxProviders-len(busy))
	if err != nil {
		w.logger.Warn("list providers with due callbacks", zap.Error(err))
		return
	}
	for _, code := range codes {
		if w.start(code) {
			go w.run(ctx, code)
		}
	}
}

func (w *Worker) busyList() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	list := make([]string, 0, len(w.busy))
	for code := range w.busy {
		list = append(list, code)
	}
	return list
}

func (w *Worker) start(code string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy[code] {
		return false
	}
	w.busy[code] = true
	w.running.Add(1)
	return true
}

func (w *Worker) done(code string) {
	w.mu.Lock()
	delete(w.busy, code)
	w.mu.Unlock()
	w.running.Done()
}

// run sends the provider's due callbacks, perClaim at a time, until none is
// left.
func (w *Worker) run(ctx context.Context, code string) {
	defer w.done(code)
	for ctx.Err() == nil {
		// The lease outlasts one attempt, and the claimed callbacks are all
		// sent at once, so a callback is claimed again only if its worker
		// died.
		list, err := w.dao.Claim(w.mysql.Session().WithContext(ctx), code, time.Now(),
			w.cfg.CallbackTimeout+5*time.Second, perClaim)
		if err != nil {
			w.logger.Warn("claim callbacks", zap.String("provider", code), zap.Error(err))
			return
		}
		if len(list) == 0 {
			return
		}
		t := w.target(ctx, code)
		var wg sync.WaitGroup
		for _, c := range list {
			wg.Add(1)
			go func(c *entity.ProviderCallback) {
				defer wg.Done()
				w.deliver(ctx, c, t)
			}(c)
		}
		wg.Wait()
		if len(list) < perClaim {
			return
		}
	}
}

// target is where and how one provider's callbacks go.
type target struct {
	url, secret string
	err         error
}

func (w *Worker) target(ctx context.Context, code string) *target {
	p, err := w.providers.Find(w.mysql.Session().WithContext(ctx), code)
	switch {
	case err != nil:
		return &target{err: err}
	case p == nil || p.Status != entity.ProviderActive:
		return &target{err: errors.New("provider missing or suspended")}
	case p.CallbackURL == "":
		return &target{err: errors.New("provider has no callback URL")}
	case len(p.SecretEnc) == 0:
		return &target{err: errors.New("provider has no secret")}
	}
	secret, err := w.box.Open(p.SecretEnc)
	if err != nil {
		return &target{err: err}
	}
	return &target{url: p.CallbackURL, secret: string(secret)}
}

func (w *Worker) deliver(ctx context.Context, c *entity.ProviderCallback, t *target) {
	err := t.err
	if err == nil {
		err = w.post(ctx, c, t)
	}
	// record the outcome even when Close cut the attempt short
	mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), markTimeout)
	defer cancel()
	db := w.mysql.Session().WithContext(mctx)
	if err == nil {
		if err := w.dao.Delivered(db, c.ID, time.Now()); err != nil {
			w.logger.Warn("mark callback delivered", zap.Uint64("id", c.ID), zap.Error(err))
		}
		return
	}
	w.logger.Info("callback not delivered", zap.String("provider", c.ProviderCode), zap.Uint64("id", c.ID),
		zap.Int("attempts", c.Attempts), zap.Error(err))
	if err := w.dao.Retry(db, c.ID, time.Now().Add(Backoff(c.Attempts)), err.Error()); err != nil {
		w.logger.Warn("reschedule callback", zap.Uint64("id", c.ID), zap.Error(err))
	}
}

func (w *Worker) post(ctx context.Context, c *entity.ProviderCallback, t *target) error {
	ctx, cancel := context.WithTimeout(ctx, w.cfg.CallbackTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(c.Payload))
	if err != nil {
		return errors.WithStack(err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{
		Transport: &providerapi.Transport{Provider: c.ProviderCode, Secret: t.secret, Base: w.base},
		// a redirect would be signed for another path: take it as a failure
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.WithStack(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("answered %s", resp.Status)
	}
	return nil
}

// Backoff is the delay before the next attempt after attempts failed ones:
// 5s, 10s, 20s... up to 10 minutes.
func Backoff(attempts int) time.Duration {
	d := firstRetry
	for i := 1; i < attempts && d < maxRetry; i++ {
		d *= 2
	}
	return min(d, maxRetry)
}
