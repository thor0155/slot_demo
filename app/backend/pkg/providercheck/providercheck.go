// Package providercheck is the conformance checker a game provider runs
// against the platform before its game is listed (onboarding step 4,
// docs/13-provider-integration.md). It checks the provider's side of the
// integration:
//
//   - its credential: the platform accepts requests signed with its code and
//     secret, and its clock is close enough to the platform's;
//   - its game: registered, with a launch URL that answers;
//   - its callback endpoint: it takes a signed balance callback, takes it
//     again (a retry), and refuses a bad signature, a stale time and another
//     provider's code;
//   - the money calls, with a test launch token an admin issued for a test
//     player: redeem, wallet, debit, retry, credit, rollback and settle, as
//     the provider's game server makes them. The test player's balance ends
//     where it started.
//
// Each check that has what it needs runs; the others are skipped.
package providercheck

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"slotdemo/pkg/providerapi"
)

// Config says what to check.
type Config struct {
	PlatformURL string // e.g. http://localhost:8087
	Provider    string
	Secret      string
	Game        string // a game of the provider's; "" skips the game and money checks
	CallbackURL string // the provider's callback endpoint; "" skips its checks
	LaunchToken string // a test launch token for Game; "" skips the money checks
	HTTP        *http.Client
	Now         func() time.Time
}

// Status of a check.
type Status string

const (
	Pass Status = "PASS"
	Fail Status = "FAIL"
	Skip Status = "SKIP"
)

// Result is one check.
type Result struct {
	Name   string
	Status Status
	Detail string
}

// Failed reports whether any check failed.
func Failed(results []Result) bool {
	for _, r := range results {
		if r.Status == Fail {
			return true
		}
	}
	return false
}

type checker struct {
	cfg    Config
	signed *http.Client
	plain  *http.Client
	// noRedirect sends the callbacks: the platform does not follow a
	// redirect either (it would be signed for another path).
	noRedirect *http.Client
	out        []Result
}

// Run runs the checks and returns their results in order.
func Run(ctx context.Context, cfg Config) []Result {
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	base := cfg.HTTP.Transport
	signed := *cfg.HTTP
	signed.Transport = &providerapi.Transport{Provider: cfg.Provider, Secret: cfg.Secret, Base: base, Now: cfg.Now}
	noRedirect := *cfg.HTTP
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	c := &checker{cfg: cfg, signed: &signed, plain: cfg.HTTP, noRedirect: &noRedirect}
	games, ok := c.credential(ctx)
	c.game(ctx, games, ok)
	c.callback(ctx)
	c.money(ctx)
	return c.out
}

func (c *checker) add(name string, st Status, detail string, args ...any) {
	c.out = append(c.out, Result{Name: name, Status: st, Detail: fmt.Sprintf(detail, args...)})
}

// answer is a provider API answer.
type answer struct {
	Status int
	Date   string
	Data   json.RawMessage
	Code   string
	Raw    string
}

func (c *checker) call(ctx context.Context, method, path string, body any) (*answer, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.PlatformURL+providerapi.PathPrefix+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.signed.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var env struct {
		Data  json.RawMessage `json:"data"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &env)
	return &answer{Status: resp.StatusCode, Date: resp.Header.Get("Date"), Data: env.Data, Code: env.Error.Code, Raw: string(raw)}, nil
}

type game struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	LaunchURL string `json:"launch_url"`
}

// credential: a signed request is accepted, and the clocks agree.
func (c *checker) credential(ctx context.Context) ([]game, bool) {
	a, err := c.call(ctx, http.MethodGet, "/games", nil)
	switch {
	case err != nil:
		c.add("credential", Fail, "platform unreachable: %v", err)
		return nil, false
	case a.Status == http.StatusUnauthorized:
		c.add("credential", Fail, "platform refused the signature: check the provider code, the secret and the clock")
		return nil, false
	case a.Status != http.StatusOK:
		c.add("credential", Fail, "GET /games answered %d: %s", a.Status, a.Raw)
		return nil, false
	}
	var games []game
	_ = json.Unmarshal(a.Data, &games)
	c.add("credential", Pass, "signed requests accepted; %d game(s) registered", len(games))

	if at, err := http.ParseTime(a.Date); err != nil {
		c.add("clock", Skip, "platform sent no Date header")
	} else if skew := c.cfg.Now().Sub(at).Abs(); skew > providerapi.MaxSkew/2 {
		c.add("clock", Fail, "%s off the platform's clock; requests are refused past %s", skew.Round(time.Second), providerapi.MaxSkew)
	} else {
		c.add("clock", Pass, "within %s of the platform's clock", max(skew, time.Second).Round(time.Second))
	}
	return games, true
}

// game: registered, and its launch URL answers.
func (c *checker) game(ctx context.Context, games []game, credOK bool) {
	if c.cfg.Game == "" || !credOK {
		c.add("game", Skip, "no game given, or no credential")
		c.add("launch URL", Skip, "no game")
		return
	}
	var g *game
	for i := range games {
		if games[i].Code == c.cfg.Game {
			g = &games[i]
		}
	}
	if g == nil {
		c.add("game", Fail, "%s is not one of the provider's games: register it with PUT /games/%s", c.cfg.Game, c.cfg.Game)
		c.add("launch URL", Skip, "no game")
		return
	}
	c.add("game", Pass, "%s (%s), status %s", g.Code, g.Name, g.Status)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.LaunchURL, nil)
	if err != nil {
		c.add("launch URL", Fail, "%q is not a URL: %v", g.LaunchURL, err)
		return
	}
	resp, err := c.plain.Do(req)
	if err != nil {
		c.add("launch URL", Fail, "%s unreachable from here: %v", g.LaunchURL, err)
		return
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		c.add("launch URL", Fail, "%s answered %d", g.LaunchURL, resp.StatusCode)
		return
	}
	c.add("launch URL", Pass, "%s answers %d", g.LaunchURL, resp.StatusCode)
}

// callback: the provider's endpoint takes platform's callbacks and nothing
// else. The sample's type is none the platform sends today: a provider
// acknowledges a callback it has no use for.
func (c *checker) callback(ctx context.Context) {
	names := []string{"callback: signed", "callback: retried", "callback: bad signature",
		"callback: stale time", "callback: other provider"}
	if c.cfg.CallbackURL == "" {
		for _, n := range names {
			c.add(n, Skip, "no callback URL given")
		}
		return
	}
	u, err := url.Parse(c.cfg.CallbackURL)
	if err != nil {
		c.add(names[0], Fail, "%q is not a URL: %v", c.cfg.CallbackURL, err)
		return
	}
	now := c.cfg.Now()
	body, _ := json.Marshal(providerapi.BalanceChanged{
		Event: providerapi.EventBalanceChanged, LedgerID: "conformance-" + strconv.FormatInt(now.UnixNano(), 10),
		UserID: "0", Type: "conformance_test", CreatedAt: now.UTC(),
	})
	send := func(provider, secret string, at time.Time, sig string) (int, error) {
		ts := strconv.FormatInt(at.Unix(), 10)
		if sig == "" {
			sig = providerapi.Sign(secret, provider, ts, http.MethodPost, u.RequestURI(), body)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.CallbackURL, bytes.NewReader(body))
		if err != nil {
			return 0, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(providerapi.HeaderProvider, provider)
		req.Header.Set(providerapi.HeaderTimestamp, ts)
		req.Header.Set(providerapi.HeaderSignature, sig)
		resp, err := c.noRedirect.Do(req)
		if err != nil {
			return 0, err
		}
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	}
	accept := func(name string, st int, err error) {
		switch {
		case err != nil:
			c.add(name, Fail, "unreachable: %v", err)
		case st >= 300 && st <= 399:
			c.add(name, Fail, "answered %d: the platform does not follow redirects; register the final URL", st)
		case st < 200 || st > 299:
			c.add(name, Fail, "answered %d: a callback it takes must get 2xx, or the platform sends it again", st)
		default:
			c.add(name, Pass, "answered %d", st)
		}
	}
	refuse := func(name string, st int, err error) {
		switch {
		case err != nil:
			c.add(name, Fail, "unreachable: %v", err)
		case st >= 200 && st <= 299:
			c.add(name, Fail, "answered %d: it must refuse a callback that is not the platform's", st)
		default:
			c.add(name, Pass, "refused with %d", st)
		}
	}
	st, err := send(c.cfg.Provider, c.cfg.Secret, now, "")
	accept(names[0], st, err)
	st, err = send(c.cfg.Provider, c.cfg.Secret, now, "")
	accept(names[1], st, err)
	st, err = send(c.cfg.Provider, c.cfg.Secret+"-wrong", now, "")
	refuse(names[2], st, err)
	st, err = send(c.cfg.Provider, c.cfg.Secret, now.Add(-2*providerapi.MaxSkew), "")
	refuse(names[3], st, err)
	st, err = send(c.cfg.Provider+"-other", c.cfg.Secret, now, "")
	refuse(names[4], st, err)
}
