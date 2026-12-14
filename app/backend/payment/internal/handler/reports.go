package handler

import (
	"encoding/json"
	"strconv"
	"time"

	"slotdemo/payment/internal/dao/recond"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/payment/internal/service/infra"
	"slotdemo/payment/internal/service/recon"
	"slotdemo/payment/internal/service/reports"
	"slotdemo/pkg/reportday"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// financeController serves the cash report and reconciliation to admin
// (docs/12-accounting.md#internal-api), behind the internal token.
type financeController struct {
	reports *reports.Service
	recon   *recon.Service
	token   infra.InternalToken
}

func NewFinanceController(r *reports.Service, rc *recon.Service, token infra.InternalToken) *financeController {
	return &financeController{reports: r, recon: rc, token: token}
}

func (ctrl *financeController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/internal/v1", httpx.RequireInternalToken(string(ctrl.token)))
	g.GET("/reports/payments", httpx.Handle(ctrl.payments))
	g.POST("/reports/rebuild", httpx.Handle(ctrl.rebuild))
	g.GET("/reconciliations", httpx.Handle(ctrl.runs))
	g.POST("/reconciliations", httpx.Handle(ctrl.start))
	g.GET("/reconciliations/:id", httpx.Handle(ctrl.run))
	g.GET("/reconciliations/:id/items", httpx.Handle(ctrl.items))
	g.POST("/reconciliations/items/:id/resolve", httpx.Handle(ctrl.resolve))
}

type paymentsQuery struct {
	From  string `form:"from" binding:"required"`
	To    string `form:"to" binding:"required"`
	Group string `form:"group" binding:"omitempty,oneof=day month year"`
	By    string `form:"by" binding:"omitempty,oneof=pack"`
}

func (ctrl *financeController) payments(c *gin.Context) error {
	var q paymentsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	if q.Group == "" {
		q.Group = reportday.GroupDay
	}
	r, err := reportday.ParseRange(q.From, q.To, q.Group)
	if err != nil {
		return err
	}
	list, err := ctrl.reports.Payments(c.Request.Context(), r, q.Group, q.By == "pack")
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

type rebuildReq struct {
	From string `json:"from" binding:"required"`
	To   string `json:"to" binding:"required"`
}

// rebuild rebuilds the days of a range, closed ones too.
func (ctrl *financeController) rebuild(c *gin.Context) error {
	var req rebuildReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	r, err := reportday.ParseRange(req.From, req.To, "")
	if err != nil {
		return err
	}
	list, err := ctrl.reports.RebuildRange(c.Request.Context(), r)
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

// runView is a reconciliation run as the API shows it.
type runView struct {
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

func viewRun(r *entity.ReconRun) runView {
	return runView{ID: strconv.FormatUint(r.ID, 10), Day: r.Day.Format(time.DateOnly), Kind: r.Kind, Status: r.Status,
		Matched: r.Matched, Issues: r.Issues, Cleared: r.Cleared, StartedBy: r.StartedBy, Error: r.Error,
		StartedAt: r.StartedAt, FinishedAt: r.FinishedAt}
}

// itemView is an issue as the API shows it; ours and theirs are each
// side's record, null when that side has none.
type itemView struct {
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

func raw(s string) json.RawMessage {
	if s == "" {
		return json.RawMessage("null")
	}
	return json.RawMessage(s)
}

func viewItem(it *entity.ReconItem) itemView {
	v := itemView{ID: strconv.FormatUint(it.ID, 10), Day: it.Day.Format(time.DateOnly), Kind: it.Kind, Issue: it.Issue,
		Key: it.ItemKey, TradeNo: it.TradeNo, Ours: raw(it.Ours), Theirs: raw(it.Theirs), Status: it.Status,
		FirstRunID: strconv.FormatUint(it.FirstRunID, 10), LastRunID: strconv.FormatUint(it.LastRunID, 10),
		ResolvedBy: it.ResolvedBy, ResolvedAt: it.ResolvedAt, Note: it.Note, UpdatedAt: it.UpdatedAt}
	if it.OrderID != 0 {
		v.OrderID = strconv.FormatUint(it.OrderID, 10)
	}
	return v
}

type runsQuery struct {
	httpx.PageQuery
	From string `form:"from"`
	To   string `form:"to"`
	Kind string `form:"kind" binding:"omitempty,oneof=provider platform"`
}

func optDay(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "from and to: YYYY-MM-DD")
	}
	return &d, nil
}

func (ctrl *financeController) runs(c *gin.Context) error {
	var q runsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	from, err := optDay(q.From)
	if err != nil {
		return err
	}
	to, err := optDay(q.To)
	if err != nil {
		return err
	}
	list, total, err := ctrl.recon.Runs(c.Request.Context(), recond.RunFilter{From: from, To: to, Kind: q.Kind,
		Offset: q.Offset(), Limit: q.Size})
	if err != nil {
		return err
	}
	out := make([]runView, len(list))
	for i, r := range list {
		out[i] = viewRun(r)
	}
	httpx.List(c, out, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

type startReq struct {
	Day      string `json:"day" binding:"required"`
	Kind     string `json:"kind" binding:"required,oneof=provider platform"`
	Operator string `json:"operator" binding:"required,max=64"`
}

// start starts a run and answers with it, running: poll it until it is
// done or failed.
func (ctrl *financeController) start(c *gin.Context) error {
	var req startReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	day, err := time.Parse(time.DateOnly, req.Day)
	if err != nil {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "day: YYYY-MM-DD")
	}
	if req.Operator == recond.ScheduleStarter {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "operator: not "+recond.ScheduleStarter)
	}
	r, err := ctrl.recon.Start(c.Request.Context(), day, req.Kind, req.Operator)
	if err != nil {
		return err
	}
	httpx.OK(c, viewRun(r))
	return nil
}

func runID(c *gin.Context) (uint64, error) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		return 0, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bad id")
	}
	return id, nil
}

func (ctrl *financeController) run(c *gin.Context) error {
	id, err := runID(c)
	if err != nil {
		return err
	}
	r, err := ctrl.recon.Run(c.Request.Context(), id)
	if err != nil {
		return err
	}
	httpx.OK(c, viewRun(r))
	return nil
}

type itemsQuery struct {
	Status string `form:"status" binding:"omitempty,oneof=open resolved cleared"`
}

func (ctrl *financeController) items(c *gin.Context) error {
	id, err := runID(c)
	if err != nil {
		return err
	}
	var q itemsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	list, err := ctrl.recon.Items(c.Request.Context(), id, q.Status)
	if err != nil {
		return err
	}
	out := make([]itemView, len(list))
	for i, it := range list {
		out[i] = viewItem(it)
	}
	httpx.OK(c, out)
	return nil
}

type resolveReq struct {
	Note     string `json:"note" binding:"required,max=255"`
	Operator string `json:"operator" binding:"required,max=64"`
}

func (ctrl *financeController) resolve(c *gin.Context) error {
	id, err := runID(c)
	if err != nil {
		return err
	}
	var req resolveReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	it, err := ctrl.recon.Resolve(c.Request.Context(), id, req.Note, req.Operator)
	if err != nil {
		return err
	}
	httpx.OK(c, viewItem(it))
	return nil
}
