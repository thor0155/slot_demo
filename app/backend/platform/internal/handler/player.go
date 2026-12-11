package handler

import (
	"slotdemo/platform/internal/dao/roundd"
	"slotdemo/platform/internal/dao/walletd"
	"slotdemo/platform/internal/service/catalog"
	"slotdemo/platform/internal/service/rounds"
	"slotdemo/platform/internal/service/wallets"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/httpx"
)

// playerController serves /api/platform/v1 to players (auth's access token).
type playerController struct {
	verifier *authx.Verifier
	wallets  *wallets.Service
	catalog  *catalog.Service
	rounds   *rounds.Service
}

func NewPlayerController(v *authx.Verifier, w *wallets.Service, cat *catalog.Service, r *rounds.Service) *playerController {
	return &playerController{verifier: v, wallets: w, catalog: cat, rounds: r}
}

func (ctrl *playerController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/api/platform/v1", httpx.RequireAuth(ctrl.verifier))
	g.GET("/lobby", httpx.Handle(ctrl.lobby))
	g.GET("/wallet", httpx.Handle(ctrl.wallet))
	g.GET("/wallet/ledger", httpx.Handle(ctrl.ledger))
	g.GET("/rounds", httpx.Handle(ctrl.roundList))
}

func (ctrl *playerController) lobby(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	l, err := ctrl.catalog.Lobby(c.Request.Context(), uid)
	if err != nil {
		return err
	}
	httpx.OK(c, l)
	return nil
}

func (ctrl *playerController) wallet(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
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

func (ctrl *playerController) ledger(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var q ledgerQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.wallets.Ledger(c.Request.Context(), walletd.LedgerFilter{
		UserID: uid, Type: q.Type, From: q.From, To: q.To, Offset: q.Offset(), Limit: q.Size})
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

type roundsQuery struct {
	httpx.PageQuery
	rangeQuery
}

func (ctrl *playerController) roundList(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var q roundsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.rounds.List(c.Request.Context(), roundd.RoundFilter{
		UserID: uid, From: q.From, To: q.To, Offset: q.Offset(), Limit: q.Size})
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}
