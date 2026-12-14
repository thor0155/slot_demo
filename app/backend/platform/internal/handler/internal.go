package handler

import (
	"slotdemo/platform/internal/dao/walletd"
	"slotdemo/platform/internal/service/callbacks"
	"slotdemo/platform/internal/service/catalog"
	"slotdemo/platform/internal/service/infra"
	"slotdemo/platform/internal/service/launch"
	"slotdemo/platform/internal/service/providers"
	"slotdemo/platform/internal/service/wallets"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

// internalController serves /internal/v1 for payment and admin. The gateway
// never routes /internal; the shared token is a second line of defence. Game
// providers, ours included, use the provider API instead (provider.go).
type internalController struct {
	wallets   *wallets.Service
	catalog   *catalog.Service
	providers *providers.Service
	callbacks *callbacks.Service
	launch    *launch.Service
	token     infra.InternalToken
}

func NewInternalController(w *wallets.Service, cat *catalog.Service, pv *providers.Service, cb *callbacks.Service,
	l *launch.Service, token infra.InternalToken) *internalController {
	return &internalController{wallets: w, catalog: cat, providers: pv, callbacks: cb, launch: l, token: token}
}

func (ctrl *internalController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/internal/v1", httpx.RequireInternalToken(string(ctrl.token)))
	g.GET("/wallets/:uid", httpx.Handle(ctrl.wallet))
	g.POST("/wallets/:uid/adjust", httpx.Handle(ctrl.adjust))
	g.POST("/wallets/:uid/deposit", httpx.Handle(ctrl.deposit))
	g.GET("/ledger", httpx.Handle(ctrl.ledger))
	g.GET("/games", httpx.Handle(ctrl.games))
	g.PUT("/games/:code", httpx.Handle(ctrl.putGame))
	g.PUT("/games/:code/icon", httpx.Handle(ctrl.putIcon))
	g.DELETE("/games/:code", httpx.Handle(ctrl.deleteGame))
	g.POST("/games/:code/test-launch", httpx.Handle(ctrl.testLaunch))
	g.GET("/test-players", httpx.Handle(ctrl.testPlayers))
	g.PUT("/test-players/:uid", httpx.Handle(ctrl.putTestPlayer))
	g.DELETE("/test-players/:uid", httpx.Handle(ctrl.deleteTestPlayer))
	g.GET("/announcements", httpx.Handle(ctrl.announcements))
	g.POST("/announcements", httpx.Handle(ctrl.createAnnouncement))
	g.PUT("/announcements/:id", httpx.Handle(ctrl.updateAnnouncement))
	g.DELETE("/announcements/:id", httpx.Handle(ctrl.deleteAnnouncement))
	g.GET("/providers", httpx.Handle(ctrl.listProviders))
	g.PUT("/providers/:code", httpx.Handle(ctrl.putProvider))
	g.POST("/providers/:code/secret", httpx.Handle(ctrl.setProviderSecret))
	g.DELETE("/providers/:code", httpx.Handle(ctrl.deleteProvider))
	g.DELETE("/providers/:code/players/:uid", httpx.Handle(ctrl.unlinkPlayer))
	g.GET("/providers/:code/callbacks", httpx.Handle(ctrl.providerCallbacks))
	g.POST("/providers/:code/callbacks/:id/resend", httpx.Handle(ctrl.resendCallback))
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
	Kind           string `json:"kind" binding:"required,oneof=bonus correction"`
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
		UserID: uid, Kind: req.Kind, Amount: req.Amount, Reason: req.Reason, IdempotencyKey: req.IdempotencyKey, Operator: req.Operator})
	if err != nil {
		return err
	}
	httpx.OK(c, e)
	return nil
}

type depositReq struct {
	OrderID string `json:"order_id" binding:"required,max=64"`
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
	ledgerQuery
	UserID uint64 `form:"user_id"`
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
