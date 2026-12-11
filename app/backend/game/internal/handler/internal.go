package handler

import (
	"time"

	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/dao/walletd"
	"slotdemo/game/internal/protocol"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/notify"
	"slotdemo/game/internal/service/rounds"
	"slotdemo/game/internal/service/settings"
	"slotdemo/game/internal/service/wallets"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// internalController serves /internal/v1 for the admin and payment services.
// The gateway never routes /internal; the shared token is a second line of
// defence.
type internalController struct {
	wallets  *wallets.Service
	rounds   *rounds.Service
	settings *settings.Service
	notifier *notify.Notifier
	token    infra.InternalToken
}

func NewInternalController(w *wallets.Service, r *rounds.Service, s *settings.Service, n *notify.Notifier, token infra.InternalToken) *internalController {
	return &internalController{wallets: w, rounds: r, settings: s, notifier: n, token: token}
}

func (ctrl *internalController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/internal/v1", httpx.RequireInternalToken(string(ctrl.token)))
	g.GET("/wallets/:uid", httpx.Handle(ctrl.wallet))
	g.POST("/wallets/:uid/adjust", httpx.Handle(ctrl.adjust))
	g.POST("/wallets/:uid/deposit", httpx.Handle(ctrl.deposit))
	g.GET("/ledger", httpx.Handle(ctrl.ledger))
	g.GET("/rounds", httpx.Handle(ctrl.listRounds))
	g.GET("/rounds/:id", httpx.Handle(ctrl.getRound))
	g.GET("/stats/summary", httpx.Handle(ctrl.summary))
	g.GET("/players/online", httpx.Handle(ctrl.online))
	g.POST("/players/:uid/kick", httpx.Handle(ctrl.kick))
	g.GET("/settings", httpx.Handle(ctrl.getSettings))
	g.PUT("/settings", httpx.Handle(ctrl.putSettings))
}

func (ctrl *internalController) wallet(c *gin.Context) error {
	uid, err := pathID(c, "uid")
	if err != nil {
		return err
	}
	w, err := ctrl.wallets.Get(c.Request.Context(), uid)
	if err != nil {
		return err
	}
	httpx.OK(c, w)
	return nil
}

type adjustReq struct {
	Amount         int64  `json:"amount" binding:"required"` // cents, signed
	Reason         string `json:"reason" binding:"required,max=255"`
	IdempotencyKey string `json:"idempotency_key" binding:"required,min=8,max=64"`
	Operator       string `json:"operator" binding:"required,max=64"`
}

func (ctrl *internalController) adjust(c *gin.Context) error {
	uid, err := pathID(c, "uid")
	if err != nil {
		return err
	}
	var req adjustReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	e, err := ctrl.wallets.Adjust(c.Request.Context(), wallets.AdjustInput{
		UserID: uid, Amount: req.Amount, Reason: req.Reason, IdempotencyKey: req.IdempotencyKey, Operator: req.Operator})
	if err != nil {
		return err
	}
	httpx.OK(c, e)
	return nil
}

type depositReq struct {
	OrderID string `json:"order_id" binding:"required,alphanum,max=40"`
	Amount  int64  `json:"amount" binding:"required,gt=0"` // cents
	Remark  string `json:"remark" binding:"max=255"`
}

// deposit credits a paid top-up order; the payment service retries it until it
// gets an answer, and a retry returns the first entry (see wallets.Deposit).
func (ctrl *internalController) deposit(c *gin.Context) error {
	uid, err := pathID(c, "uid")
	if err != nil {
		return err
	}
	var req depositReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	e, err := ctrl.wallets.Deposit(c.Request.Context(), wallets.DepositInput{
		UserID: uid, OrderID: req.OrderID, Amount: req.Amount, Remark: req.Remark})
	if err != nil {
		return err
	}
	httpx.OK(c, e)
	return nil
}

type adminLedgerQuery struct {
	httpx.PageQuery
	rangeQuery
	UserID uint64 `form:"user_id"`
	Type   string `form:"type" binding:"omitempty,oneof=signup_bonus bet payout deposit admin_adjust"`
}

func (ctrl *internalController) ledger(c *gin.Context) error {
	var q adminLedgerQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.wallets.Ledger(c.Request.Context(), walletd.LedgerFilter{
		UserID: q.UserID, Type: q.Type, From: q.From, To: q.To, Offset: q.Offset(), Limit: q.Size})
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

type adminRoundsQuery struct {
	httpx.PageQuery
	rangeQuery
	UserID   uint64 `form:"user_id"`
	GameCode string `form:"game_code" binding:"max=32"`
	MinWin   int64  `form:"min_win"`
}

func (ctrl *internalController) listRounds(c *gin.Context) error {
	var q adminRoundsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.rounds.List(c.Request.Context(), roundd.RoundFilter{
		UserID: q.UserID, GameCode: q.GameCode, From: q.From, To: q.To, MinWin: q.MinWin, Offset: q.Offset(), Limit: q.Size})
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

func (ctrl *internalController) getRound(c *gin.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	r, err := ctrl.rounds.Get(c.Request.Context(), id, 0)
	if err != nil {
		return err
	}
	httpx.OK(c, r)
	return nil
}

// summary defaults to the last 24 hours.
func (ctrl *internalController) summary(c *gin.Context) error {
	var q rangeQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	to := time.Now().UTC()
	if q.To != nil {
		to = *q.To
	}
	from := to.Add(-24 * time.Hour)
	if q.From != nil {
		from = *q.From
	}
	if !from.Before(to) {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "from must be before to")
	}
	s, err := ctrl.rounds.Summary(c.Request.Context(), from, to)
	if err != nil {
		return err
	}
	httpx.OK(c, s)
	return nil
}

func (ctrl *internalController) online(c *gin.Context) error {
	ids, err := ctrl.notifier.Online(c.Request.Context())
	if err != nil {
		return err
	}
	if ids == nil {
		ids = []string{}
	}
	httpx.OK(c, gin.H{"count": len(ids), "user_ids": ids})
	return nil
}

type kickReq struct {
	Reason string `json:"reason" binding:"omitempty,oneof=banned maintenance admin"`
}

func (ctrl *internalController) kick(c *gin.Context) error {
	uid, err := pathID(c, "uid")
	if err != nil {
		return err
	}
	var req kickReq
	if c.Request.ContentLength != 0 { // the body is optional
		if err := httpx.Bind(c, &req); err != nil {
			return err
		}
	}
	if req.Reason == "" {
		req.Reason = protocol.KickAdmin
	}
	n, err := ctrl.notifier.Kick(c.Request.Context(), uid, req.Reason)
	if err != nil {
		return err
	}
	httpx.OK(c, gin.H{"sessions": n})
	return nil
}

func (ctrl *internalController) getSettings(c *gin.Context) error {
	s, err := ctrl.settings.Get(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, s)
	return nil
}

type settingsReq struct {
	Bets        []int64 `json:"bets" binding:"required"`
	Maintenance *bool   `json:"maintenance" binding:"required"`
}

func (ctrl *internalController) putSettings(c *gin.Context) error {
	var req settingsReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	s, err := ctrl.settings.Update(c.Request.Context(), settings.Settings{Bets: req.Bets, Maintenance: *req.Maintenance})
	if err != nil {
		return err
	}
	httpx.OK(c, s)
	return nil
}
