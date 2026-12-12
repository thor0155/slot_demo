package handler

import (
	"slotdemo/platform/internal/dao/walletd"
	"slotdemo/platform/internal/service/catalog"
	"slotdemo/platform/internal/service/infra"
	"slotdemo/platform/internal/service/launch"
	"slotdemo/platform/internal/service/rounds"
	"slotdemo/platform/internal/service/wallets"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

// internalController serves /internal/v1 for game, payment and admin. The
// gateway never routes /internal; the shared token is a second line of defence.
type internalController struct {
	wallets *wallets.Service
	rounds  *rounds.Service
	catalog *catalog.Service
	launch  *launch.Service
	token   infra.InternalToken
}

func NewInternalController(w *wallets.Service, r *rounds.Service, cat *catalog.Service, l *launch.Service,
	token infra.InternalToken) *internalController {
	return &internalController{wallets: w, rounds: r, catalog: cat, launch: l, token: token}
}

func (ctrl *internalController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/internal/v1", httpx.RequireInternalToken(string(ctrl.token)))
	g.GET("/wallets/:uid", httpx.Handle(ctrl.wallet))
	g.POST("/wallets/:uid/adjust", httpx.Handle(ctrl.adjust))
	g.POST("/wallets/:uid/deposit", httpx.Handle(ctrl.deposit))
	g.GET("/ledger", httpx.Handle(ctrl.ledger))
	g.POST("/rounds/settle", httpx.Handle(ctrl.settle))
	g.POST("/rounds/debit", httpx.Handle(ctrl.debit))
	g.POST("/rounds/credit", httpx.Handle(ctrl.credit))
	g.POST("/rounds/rollback", httpx.Handle(ctrl.rollback))
	g.GET("/games", httpx.Handle(ctrl.games))
	g.PUT("/games/:code", httpx.Handle(ctrl.putGame))
	g.DELETE("/games/:code", httpx.Handle(ctrl.deleteGame))
	g.GET("/announcements", httpx.Handle(ctrl.announcements))
	g.POST("/announcements", httpx.Handle(ctrl.createAnnouncement))
	g.PUT("/announcements/:id", httpx.Handle(ctrl.updateAnnouncement))
	g.DELETE("/announcements/:id", httpx.Handle(ctrl.deleteAnnouncement))
	g.POST("/launch/redeem", httpx.Handle(ctrl.redeemLaunch))
}

func (ctrl *internalController) wallet(c *gin.Context) error {
	uid, err := httpx.PathUint64(c, "uid")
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
	uid, err := httpx.PathUint64(c, "uid")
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
	OrderID string `json:"order_id" binding:"required,max=64"`
	Amount  int64  `json:"amount" binding:"required,gt=0"` // cents
	Remark  string `json:"remark" binding:"max=255"`
}

// deposit credits a paid top-up order; the payment service retries it until it
// gets an answer, and a retry returns the first entry (see wallets.Deposit).
func (ctrl *internalController) deposit(c *gin.Context) error {
	uid, err := httpx.PathUint64(c, "uid")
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

type settleReq struct {
	UserID   uint64 `json:"user_id,string" binding:"required"`
	GameCode string `json:"game_code" binding:"required,max=32"`
	RoundID  string `json:"round_id" binding:"required,max=64"`
	Bet      int64  `json:"bet" binding:"min=0"` // cents; 0 for a free spin
	Win      int64  `json:"win" binding:"min=0"` // cents
}

// settle debits a round's bet and credits its win in one transaction (see
// rounds.Settle). Game retries with the same round_id until it gets an answer.
func (ctrl *internalController) settle(c *gin.Context) error {
	var req settleReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	out, err := ctrl.rounds.Settle(c.Request.Context(), rounds.SettleInput{
		UserID: req.UserID, GameCode: req.GameCode, RoundID: req.RoundID, Bet: req.Bet, Win: req.Win})
	if err != nil {
		return err
	}
	httpx.OK(c, out)
	return nil
}

type roundTxReq struct {
	UserID   uint64 `json:"user_id,string" binding:"required"`
	GameCode string `json:"game_code" binding:"required,max=32"`
	RoundID  string `json:"round_id" binding:"required,max=64"`
	TxID     string `json:"tx_id" binding:"required,max=64"`
}

func (r roundTxReq) input() rounds.TxInput {
	return rounds.TxInput{UserID: r.UserID, GameCode: r.GameCode, RoundID: r.RoundID, TxID: r.TxID}
}

type debitReq struct {
	roundTxReq
	Amount int64 `json:"amount" binding:"required,gt=0"` // cents
}

// debit takes a bet (see rounds.Debit). Game retries with the same tx_id
// until it gets an answer, or rolls the debit back.
func (ctrl *internalController) debit(c *gin.Context) error {
	var req debitReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	in := req.input()
	in.Amount = req.Amount
	out, err := ctrl.rounds.Debit(c.Request.Context(), in)
	if err != nil {
		return err
	}
	httpx.OK(c, out)
	return nil
}

type creditReq struct {
	roundTxReq
	Amount int64 `json:"amount" binding:"min=0"` // cents; 0 for a losing round
	Final  bool  `json:"final"`
}

// credit pays a win and, when final, closes the round (see rounds.Credit).
func (ctrl *internalController) credit(c *gin.Context) error {
	var req creditReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	in := req.input()
	in.Amount, in.Final = req.Amount, req.Final
	out, err := ctrl.rounds.Credit(c.Request.Context(), in)
	if err != nil {
		return err
	}
	httpx.OK(c, out)
	return nil
}

type rollbackReq struct {
	roundTxReq
	RefTxID string `json:"ref_tx_id" binding:"required,max=64"`
}

// rollback reverses a debit (see rounds.Rollback).
func (ctrl *internalController) rollback(c *gin.Context) error {
	var req rollbackReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	in := req.input()
	in.RefTxID = req.RefTxID
	out, err := ctrl.rounds.Rollback(c.Request.Context(), in)
	if err != nil {
		return err
	}
	httpx.OK(c, out)
	return nil
}
