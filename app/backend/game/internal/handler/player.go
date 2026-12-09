package handler

import (
	"strconv"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/dao/walletd"
	"slotdemo/game/internal/service/payments"
	"slotdemo/game/internal/service/rounds"
	"slotdemo/game/internal/service/settings"
	"slotdemo/game/internal/service/spins"
	"slotdemo/game/internal/service/wallets"
	"slotdemo/game/internal/slot"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/frameworks/authx"
	"github.com/thor0155/frameworks/errorx"
	"github.com/thor0155/frameworks/httpx"
)

var limitCreateOrder = httpx.Limit{Max: 10, Window: time.Minute}

// playerController serves /api/game/v1 for signed-in players.
type playerController struct {
	verifier *authx.Verifier
	wallets  *wallets.Service
	rounds   *rounds.Service
	spins    *spins.Service
	settings *settings.Service
	payments *payments.Service
	limits   limits
}

func NewPlayerController(cfg *config.Config, v *authx.Verifier, w *wallets.Service, r *rounds.Service, sp *spins.Service,
	st *settings.Service, p *payments.Service, l *httpx.RateLimiter) *playerController {
	return &playerController{verifier: v, wallets: w, rounds: r, spins: sp, settings: st, payments: p, limits: newLimits(cfg, l)}
}

func (ctrl *playerController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/api/game/v1", httpx.RequireAuth(ctrl.verifier))
	g.GET("/lobby", httpx.Handle(ctrl.lobby))
	g.GET("/games/:code", httpx.Handle(ctrl.game))
	g.GET("/wallet", httpx.Handle(ctrl.wallet))
	g.GET("/wallet/ledger", httpx.Handle(ctrl.ledger))
	g.GET("/rounds", httpx.Handle(ctrl.listRounds))
	g.GET("/rounds/:id", httpx.Handle(ctrl.getRound))
	g.GET("/payments/packs", httpx.Handle(ctrl.packs))
	g.POST("/payments", ctrl.limits.bySubject("order", limitCreateOrder), httpx.Handle(ctrl.createOrder))
	g.GET("/payments", httpx.Handle(ctrl.listOrders))
	g.GET("/payments/:id", httpx.Handle(ctrl.getOrder))
}

type gameSummary struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type lobbyView struct {
	Games         []gameSummary `json:"games"`
	Announcements []string      `json:"announcements"`
	Balance       int64         `json:"balance"`
	Maintenance   bool          `json:"maintenance"`
	States        any           `json:"games_state"`
}

func (ctrl *playerController) lobby(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	ctx := c.Request.Context()
	w, err := ctrl.wallets.Get(ctx, uid)
	if err != nil {
		return err
	}
	set, err := ctrl.settings.Get(ctx)
	if err != nil {
		return err
	}
	states, err := ctrl.spins.State(ctx, uid)
	if err != nil {
		return err
	}
	httpx.OK(c, lobbyView{
		Games:         []gameSummary{{Code: slot.CosmicCascade.Code, Name: "Cosmic Cascade"}},
		Announcements: []string{"Welcome to Slot Demo! All credits are virtual."},
		Balance:       w.Balance, Maintenance: set.Maintenance, States: states,
	})
	return nil
}

type symbolView struct {
	ID   int     `json:"id"`
	Name string  `json:"name"`
	Pays []int64 `json:"pays,omitempty"` // hundredths of the total bet for 8-9, 10-11, 12+
}

type gameView struct {
	Code         string           `json:"code"`
	Name         string           `json:"name"`
	Reels        int              `json:"reels"`
	Rows         int              `json:"rows"`
	MinCount     int              `json:"min_count"`
	Bets         []int64          `json:"bets"`
	Symbols      []symbolView     `json:"symbols"`
	OrbValues    []int            `json:"orb_values"`
	ScatterPays  map[string]int64 `json:"scatter_pays"` // scatters → total bets
	FreeSpins    int              `json:"free_spins"`
	Retrigger    int              `json:"retrigger_spins"`
	MaxWinX      int64            `json:"max_win_x"`
	RTP          float64          `json:"rtp"`
	CellEncoding string           `json:"cell_encoding"`
}

func (ctrl *playerController) game(c *gin.Context) error {
	m, ok := spins.Games[c.Param("code")]
	if !ok {
		return errorx.NotFoundError
	}
	set, err := ctrl.settings.Get(c.Request.Context())
	if err != nil {
		return err
	}
	v := gameView{Code: m.Code, Name: "Cosmic Cascade", Reels: slot.Reels, Rows: slot.Rows, MinCount: m.MinCount,
		Bets: set.Bets, ScatterPays: map[string]int64{}, FreeSpins: m.FreeSpins, Retrigger: m.RetriggerSpins,
		MaxWinX: m.MaxWinX, RTP: 0.96,
		CellEncoding: "cells are reel-major (pos = reel*rows + row, row 0 on top); 1-10 = symbol id, 1000+v = multiplier orb worth xv"}
	for s := slot.CrystalBlue; s <= slot.Scatter; s++ {
		sv := symbolView{ID: int(s), Name: s.String()}
		if p, ok := m.Pays[s]; ok {
			sv.Pays = p[:]
		}
		v.Symbols = append(v.Symbols, sv)
	}
	for _, o := range m.OrbValues {
		v.OrbValues = append(v.OrbValues, o.Value)
	}
	for k, p := range m.ScatterPays {
		v.ScatterPays[strconv.Itoa(k)] = p
	}
	httpx.OK(c, v)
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

type ledgerQuery struct {
	httpx.PageQuery
	rangeQuery
	Type string `form:"type" binding:"omitempty,oneof=signup_bonus bet payout deposit admin_adjust"`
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

func (ctrl *playerController) listRounds(c *gin.Context) error {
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

func (ctrl *playerController) getRound(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	r, err := ctrl.rounds.Get(c.Request.Context(), id, uid)
	if err != nil {
		return err
	}
	httpx.OK(c, r)
	return nil
}

func (ctrl *playerController) packs(c *gin.Context) error {
	httpx.OK(c, ctrl.payments.Packs())
	return nil
}

type createOrderReq struct {
	Pack string `json:"pack" binding:"required,max=32"`
}

func (ctrl *playerController) createOrder(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var req createOrderReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	o, err := ctrl.payments.Create(c.Request.Context(), uid, req.Pack)
	if err != nil {
		return err
	}
	httpx.Status(c, 201, o)
	return nil
}

func (ctrl *playerController) listOrders(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var q httpx.PageQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.payments.List(c.Request.Context(), uid, q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

func (ctrl *playerController) getOrder(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	o, err := ctrl.payments.Get(c.Request.Context(), id, uid)
	if err != nil {
		return err
	}
	httpx.OK(c, o)
	return nil
}
