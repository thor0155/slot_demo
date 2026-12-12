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
	batchSize     = 20
	concurrency   = 8
	firstRetry    = 5 * time.Second
	maxRetry      = 10 * time.Minute
	retention     = 7 * 24 * time.Hour // delivered callbacks are deleted after this
	purgeInterval = time.Minute
)

// Worker delivers the pending callbacks. It is a lifecycle server; several
// replicas may run one, as each claims its callbacks.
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
}

func NewWorker(cfg *config.Config, mysql db.MysqlDB, dao callbackd.CallbackDao, pd providerd.ProviderDao,
	box *infra.ProviderSecretBox, logger *zap.Logger) *Worker {
	w := &Worker{cfg: cfg, mysql: mysql, dao: dao, providers: pd, box: box, base: http.DefaultTransport,
		logger: logger.Named("callbacks")}
	w.Loop = ticker.New("provider-callbacks", cfg.CallbackInterval, w.tick)
	return w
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

// Drain delivers due callbacks until none are left.
func (w *Worker) Drain(ctx context.Context) {
	for ctx.Err() == nil {
		// The lease outlasts one attempt, so a callback is claimed again
		// only if its worker died.
		list, err := w.dao.Claim(w.mysql.Session().WithContext(ctx), time.Now(), w.cfg.CallbackTimeout+5*time.Second, batchSize)
		if err != nil {
			w.logger.Warn("claim callbacks", zap.Error(err))
			return
		}
		w.deliverAll(ctx, list)
		if len(list) < batchSize {
			return
		}
	}
}

// target is where and how one provider's callbacks go.
type target struct {
	url, secret string
	err         error
}

func (w *Worker) deliverAll(ctx context.Context, list []*entity.ProviderCallback) {
	targets := map[string]*target{}
	for _, c := range list {
		if targets[c.ProviderCode] == nil {
			targets[c.ProviderCode] = w.target(ctx, c.ProviderCode)
		}
	}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	for _, c := range list {
		wg.Add(1)
		sem <- struct{}{}
		go func(c *entity.ProviderCallback) {
			defer func() { <-sem; wg.Done() }()
			w.deliver(ctx, c, targets[c.ProviderCode])
		}(c)
	}
	wg.Wait()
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
	db := w.mysql.Session().WithContext(ctx)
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
