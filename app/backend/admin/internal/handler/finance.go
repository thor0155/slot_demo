package handler

import (
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"

	"slotdemo/admin/internal/service/finance"
	"slotdemo/admin/internal/service/rbac"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

// financeController serves the finance pages (docs/12-accounting.md#admin-finance-pages):
// the reports, each also as CSV, and reconciliation.
type financeController struct {
	auth    *authenticated
	finance *finance.Service
}

func NewFinanceController(auth *authenticated, f *finance.Service) *financeController {
	return &financeController{auth: auth, finance: f}
}

func (ctrl *financeController) Register(rg *gin.RouterGroup) {
	g := rg.Group(Prefix, ctrl.auth.handlers()...)
	reports := rbac.Require(rbac.PermReportsView)
	g.GET("/reports/revenue", reports, httpx.Handle(ctrl.revenue))
	g.GET("/reports/games", reports, httpx.Handle(ctrl.games))
	g.GET("/reports/players", reports, httpx.Handle(ctrl.players))
	g.GET("/reports/payments", reports, httpx.Handle(ctrl.payments))
	recon := rbac.Require(rbac.PermReconManage)
	g.GET("/reconciliations", recon, httpx.Handle(ctrl.runs))
	g.POST("/reconciliations", recon, httpx.Handle(ctrl.start))
	g.GET("/reconciliations/:id", recon, httpx.Handle(ctrl.run))
	g.GET("/reconciliations/:id/items", recon, httpx.Handle(ctrl.items))
	g.POST("/reconciliations/items/:id/resolve", recon, httpx.Handle(ctrl.resolve))
}

type reportQuery struct {
	From   string `form:"from" binding:"required,max=10"`
	To     string `form:"to" binding:"required,max=10"`
	Format string `form:"format" binding:"omitempty,oneof=json csv"`
}

func (q reportQuery) rng() finance.Range { return finance.Range{From: q.From, To: q.To} }

func (q reportQuery) csv() bool { return q.Format == "csv" }

type groupedQuery struct {
	reportQuery
	Group string `form:"group" binding:"omitempty,oneof=day month year"`
}

func (q *groupedQuery) group() string {
	if q.Group == "" {
		q.Group = "day"
	}
	return q.Group
}

func (ctrl *financeController) revenue(c *gin.Context) error {
	var q groupedQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	list, err := ctrl.finance.Revenue(c.Request.Context(), q.rng(), q.group())
	if err != nil || !q.csv() {
		return answer(c, list, err)
	}
	rows := [][]string{{"period", "bets", "wins", "ggr", "rtp", "bonuses", "ngr", "adjustments", "deposits",
		"rounds", "players", "new_wallets", "closed"}}
	for _, p := range list {
		rows = append(rows, []string{p.Period, cents(p.Bets), cents(p.Wins), cents(p.GGR), rate(p.RTP),
			cents(p.Bonuses), cents(p.NGR), cents(p.Adjustments), cents(p.Deposits), num(p.Rounds), num(p.Players),
			num(p.NewWallets), strconv.FormatBool(p.Closed)})
	}
	return ctrl.export(c, "revenue", map[string]string{"from": q.From, "to": q.To, "group": q.Group}, rows)
}

func (ctrl *financeController) games(c *gin.Context) error {
	var q groupedQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	list, err := ctrl.finance.Games(c.Request.Context(), q.rng(), q.group())
	if err != nil || !q.csv() {
		return answer(c, list, err)
	}
	rows := [][]string{{"game_code", "provider", "bets", "wins", "ggr", "rtp", "rounds", "players"}}
	for _, g := range list {
		rows = append(rows, []string{text(g.GameCode), text(g.Provider), cents(g.Bets), cents(g.Wins), cents(g.GGR),
			rate(g.RTP), num(g.Rounds), num(g.Players)})
	}
	return ctrl.export(c, "games", map[string]string{"from": q.From, "to": q.To, "group": q.Group}, rows)
}

type playersQuery struct {
	reportQuery
	Sort  string `form:"sort" binding:"omitempty,oneof=ggr bets wins"`
	Limit int    `form:"limit" binding:"omitempty,min=1,max=100"`
}

func (ctrl *financeController) players(c *gin.Context) error {
	var q playersQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	if q.Sort == "" {
		q.Sort = "ggr"
	}
	if q.Limit == 0 {
		q.Limit = 20
	}
	list, err := ctrl.finance.Players(c.Request.Context(), q.rng(), q.Sort, q.Limit)
	if err != nil || !q.csv() {
		return answer(c, list, err)
	}
	rows := [][]string{{"rank", "user_id", "email", "nickname", "bets", "wins", "ggr", "rounds"}}
	for _, p := range list {
		rows = append(rows, []string{strconv.Itoa(p.Rank), p.UserID, text(p.Email), text(p.Nickname), cents(p.Bets),
			cents(p.Wins), cents(p.GGR), num(p.Rounds)})
	}
	return ctrl.export(c, "players", map[string]string{"from": q.From, "to": q.To, "sort": q.Sort,
		"limit": strconv.Itoa(q.Limit)}, rows)
}

type paymentsReportQuery struct {
	groupedQuery
	By string `form:"by" binding:"omitempty,oneof=pack"`
}

func (ctrl *financeController) payments(c *gin.Context) error {
	var q paymentsReportQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	list, err := ctrl.finance.Payments(c.Request.Context(), q.rng(), q.group(), q.By == "pack")
	if err != nil || !q.csv() {
		return answer(c, list, err)
	}
	rows := [][]string{{"period", "pack_code", "created", "paid", "paid_amount_twd", "credited", "credited_credits",
		"failed", "expired", "closed"}}
	for _, p := range list {
		rows = append(rows, []string{p.Period, text(p.PackCode), num(p.Created), num(p.Paid), num(p.PaidAmount),
			num(p.Credited), cents(p.CreditedCredits), num(p.Failed), num(p.Expired), strconv.FormatBool(p.Closed)})
	}
	params := map[string]string{"from": q.From, "to": q.To, "group": q.Group}
	if q.By != "" {
		params["by"] = q.By
	}
	return ctrl.export(c, "payments", params, rows)
}

func answer[T any](c *gin.Context, data T, err error) error {
	if err != nil {
		return err
	}
	httpx.OK(c, data)
	return nil
}

// export records the download, then sends rows (the header first) as a
// CSV file named after the report and its range. The file starts with a
// byte order mark, so spreadsheets read it as UTF-8.
func (ctrl *financeController) export(c *gin.Context, report string, params map[string]string, rows [][]string) error {
	if err := ctrl.finance.Export(c.Request.Context(), actor(c), report, params, len(rows)-1); err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&b)
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	name := fmt.Sprintf("%s_%s_%s.csv", report, params["from"], params["to"])
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("Cache-Control", "no-store")
	c.Data(200, "text/csv; charset=utf-8", []byte(b.String()))
	return nil
}

// cents is an amount of cents as a decimal: -12345 → "-123.45".
func cents(v int64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

func num(v int64) string { return strconv.FormatInt(v, 10) }

func rate(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

// text keeps a spreadsheet from reading a value as a formula: one starting
// with = + - @ or a tab or carriage return gets a leading quote.
func text(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

type runsQuery struct {
	httpx.PageQuery
	From string `form:"from" binding:"max=10"`
	To   string `form:"to" binding:"max=10"`
	Kind string `form:"kind" binding:"omitempty,oneof=provider platform"`
}

func (ctrl *financeController) runs(c *gin.Context) error {
	var q runsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, page, err := ctrl.finance.Runs(c.Request.Context(), finance.RunQuery{From: q.From, To: q.To, Kind: q.Kind,
		Page: q.Page, Size: q.Size})
	if err != nil {
		return err
	}
	httpx.List(c, list, pageOr(page, q.PageQuery))
	return nil
}

type startReq struct {
	Day  string `json:"day" binding:"required,max=10"`
	Kind string `json:"kind" binding:"required,oneof=provider platform"`
}

func (ctrl *financeController) start(c *gin.Context) error {
	var req startReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	r, err := ctrl.finance.Start(c.Request.Context(), actor(c), req.Day, req.Kind)
	return answer(c, r, err)
}

func (ctrl *financeController) run(c *gin.Context) error {
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	r, err := ctrl.finance.Run(c.Request.Context(), id)
	return answer(c, r, err)
}

type itemsQuery struct {
	Status string `form:"status" binding:"omitempty,oneof=open resolved cleared"`
}

func (ctrl *financeController) items(c *gin.Context) error {
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	var q itemsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	list, err := ctrl.finance.Items(c.Request.Context(), id, q.Status)
	return answer(c, list, err)
}

type resolveReq struct {
	Note string `json:"note" binding:"required,max=255"`
}

func (ctrl *financeController) resolve(c *gin.Context) error {
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	var req resolveReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	it, err := ctrl.finance.Resolve(c.Request.Context(), actor(c), id, req.Note)
	return answer(c, it, err)
}
