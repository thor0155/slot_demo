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
	"strconv"
	"strings"
	"time"

	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/members"
	"slotdemo/admin/internal/service/upstream"
	paymentv1 "slotdemo/pkg/pb/slotdemo/payment/v1"
	platformv1 "slotdemo/pkg/pb/slotdemo/platform/v1"
	"slotdemo/pkg/pbx"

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

func figuresOf(f *platformv1.Figures) Figures {
	return Figures{Bets: f.GetBets(), Wins: f.GetWins(), GGR: f.GetGgr(), RTP: f.GetRtp(), Rounds: f.GetRounds(), Players: f.GetPlayers()}
}

// gameGroups are the groupings of platform's reports; "" is by day.
var gameGroups = map[string]platformv1.ReportGroup{
	"":      platformv1.ReportGroup_REPORT_GROUP_DAY,
	"day":   platformv1.ReportGroup_REPORT_GROUP_DAY,
	"month": platformv1.ReportGroup_REPORT_GROUP_MONTH,
	"year":  platformv1.ReportGroup_REPORT_GROUP_YEAR,
}

func gameGroup(group string) (platformv1.ReportGroup, error) {
	g, ok := gameGroups[group]
	if !ok {
		return 0, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "group: day, month or year")
	}
	return g, nil
}

// Revenue is platform's summary: one row per period, every period listed.
func (s *Service) Revenue(ctx context.Context, r Range, group string) ([]Period, error) {
	g, err := gameGroup(group)
	if err != nil {
		return nil, err
	}
	res, err := s.up.GameReports.GetSummary(ctx, &platformv1.GetSummaryRequest{From: r.From, To: r.To, Group: g})
	if err != nil {
		return nil, err
	}
	out := make([]Period, len(res.GetPeriods()))
	for i, p := range res.GetPeriods() {
		out[i] = Period{Period: p.GetPeriod(), Figures: figuresOf(p.GetFigures()), Bonuses: p.GetBonuses(), NGR: p.GetNgr(),
			Adjustments: p.GetAdjustments(), Deposits: p.GetDeposits(), NewWallets: p.GetNewWallets(), Closed: p.GetClosed()}
	}
	return out, nil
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
	g, err := gameGroup(group)
	if err != nil {
		return nil, err
	}
	res, err := s.up.GameReports.GetGameFigures(ctx, &platformv1.GetGameFiguresRequest{From: r.From, To: r.To, Group: g})
	if err != nil {
		return nil, err
	}
	out := make([]Game, len(res.GetGames()))
	for i, x := range res.GetGames() {
		out[i] = Game{GameCode: x.GetGameCode(), Provider: x.GetProvider(), Figures: figuresOf(x.GetFigures())}
	}
	return out, nil
}

// playerSorts are what the ranking is by; "" is ggr.
var playerSorts = map[string]platformv1.PlayerSort{
	"":     platformv1.PlayerSort_PLAYER_SORT_GGR,
	"ggr":  platformv1.PlayerSort_PLAYER_SORT_GGR,
	"bets": platformv1.PlayerSort_PLAYER_SORT_BETS,
	"wins": platformv1.PlayerSort_PLAYER_SORT_WINS,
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
	by, ok := playerSorts[sort]
	if !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "sort: ggr, bets or wins")
	}
	res, err := s.up.GameReports.GetTopPlayers(ctx, &platformv1.GetTopPlayersRequest{From: r.From, To: r.To,
		Sort: by, Limit: int32(limit)}) //nolint:gosec // the handler takes 1 to 100
	if err != nil {
		return nil, err
	}
	out := make([]Player, len(res.GetPlayers()))
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]uint64, 0, len(out))
	for i, x := range res.GetPlayers() {
		out[i] = Player{Rank: i + 1, UserID: strconv.FormatUint(x.GetUserId(), 10),
			Bets: x.GetBets(), Wins: x.GetWins(), GGR: x.GetGgr(), Rounds: x.GetRounds()}
		if x.GetUserId() > 0 {
			ids = append(ids, x.GetUserId())
		}
	}
	list, err := members.ByIDs(ctx, s.up, ids)
	if err != nil {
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

// reportGroups are the groupings of a report; "" is by day.
var reportGroups = map[string]paymentv1.ReportGroup{
	"":      paymentv1.ReportGroup_REPORT_GROUP_DAY,
	"day":   paymentv1.ReportGroup_REPORT_GROUP_DAY,
	"month": paymentv1.ReportGroup_REPORT_GROUP_MONTH,
	"year":  paymentv1.ReportGroup_REPORT_GROUP_YEAR,
}

// Payments is payment's cash report, by period, or by period and pack.
func (s *Service) Payments(ctx context.Context, r Range, group string, byPack bool) ([]Payment, error) {
	g, ok := reportGroups[group]
	if !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "group: day, month or year")
	}
	res, err := s.up.Reports.GetPaymentReport(ctx, &paymentv1.GetPaymentReportRequest{From: r.From, To: r.To, Group: g, ByPack: byPack})
	if err != nil {
		return nil, err
	}
	out := make([]Payment, len(res.GetRows()))
	for i, x := range res.GetRows() {
		out[i] = Payment{Period: x.GetPeriod(), PackCode: x.GetPackCode(), Created: x.GetCreated(), Paid: x.GetPaid(),
			PaidAmount: x.GetPaidAmount(), Credited: x.GetCredited(), CreditedCredits: x.GetCreditedCredits(),
			Failed: x.GetFailed(), Expired: x.GetExpired(), Closed: x.GetClosed()}
	}
	return out, nil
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

// Reconciliation kinds and statuses, as payment keeps them.
var (
	reconKinds = map[string]paymentv1.ReconKind{
		"provider": paymentv1.ReconKind_RECON_KIND_PROVIDER,
		"platform": paymentv1.ReconKind_RECON_KIND_PLATFORM,
	}
	runStatuses = map[string]paymentv1.ReconRunStatus{
		"running": paymentv1.ReconRunStatus_RECON_RUN_STATUS_RUNNING,
		"done":    paymentv1.ReconRunStatus_RECON_RUN_STATUS_DONE,
		"failed":  paymentv1.ReconRunStatus_RECON_RUN_STATUS_FAILED,
	}
	itemStatuses = map[string]paymentv1.ReconItemStatus{
		"open":     paymentv1.ReconItemStatus_RECON_ITEM_STATUS_OPEN,
		"resolved": paymentv1.ReconItemStatus_RECON_ITEM_STATUS_RESOLVED,
		"cleared":  paymentv1.ReconItemStatus_RECON_ITEM_STATUS_CLEARED,
	}
)

// enum is the value of name; "" is UNSPECIFIED (any), an unknown name an
// InvalidRequest.
func enum[V ~int32](m map[string]V, field, name string) (V, error) {
	if name == "" {
		return 0, nil
	}
	v, ok := m[name]
	if !ok {
		return 0, errorx.Errorf(errorx.ErrorCodeInvalidRequest, field+": unknown "+strconv.Quote(name))
	}
	return v, nil
}

// nameOf is the name of v; "" when unknown.
func nameOf[V comparable](m map[string]V, v V) string {
	for name, x := range m {
		if x == v {
			return name
		}
	}
	return ""
}

func runOf(r *paymentv1.ReconRun) Run {
	return Run{ID: strconv.FormatUint(r.GetId(), 10), Day: r.GetDay(), Kind: nameOf(reconKinds, r.GetKind()),
		Status: nameOf(runStatuses, r.GetStatus()), Matched: r.GetMatched(), Issues: r.GetIssues(), Cleared: r.GetCleared(),
		StartedBy: r.GetStartedBy(), Error: r.GetError(), StartedAt: r.GetStartedAt().AsTime(),
		FinishedAt: pbx.FromTimePtr(r.GetFinishedAt())}
}

// record is a side's record; null when that side has none.
func record(s string) json.RawMessage {
	if s == "" {
		return json.RawMessage("null")
	}
	return json.RawMessage(s)
}

func itemOf(it *paymentv1.ReconItem) Item {
	out := Item{ID: strconv.FormatUint(it.GetId(), 10), Day: it.GetDay(), Kind: nameOf(reconKinds, it.GetKind()),
		Issue: it.GetIssue(), Key: it.GetKey(), TradeNo: it.GetTradeNo(), Ours: record(it.GetOursJson()),
		Theirs: record(it.GetTheirsJson()), Status: nameOf(itemStatuses, it.GetStatus()),
		FirstRunID: strconv.FormatUint(it.GetFirstRunId(), 10), LastRunID: strconv.FormatUint(it.GetLastRunId(), 10),
		ResolvedBy: it.GetResolvedBy(), ResolvedAt: pbx.FromTimePtr(it.GetResolvedAt()), Note: it.GetNote(),
		UpdatedAt: it.GetUpdatedAt().AsTime()}
	if it.GetOrderId() != 0 {
		out.OrderID = strconv.FormatUint(it.GetOrderId(), 10)
	}
	return out
}

// RunQuery filters the runs; From and To are days.
type RunQuery struct {
	From, To, Kind string
	Page, Size     int
}

// Runs is a page of runs, newest first.
func (s *Service) Runs(ctx context.Context, f RunQuery) ([]Run, *upstream.Page, error) {
	kind, err := enum(reconKinds, "kind", f.Kind)
	if err != nil {
		return nil, nil, err
	}
	res, err := s.up.Recon.ListRuns(ctx, &paymentv1.ListRunsRequest{Page: pbx.Request(f.Page, f.Size), From: f.From, To: f.To, Kind: kind})
	if err != nil {
		return nil, nil, err
	}
	out := make([]Run, len(res.GetRuns()))
	for i, r := range res.GetRuns() {
		out[i] = runOf(r)
	}
	p := res.GetPage()
	return out, &upstream.Page{Page: int(p.GetPage()), Size: int(p.GetSize()), Total: p.GetTotal()}, nil
}

// Run is one run, to follow it until it is done or failed.
func (s *Service) Run(ctx context.Context, id uint64) (*Run, error) {
	res, err := s.up.Recon.GetRun(ctx, &paymentv1.GetRunRequest{Id: id})
	if err != nil {
		return nil, err
	}
	r := runOf(res.GetRun())
	return &r, nil
}

// Items is the issues of a run's day and kind as they stand.
func (s *Service) Items(ctx context.Context, runID uint64, status string) ([]Item, error) {
	st, err := enum(itemStatuses, "status", status)
	if err != nil {
		return nil, err
	}
	res, err := s.up.Recon.ListItems(ctx, &paymentv1.ListItemsRequest{RunId: runID, Status: st})
	if err != nil {
		return nil, err
	}
	out := make([]Item, len(res.GetItems()))
	for i, it := range res.GetItems() {
		out[i] = itemOf(it)
	}
	return out, nil
}

func operator(by admins.Actor) string { return "admin:" + strconv.FormatUint(by.Admin.ID, 10) }

// Start starts a run of a day and kind; it goes on in payment, and the
// answer is the run, running. payment refuses (Conflict) while one of that
// day and kind runs. The run, which names the admin, is recorded once
// payment started it.
func (s *Service) Start(ctx context.Context, by admins.Actor, day, kind string) (*Run, error) {
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "day: YYYY-MM-DD")
	}
	k, ok := reconKinds[kind]
	if !ok {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "kind: provider or platform")
	}
	res, err := s.up.Recon.StartRun(ctx, &paymentv1.StartRunRequest{Day: day, Kind: k, Operator: operator(by)})
	if err != nil {
		return nil, err
	}
	r := runOf(res.GetRun())
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionReconStart,
		TargetType: audit.TargetReconRun, TargetID: r.ID, After: map[string]string{"day": r.Day, "kind": r.Kind}, IP: by.IP})
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Resolve resolves an open issue with a note, which is also the audit
// entry's reason. payment refuses (Conflict) an issue that is not open, and
// keeps who resolved it, when and why.
func (s *Service) Resolve(ctx context.Context, by admins.Actor, id uint64, note string) (*Item, error) {
	note = strings.TrimSpace(note)
	if note == "" {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "a note is required")
	}
	res, err := s.up.Recon.ResolveItem(ctx, &paymentv1.ResolveItemRequest{Id: id, Note: note, Operator: operator(by)})
	if err != nil {
		return nil, err
	}
	it := itemOf(res.GetItem())
	err = s.audit.Write(ctx, audit.Entry{AdminID: by.Admin.ID, Action: audit.ActionReconResolve,
		TargetType: audit.TargetReconItem, TargetID: it.ID, Before: map[string]string{"status": "open"},
		After:  map[string]string{"status": it.Status, "day": it.Day, "kind": it.Kind, "issue": it.Issue, "key": it.Key},
		Reason: note, IP: by.IP})
	if err != nil {
		return nil, err
	}
	return &it, nil
}
