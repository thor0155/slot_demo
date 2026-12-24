package handler

import (
	"bytes"
	"io"
	"time"

	"slotdemo/pkg/providerapi"
	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/model/entity"
	"slotdemo/platform/internal/service/catalog"
	"slotdemo/platform/internal/service/launch"
	"slotdemo/platform/internal/service/providers"
	"slotdemo/platform/internal/service/rounds"
	"slotdemo/platform/internal/service/wallets"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// providerController serves the provider API (providerapi.PathPrefix) to
// game providers, ours included (docs/13-provider-integration.md). Every
// request is signed with the provider's own secret, and every call is limited
// to the provider's games and to the players who opened them.
type providerController struct {
	providers *providers.Service
	launch    *launch.Service
	wallets   *wallets.Service
	rounds    *rounds.Service
	catalog   *catalog.Service
	now       func() time.Time
}

func NewProviderController(pv *providers.Service, l *launch.Service, w *wallets.Service, r *rounds.Service,
	cat *catalog.Service) *providerController {
	return &providerController{providers: pv, launch: l, wallets: w, rounds: r, catalog: cat, now: time.Now}
}

func (ctrl *providerController) Register(rg *gin.RouterGroup) {
	g := rg.Group(providerapi.PathPrefix, ctrl.authenticate)
	g.POST("/launch/redeem", httpx.Handle(ctrl.redeem))
	g.GET("/wallets/:uid", httpx.Handle(ctrl.wallet))
	g.POST("/rounds/settle", httpx.Handle(ctrl.settle))
	g.POST("/rounds/debit", httpx.Handle(ctrl.debit))
	g.POST("/rounds/credit", httpx.Handle(ctrl.credit))
	g.POST("/rounds/rollback", httpx.Handle(ctrl.rollback))
	g.GET("/games", httpx.Handle(ctrl.games))
	g.PUT("/games/:code", httpx.Handle(ctrl.putGame))
	g.PUT("/games/:code/icon", httpx.Handle(ctrl.putIcon))
	g.PUT("/games/:code/info", httpx.Handle(ctrl.putInfo))
}

const keyProvider = "provider"

// authenticate checks the request's signature (pkg/providerapi). An unknown,
// suspended or secretless provider, a bad signature and a stale timestamp
// all get the same 401, so a caller learns nothing about which it was.
func (ctrl *providerController) authenticate(c *gin.Context) {
	code := c.GetHeader(providerapi.HeaderProvider)
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, providerapi.MaxBody+1))
	if err != nil || len(body) > providerapi.MaxBody {
		httpx.Error(c, errorx.InvalidRequestError)
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	secret, ok, err := ctrl.providers.Credential(c.Request.Context(), code)
	if err != nil {
		httpx.Error(c, err)
		return
	}
	if !ok || !providerapi.Verify(secret, code, c.GetHeader(providerapi.HeaderTimestamp), c.Request.Method,
		c.Request.URL.RequestURI(), body, c.GetHeader(providerapi.HeaderSignature), ctrl.now()) {
		httpx.Error(c, errorx.UnauthorizedError)
		return
	}
	c.Set(keyProvider, code)
	c.Next()
}

func provider(c *gin.Context) string { return c.GetString(keyProvider) }

type redeemReq struct {
	Token string `json:"token" binding:"required,max=128"`
}

// redeem uses up a launch token: who is playing, at which token version,
// which game and in which language. A token for another provider's game is
// refused like an unknown one (it is used up all the same: it was only ever
// in that game's launch URL). The player is then linked to the provider; a
// demo ticket has none (demo: true, no user_id).
func (ctrl *providerController) redeem(c *gin.Context) error {
	var req redeemReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	ctx := c.Request.Context()
	t, err := ctrl.launch.Redeem(ctx, req.Token)
	if err != nil {
		return err
	}
	if err := ctrl.providers.CheckGame(ctx, provider(c), t.GameCode); err != nil {
		if errorx.GetCode(err) == errorx.ErrorCodeNotFound {
			return errorx.InvalidTokenError
		}
		return err
	}
	if !t.Demo {
		uid, err := parseUserID(t.UserID)
		if err != nil {
			return err
		}
		if err := ctrl.providers.Link(ctx, provider(c), uid); err != nil {
			return err
		}
	}
	httpx.OK(c, t)
	return nil
}

func (ctrl *providerController) wallet(c *gin.Context) error {
	uid, err := pathID(c, "uid")
	if err != nil {
		return err
	}
	if err := ctrl.providers.CheckPlayer(c.Request.Context(), provider(c), uid); err != nil {
		return err
	}
	w, err := ctrl.wallets.Get(c.Request.Context(), uid)
	if err != nil {
		return err
	}
	httpx.OK(c, w)
	return nil
}

// allowed refuses a round call on another provider's game, or for a player
// the provider was never sent.
func (ctrl *providerController) allowed(c *gin.Context, userID uint64, gameCode string) error {
	if !entity.ValidGameCode(gameCode) {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "game_code: "+entity.GameCodeRule)
	}
	if err := ctrl.providers.CheckGame(c.Request.Context(), provider(c), gameCode); err != nil {
		return err
	}
	return ctrl.providers.CheckPlayer(c.Request.Context(), provider(c), userID)
}

type settleReq struct {
	UserID   uint64 `json:"user_id,string" binding:"required"`
	GameCode string `json:"game_code" binding:"required,max=32"`
	RoundID  string `json:"round_id" binding:"required,max=64"`
	Bet      int64  `json:"bet" binding:"min=0"` // cents; 0 for a free spin
	Win      int64  `json:"win" binding:"min=0"` // cents
}

// settle debits a round's bet and credits its win in one transaction (see
// rounds.Settle). The provider retries with the same round_id until it gets
// an answer.
func (ctrl *providerController) settle(c *gin.Context) error {
	var req settleReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.allowed(c, req.UserID, req.GameCode); err != nil {
		return err
	}
	out, err := ctrl.rounds.Settle(c.Request.Context(), rounds.SettleInput{
		UserID: req.UserID, GameCode: req.GameCode, RoundID: req.RoundID, Bet: req.Bet, Win: req.Win, Provider: provider(c)})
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

// input is the call; the provider's link to the player is checked again
// inside its transaction (rounds.TxInput.Provider).
func (r roundTxReq) input(c *gin.Context) rounds.TxInput {
	return rounds.TxInput{UserID: r.UserID, GameCode: r.GameCode, RoundID: r.RoundID, TxID: r.TxID, Provider: provider(c)}
}

type debitReq struct {
	roundTxReq
	Amount int64 `json:"amount" binding:"required,gt=0"` // cents
}

// debit takes a bet (see rounds.Debit). The provider retries with the same
// tx_id until it gets an answer, or rolls the debit back.
func (ctrl *providerController) debit(c *gin.Context) error {
	var req debitReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.allowed(c, req.UserID, req.GameCode); err != nil {
		return err
	}
	in := req.input(c)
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
func (ctrl *providerController) credit(c *gin.Context) error {
	var req creditReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.allowed(c, req.UserID, req.GameCode); err != nil {
		return err
	}
	in := req.input(c)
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
func (ctrl *providerController) rollback(c *gin.Context) error {
	var req rollbackReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.allowed(c, req.UserID, req.GameCode); err != nil {
		return err
	}
	in := req.input(c)
	in.RefTxID = req.RefTxID
	out, err := ctrl.rounds.Rollback(c.Request.Context(), in)
	if err != nil {
		return err
	}
	httpx.OK(c, out)
	return nil
}

// games lists the provider's own games, hidden ones included.
func (ctrl *providerController) games(c *gin.Context) error {
	list, err := ctrl.catalog.ProviderGames(c.Request.Context(), provider(c))
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

type providerGameReq struct {
	Name      string `json:"name" binding:"required,max=64"`
	LaunchURL string `json:"launch_url" binding:"required,http_url,max=255"`
}

// putGame adds or updates one of the provider's games. A new game is hidden
// until the platform lists it.
func (ctrl *providerController) putGame(c *gin.Context) error {
	var req providerGameReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	g, err := ctrl.catalog.RegisterGame(c.Request.Context(), provider(c), c.Param("code"), req.Name, req.LaunchURL)
	if err != nil {
		return err
	}
	httpx.OK(c, g)
	return nil
}

type providerInfoReq struct {
	RTPBP       int               `json:"rtp_bp"`
	Volatility  string            `json:"volatility"`
	MaxWinX     int               `json:"max_win_x"`
	Description map[string]string `json:"description"`
}

// putInfo replaces the info of one of the provider's games, which the
// lobby's info dialog shows (docs/13-provider-integration.md#game-info);
// catalog checks it.
func (ctrl *providerController) putInfo(c *gin.Context) error {
	var req providerInfoReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	g, err := ctrl.catalog.SetInfo(c.Request.Context(), provider(c), c.Param("code"), catalog.GameInfo{RTPBP: req.RTPBP,
		Volatility: req.Volatility, MaxWinX: req.MaxWinX, Description: req.Description})
	if err != nil {
		return err
	}
	httpx.OK(c, model.NewProviderGameView(g))
	return nil
}

// putIcon replaces the icon of one of the provider's games. The body is the
// image itself (docs/13-provider-integration.md#game-icons); authenticate
// has read it already, so it is at most providerapi.MaxBody here.
func (ctrl *providerController) putIcon(c *gin.Context) error {
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return errorx.InvalidRequestError
	}
	g, err := ctrl.catalog.PutIcon(c.Request.Context(), provider(c), c.Param("code"), data)
	if err != nil {
		return err
	}
	httpx.OK(c, model.NewProviderGameView(g))
	return nil
}
