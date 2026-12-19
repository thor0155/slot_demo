package handler

import (
	"net/url"
	"strconv"
	"time"

	"slotdemo/admin/internal/service/members"
	"slotdemo/admin/internal/service/rbac"
	"slotdemo/admin/internal/service/upstream"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// membersController serves the members, their wallets and the records
// (ledger, rounds, top-up orders), all held by other services.
type membersController struct {
	auth    *authenticated
	members *members.Service
	records *members.Records
	limiter *httpx.RateLimiter
}

func NewMembersController(auth *authenticated, m *members.Service, r *members.Records, l *httpx.RateLimiter) *membersController {
	return &membersController{auth: auth, members: m, records: r, limiter: l}
}

func (ctrl *membersController) Register(rg *gin.RouterGroup) {
	g := rg.Group(Prefix, ctrl.auth.handlers()...)
	view := rbac.Require(rbac.PermMembersView)
	g.GET("/members", view, httpx.Handle(ctrl.list))
	g.GET("/members/:id", view, httpx.Handle(ctrl.get))
	g.PUT("/members/:id/status", rbac.Require(rbac.PermMembersStatus), httpx.Handle(ctrl.setStatus))
	g.POST("/members/:id/kick", rbac.Require(rbac.PermMembersKick), httpx.Handle(ctrl.kick))
	g.GET("/players/online", view, httpx.Handle(ctrl.online))
	g.GET("/members/:id/wallet", view, httpx.Handle(ctrl.wallet))
	g.POST("/members/:id/wallet/adjust", rbac.RequireAny(rbac.PermWalletAdjust, rbac.PermWalletBonus),
		ctrl.limiter.BySubject("adjust", limitAdjust), httpx.Handle(ctrl.adjust))
	g.GET("/ledger", view, httpx.Handle(ctrl.ledger))
	g.GET("/rounds", view, httpx.Handle(ctrl.rounds))
	g.GET("/rounds/:id", view, httpx.Handle(ctrl.round))
	g.GET("/payments", view, httpx.Handle(ctrl.payments))
}

type membersQuery struct {
	httpx.PageQuery
	Keyword string `form:"keyword" binding:"max=254"`
	Status  string `form:"status" binding:"omitempty,oneof=pending active banned"`
}

func (ctrl *membersController) list(c *gin.Context) error {
	var q membersQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, page, err := ctrl.members.List(c.Request.Context(), q.Keyword, q.Status, q.Page, q.Size)
	if err != nil {
		return err
	}
	if list == nil {
		list = []members.Member{}
	}
	httpx.List(c, list, pageOr(page, q.PageQuery))
	return nil
}

func (ctrl *membersController) get(c *gin.Context) error {
	id, err := idParam(c)
	if err != nil {
		return err
	}
	d, err := ctrl.members.Get(c.Request.Context(), id)
	if err != nil {
		return err
	}
	httpx.OK(c, d)
	return nil
}

func (ctrl *membersController) wallet(c *gin.Context) error {
	id, err := idParam(c)
	if err != nil {
		return err
	}
	d, err := ctrl.members.Get(c.Request.Context(), id)
	if err != nil {
		return err
	}
	httpx.OK(c, d.Wallet)
	return nil
}

type statusReq struct {
	Status string `json:"status" binding:"required,oneof=active banned"`
	Reason string `json:"reason" binding:"required,max=255"`
}

func (ctrl *membersController) setStatus(c *gin.Context) error {
	id, err := idParam(c)
	if err != nil {
		return err
	}
	var req statusReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	m, err := ctrl.members.SetStatus(c.Request.Context(), actor(c), id, req.Status, req.Reason)
	if err != nil {
		return err
	}
	httpx.OK(c, m)
	return nil
}

type kickReq struct {
	Reason string `json:"reason" binding:"required,max=255"`
}

func (ctrl *membersController) kick(c *gin.Context) error {
	id, err := idParam(c)
	if err != nil {
		return err
	}
	var req kickReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	n, err := ctrl.members.Kick(c.Request.Context(), actor(c), id, req.Reason)
	if err != nil {
		return err
	}
	httpx.OK(c, gin.H{"sessions": n})
	return nil
}

// online pages through the connected players; the page total is how many
// are connected.
func (ctrl *membersController) online(c *gin.Context) error {
	var q httpx.PageQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	v, err := ctrl.members.Online(c.Request.Context(), q.Page, q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, v.Members, httpx.Page{Page: q.Page, Size: q.Size, Total: int64(v.Count)})
	return nil
}

type adjustReq struct {
	Kind           string `json:"kind" binding:"required,oneof=bonus correction"`
	Amount         int64  `json:"amount" binding:"required"` // cents, signed
	Reason         string `json:"reason" binding:"required,max=255"`
	IdempotencyKey string `json:"idempotency_key" binding:"required,min=8,max=64"`
}

func (ctrl *membersController) adjust(c *gin.Context) error {
	id, err := idParam(c)
	if err != nil {
		return err
	}
	var req adjustReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	e, err := ctrl.members.Adjust(c.Request.Context(), actor(c), id,
		members.AdjustInput{Kind: req.Kind, Amount: req.Amount, Reason: req.Reason, IdempotencyKey: req.IdempotencyKey})
	if err != nil {
		return err
	}
	httpx.OK(c, e)
	return nil
}

// The ledger query (platform, over HTTP) hands on only the filters platform
// knows, and platform validates them. The bet and order searches (game and
// payment, over gRPC) read their own: roundsQuery, paymentsQuery.
var ledgerFilters = []string{"user_id", "type", "from", "to"}

// filters copies the paging and the named filters of the request.
func filters(c *gin.Context, names []string) (url.Values, httpx.PageQuery, error) {
	var p httpx.PageQuery
	if err := httpx.BindQuery(c, &p); err != nil {
		return nil, p, err
	}
	p.Normalize()
	in := c.Request.URL.Query()
	out := url.Values{}
	for _, n := range names {
		if v := in.Get(n); v != "" {
			out.Set(n, v)
		}
	}
	out.Set("page", itoa(p.Page))
	out.Set("size", itoa(p.Size))
	return out, p, nil
}

func (ctrl *membersController) ledger(c *gin.Context) error {
	q, p, err := filters(c, ledgerFilters)
	if err != nil {
		return err
	}
	data, page, err := ctrl.records.Ledger(c.Request.Context(), q)
	if err != nil {
		return err
	}
	httpx.List(c, data, pageOr(page, p))
	return nil
}

// roundsQuery is the bet search; from and to are RFC 3339 times.
type roundsQuery struct {
	httpx.PageQuery
	UserID   uint64     `form:"user_id"`
	GameCode string     `form:"game_code" binding:"max=32"`
	MinWin   int64      `form:"min_win"`
	From     *time.Time `form:"from" time_format:"2006-01-02T15:04:05Z07:00"`
	To       *time.Time `form:"to" time_format:"2006-01-02T15:04:05Z07:00"`
}

func (ctrl *membersController) rounds(c *gin.Context) error {
	var q roundsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, page, err := ctrl.records.Rounds(c.Request.Context(), members.RoundFilter{
		Page: q.Page, Size: q.Size, UserID: q.UserID, GameCode: q.GameCode, MinWin: q.MinWin, From: q.From, To: q.To})
	if err != nil {
		return err
	}
	httpx.List(c, list, *page)
	return nil
}

func (ctrl *membersController) round(c *gin.Context) error {
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	data, err := ctrl.records.Round(c.Request.Context(), id)
	if err != nil {
		return err
	}
	httpx.OK(c, data)
	return nil
}

// paymentsQuery is the top-up order search; from and to are RFC 3339 times.
type paymentsQuery struct {
	httpx.PageQuery
	ID     uint64     `form:"id"`
	UserID uint64     `form:"user_id"`
	Status string     `form:"status" binding:"omitempty,oneof=pending paid credited failed expired"`
	From   *time.Time `form:"from" time_format:"2006-01-02T15:04:05Z07:00"`
	To     *time.Time `form:"to" time_format:"2006-01-02T15:04:05Z07:00"`
}

func (ctrl *membersController) payments(c *gin.Context) error {
	var q paymentsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, page, err := ctrl.records.Payments(c.Request.Context(), members.OrderFilter{
		Page: q.Page, Size: q.Size, ID: q.ID, UserID: q.UserID, Status: q.Status, From: q.From, To: q.To})
	if err != nil {
		return err
	}
	httpx.List(c, list, *page)
	return nil
}

// idParam reads the id of the path (a member, an announcement); ids start at 1.
func idParam(c *gin.Context) (uint64, error) {
	id, err := httpx.PathUint64(c, "id")
	if err == nil && id == 0 {
		err = errorx.Errorf(errorx.ErrorCodeInvalidRequest, "invalid id")
	}
	return id, err
}

// pageOr is the service's paging, or the request's when it sent none.
func pageOr(p *upstream.Page, q httpx.PageQuery) httpx.Page {
	if p != nil {
		return *p
	}
	return httpx.Page{Page: q.Page, Size: q.Size}
}

func itoa(n int) string { return strconv.Itoa(n) }
