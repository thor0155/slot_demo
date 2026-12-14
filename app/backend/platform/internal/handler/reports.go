package handler

import (
	"slotdemo/platform/internal/service/infra"
	"slotdemo/platform/internal/service/reports"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

// reportsController serves the gaming reports to admin
// (docs/12-accounting.md#internal-report-api), behind the internal token.
type reportsController struct {
	reports *reports.Service
	token   infra.InternalToken
}

func NewReportsController(r *reports.Service, token infra.InternalToken) *reportsController {
	return &reportsController{reports: r, token: token}
}

func (ctrl *reportsController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/internal/v1/reports", httpx.RequireInternalToken(string(ctrl.token)))
	g.GET("/summary", httpx.Handle(ctrl.summary))
	g.GET("/games", httpx.Handle(ctrl.games))
	g.GET("/players", httpx.Handle(ctrl.players))
	g.GET("/deposits", httpx.Handle(ctrl.deposits))
	g.POST("/rebuild", httpx.Handle(ctrl.rebuild))
}

type dayRangeQuery struct {
	From string `form:"from" binding:"required"`
	To   string `form:"to" binding:"required"`
}

func bindRange(c *gin.Context, q any, r *dayRangeQuery, group string) (reports.Range, error) {
	if err := httpx.BindQuery(c, q); err != nil {
		return reports.Range{}, err
	}
	return reports.ParseRange(r.From, r.To, group)
}

type summaryQuery struct {
	dayRangeQuery
	Group string `form:"group" binding:"omitempty,oneof=day month year"`
}

func (ctrl *reportsController) summary(c *gin.Context) error {
	var q summaryQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	if q.Group == "" {
		q.Group = reports.GroupDay
	}
	r, err := reports.ParseRange(q.From, q.To, q.Group)
	if err != nil {
		return err
	}
	list, err := ctrl.reports.Summary(c.Request.Context(), r, q.Group)
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

// gamesQuery takes the grouping of the summary it goes with, for its range
// limit only: the games are summed over the whole range.
type gamesQuery struct {
	dayRangeQuery
	Group string `form:"group" binding:"omitempty,oneof=day month year"`
}

func (ctrl *reportsController) games(c *gin.Context) error {
	var q gamesQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	r, err := reports.ParseRange(q.From, q.To, q.Group)
	if err != nil {
		return err
	}
	list, err := ctrl.reports.Games(c.Request.Context(), r)
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

type playersQuery struct {
	dayRangeQuery
	Sort  string `form:"sort"`
	Limit int    `form:"limit"`
}

func (ctrl *reportsController) players(c *gin.Context) error {
	var q playersQuery
	r, err := bindRange(c, &q, &q.dayRangeQuery, "")
	if err != nil {
		return err
	}
	if q.Sort == "" {
		q.Sort = "ggr"
	}
	if q.Limit == 0 {
		q.Limit = 20
	}
	list, err := ctrl.reports.Players(c.Request.Context(), r, q.Sort, q.Limit)
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

type depositsQuery struct {
	dayRangeQuery
	After string `form:"after"`
	Limit int    `form:"limit"`
}

func (ctrl *reportsController) deposits(c *gin.Context) error {
	var q depositsQuery
	r, err := bindRange(c, &q, &q.dayRangeQuery, "")
	if err != nil {
		return err
	}
	if q.Limit == 0 {
		q.Limit = 500
	}
	list, err := ctrl.reports.Deposits(c.Request.Context(), r, q.After, q.Limit)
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

// rebuild rebuilds the days of a range, closed ones too: after a fix to the
// data, or to see today's figures now rather than at the next run.
func (ctrl *reportsController) rebuild(c *gin.Context) error {
	var req rebuildReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	r, err := reports.ParseRange(req.From, req.To, "")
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
