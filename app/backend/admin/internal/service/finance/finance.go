// Package finance is the finance pages of the admin web
// (docs/12-accounting.md#admin-finance-pages): the gaming reports of
// platform, the cash report and reconciliation of payment. admin computes
// no figure itself: each comes from the service that owns the money, and
// admin keeps only its audit log of the runs started, the issues resolved
// and the reports exported.
package finance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/members"
	"slotdemo/admin/internal/service/upstream"

	"github.com/google/wire"
	"github.com/thor0155/go-framework/errorx"
)

var ProvideSet = wire.NewSet(NewService)

type Service struct {
	up    *upstream.Services
	audit *audit.Service
}

func NewService(up *upstream.Services, a *audit.Service) *Service {
	return &Service{up: up, audit: a}
}

// Range is the reporting days asked for, YYYY-MM-DD, both included; the
// owning service checks them.
type Range struct {
	From string
	To   string
}

func (r Range) query() url.Values { return url.Values{"from": {r.From}, "to": {r.To}} }

// Figures are the gaming figures of a period or a game, in cents. RTP is
// Wins / Bets.
type Figures struct {
	Bets    int64   `json:"bets"`
	Wins    int64   `json:"wins"`
	GGR     int64   `json:"ggr"`
	RTP     float64 `json:"rtp"`
	Rounds  int64   `json:"rounds"`
	Players int64   `json:"players"`
}

// Period is one period of the revenue report. Closed: every day of it is
// closed, its figures no longer change.
type Period struct {
	Period string `json:"period"`
	Figures
	Bonuses     int64 `json:"bonuses"`
	NGR         int64 `json:"ngr"`
	Adjustments int64 `json:"adjustments"`
	Deposits    int64 `json:"deposits"`
	NewWallets  int64 `json:"new_wallets"`
	Closed      bool  `json:"closed"`
}

// Revenue is platform's summary: one row per period, every period listed.
func (s *Service) Revenue(ctx context.Context, r Range, group string) ([]Period, error) {
	q := r.query()
	q.Set("group", group)
	out := []Period{}
	_, err := s.up.Platform.Get(ctx, "/internal/v1/reports/summary", q, &out)
	return out, err
}

// Game is one game's figures over a range.
type Game struct {
	GameCode string `json:"game_code"`
	Provider string `json:"provider"`
	Figures
}

// Games is each game played in the range, the most bet first. group is
// the revenue report's grouping it goes with: the range is limited as for
// that grouping (10 years by year, say).
func (s *Service) Games(ctx context.Context, r Range, group string) ([]Game, error) {
	q := r.query()
	q.Set("group", group)
	out := []Game{}
	_, err := s.up.Platform.Get(ctx, "/internal/v1/reports/games", q, &out)
	return out, err
}

// Player is one player of the ranking, with the member's email and
// nickname (empty when the member is gone).
type Player struct {
	Rank     int    `json:"rank"`
	UserID   string `json:"user_id"`
	Email    string `json:"email"`
	Nickname string `json:"nickname"`
	Bets     int64  `json:"bets"`
	Wins     int64  `json:"wins"`
	GGR      int64  `json:"ggr"`
	Rounds   int64  `json:"rounds"`
}

// Players is platform's ranking of the range by sort (ggr, bets or wins),
// with each member's account from auth.
func (s *Service) Players(ctx context.Context, r Range, sort string, limit int) ([]Player, error) {
	q := r.query()
	q.Set("sort", sort)
	q.Set("limit", strconv.Itoa(limit))
	out := []Player{}
	if _, err := s.up.Platform.Get(ctx, "/internal/v1/reports/players", q, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]string, len(out))
	for i := range out {
		out[i].Rank = i + 1
		ids[i] = out[i].UserID
	}
	var list []members.Member
	uq := url.Values{"ids": {strings.Join(ids, ",")}, "size": {strconv.Itoa(len(ids))}}
	if _, err := s.up.Auth.Get(ctx, "/internal/v1/users", uq, &list); err != nil {
		return nil, err
	}
	byID := make(map[string]members.Member, len(list))
	for _, m := range list {
		byID[m.ID] = m
	}
	for i := range out {
		if m, ok := byID[out[i].UserID]; ok {
			out[i].Email, out[i].Nickname = m.Email, m.Nickname
		}
	}
	return out, nil
}

// Payment is one row of the cash report: a period, or a period and pack.
// PaidAmount is (simulated) TWD; CreditedCredits are cents.
type Payment struct {
	Period          string `json:"period"`
	PackCode        string `json:"pack_code,omitempty"`
	Created         int64  `json:"created"`
	Paid            int64  `json:"paid"`
	PaidAmount      int64  `json:"paid_amount"`
	Credited        int64  `json:"credited"`
	CreditedCredits int64  `json:"credited_credits"`
	Failed          int64  `json:"failed"`
	Expired         int64  `json:"expired"`
	Closed          bool   `json:"closed"`
}

// Payments is payment's cash report, by period, or by period and pack.
func (s *Service) Payments(ctx context.Context, r Range, group string, byPack bool) ([]Payment, error) {
	q := r.query()
	q.Set("group", group)
	if byPack {
		q.Set("by", "pack")
	}
	out := []Payment{}
	_, err := s.up.Payment.Get(ctx, "/internal/v1/reports/payments", q, &out)
	return out, err
}

// Export records that an admin downloaded a report: what, and for which
// range, before the file is sent.
func (s *Service) Export(ctx context.Context, by admins.Actor, report string, params map[string]string, rows int) error {
	after := map[string]any{"rows": rows}
	for k, v := range params {
		after[k] = v
	}
	return s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionReportExport,
		TargetType: audit.TargetReport, TargetID: report, After: after, IP: by.IP})
}

// Run is a reconciliation run, as payment keeps it.
type Run struct {
	ID         string     `json:"id"`
	Day        string     `json:"day"`
	Kind       string     `json:"kind"`
	Status     string     `json:"status"`
	Matched    int64      `json:"matched"`
	Issues     int64      `json:"issues"`
	Cleared    int64      `json:"cleared"`
	StartedBy  string     `json:"started_by"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at"`
}

// Item is an issue of a day and kind: ours and theirs are each side's
// record, null when that side has none.
type Item struct {
	ID         string          `json:"id"`
	Day        string          `json:"day"`
	Kind       string          `json:"kind"`
	Issue      string          `json:"issue"`
	Key        string          `json:"key"`
	OrderID    string          `json:"order_id"`
	TradeNo    string          `json:"trade_no"`
	Ours       json.RawMessage `json:"ours"`
	Theirs     json.RawMessage `json:"theirs"`
	Status     string          `json:"status"`
	FirstRunID string          `json:"first_run_id"`
	LastRunID  string          `json:"last_run_id"`
	ResolvedBy string          `json:"resolved_by,omitempty"`
	ResolvedAt *time.Time      `json:"resolved_at,omitempty"`
	Note       string          `json:"note,omitempty"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// RunQuery filters the runs; From and To are days.
type RunQuery struct {
	From, To, Kind string
	Page, Size     int
}

// Runs is a page of runs, newest first.
func (s *Service) Runs(ctx context.Context, f RunQuery) ([]Run, *upstream.Page, error) {
	q := url.Values{"page": {strconv.Itoa(f.Page)}, "size": {strconv.Itoa(f.Size)}}
	for k, v := range map[string]string{"from": f.From, "to": f.To, "kind": f.Kind} {
		if v != "" {
			q.Set(k, v)
		}
	}
	out := []Run{}
	p, err := s.up.Payment.Get(ctx, "/internal/v1/reconciliations", q, &out)
	return out, p, err
}

func runPath(id uint64) string { return "/internal/v1/reconciliations/" + strconv.FormatUint(id, 10) }

// Run is one run, to follow it until it is done or failed.
func (s *Service) Run(ctx context.Context, id uint64) (*Run, error) {
	var r Run
	if _, err := s.up.Payment.Get(ctx, runPath(id), nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Items is the issues of a run's day and kind as they stand.
func (s *Service) Items(ctx context.Context, runID uint64, status string) ([]Item, error) {
	var q url.Values
	if status != "" {
		q = url.Values{"status": {status}}
	}
	out := []Item{}
	_, err := s.up.Payment.Get(ctx, runPath(runID)+"/items", q, &out)
	return out, err
}

func operator(by admins.Actor) string { return "admin:" + strconv.FormatUint(by.Admin.ID, 10) }

// Start starts a run of a day and kind; it goes on in payment, and the
// answer is the run, running. payment refuses (409) while one of that day
// and kind runs. The run, which names the admin, is recorded once payment
// started it.
func (s *Service) Start(ctx context.Context, by admins.Actor, day, kind string) (*Run, error) {
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "day: YYYY-MM-DD")
	}
	var r Run
	_, err := s.up.Payment.Do(ctx, http.MethodPost, "/internal/v1/reconciliations",
		map[string]string{"day": day, "kind": kind, "operator": operator(by)}, &r)
	if err != nil {
		return nil, err
	}
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionReconStart,
		TargetType: audit.TargetReconRun, TargetID: r.ID, After: map[string]string{"day": r.Day, "kind": r.Kind}, IP: by.IP})
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Resolve resolves an open issue with a note, which is also the audit
// entry's reason. payment refuses (409) an issue that is not open, and
// keeps who resolved it, when and why.
func (s *Service) Resolve(ctx context.Context, by admins.Actor, id uint64, note string) (*Item, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "a note is required")
	}
	var it Item
	_, err := s.up.Payment.Do(ctx, http.MethodPost, "/internal/v1/reconciliations/items/"+strconv.FormatUint(id, 10)+"/resolve",
		map[string]string{"note": note, "operator": operator(by)}, &it)
	if err != nil {
		return nil, err
	}
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionReconResolve,
		TargetType: audit.TargetReconItem, TargetID: it.ID, Before: map[string]string{"status": "open"},
		After:  map[string]string{"status": it.Status, "day": it.Day, "kind": it.Kind, "issue": it.Issue, "key": it.Key},
		Reason: note, IP: by.IP})
	if err != nil {
		return nil, err
	}
	return &it, nil
}
