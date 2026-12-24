package handler

import (
	"strconv"
	"strings"

	"slotdemo/game/internal/dao/roundd"
	"slotdemo/game/internal/service/demo"
	"slotdemo/game/internal/service/infra"
	"slotdemo/game/internal/service/rounds"
	"slotdemo/game/internal/service/settings"
	"slotdemo/game/internal/service/spins"
	"slotdemo/game/internal/slot"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// playerController serves /api/game/v1 for players with a game session token.
// A session plays the game it was launched for, and sees that game's rounds
// only. A demo session reads the game too, and has no rounds.
type playerController struct {
	verifier *authx.Verifier
	demo     *demo.Verifier
	games    *infra.SessionGames
	rounds   *rounds.Service
	spins    *spins.Service
	settings *settings.Service
	limiter  *httpx.RateLimiter
}

func NewPlayerController(v *authx.Verifier, dv *demo.Verifier, sg *infra.SessionGames, r *rounds.Service, sp *spins.Service,
	st *settings.Service, l *httpx.RateLimiter) *playerController {
	return &playerController{verifier: v, demo: dv, games: sg, rounds: r, spins: sp, settings: st, limiter: l}
}

// anySession lets through a player's session token or a demo session's.
func (ctrl *playerController) anySession(c *gin.Context) {
	raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || raw == "" {
		httpx.Error(c, errorx.UnauthorizedError)
		return
	}
	ctx := c.Request.Context()
	if _, err := ctrl.verifier.Verify(ctx, raw); err != nil {
		if _, derr := ctrl.demo.Verify(ctx, raw); derr != nil {
			httpx.Error(c, err)
			return
		}
	}
	c.Next()
}

const keySessionGame = "session_game"

// sessionGame finds the game the session was launched for; RequireAuth has
// checked the token already.
func (ctrl *playerController) sessionGame(c *gin.Context) {
	token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	g, err := ctrl.games.Game(c.Request.Context(), token)
	if err != nil {
		httpx.Error(c, err)
		return
	}
	c.Set(keySessionGame, g)
	c.Next()
}

func (ctrl *playerController) Register(rg *gin.RouterGroup) {
	rg.GET("/api/game/v1/games/:code", ctrl.anySession, ctrl.sessionGame, httpx.Handle(ctrl.game))
	// a player's rounds: a demo session has none
	g := rg.Group("/api/game/v1", httpx.RequireAuth(ctrl.verifier), ctrl.sessionGame)
	g.GET("/rounds", httpx.Handle(ctrl.listRounds))
	g.GET("/rounds/:id", httpx.Handle(ctrl.getRound))
}

type symbolView struct {
	ID   int     `json:"id"`
	Name string  `json:"name"`
	Pays []int64 `json:"pays,omitempty"` // hundredths of the total bet for 8-9, 10-11, 12+
}

type gameView struct {
	Code              string           `json:"code"`
	Name              string           `json:"name"`
	Version           string           `json:"version"` // the math model's
	Reels             int              `json:"reels"`
	Rows              int              `json:"rows"`
	MinCount          int              `json:"min_count"`
	Bets              []int64          `json:"bets"`
	Symbols           []symbolView     `json:"symbols"`
	OrbValues         []int            `json:"orb_values"`
	ScatterPays       map[string]int64 `json:"scatter_pays"`     // scatters → total bets
	TriggerScatters   int              `json:"trigger_scatters"` // base game: scatters that award the free spins
	FreeSpins         int              `json:"free_spins"`
	RetriggerScatters int              `json:"retrigger_scatters"` // free spins: scatters that add more
	RetriggerSpins    int              `json:"retrigger_spins"`
	MaxWinX           int64            `json:"max_win_x"`
	RTP               float64          `json:"rtp"`
	CellEncoding      string           `json:"cell_encoding"`
}

func (ctrl *playerController) game(c *gin.Context) error {
	m, ok := spins.Games[c.Param("code")]
	if !ok || m.Code != c.GetString(keySessionGame) {
		return errorx.NotFoundError
	}
	set, err := ctrl.settings.Get(c.Request.Context())
	if err != nil {
		return err
	}
	v := gameView{Code: m.Code, Name: "Cosmic Cascade", Version: m.Version, Reels: slot.Reels, Rows: slot.Rows, MinCount: m.MinCount,
		Bets: set.Bets, ScatterPays: map[string]int64{}, TriggerScatters: m.TriggerScatters, FreeSpins: m.FreeSpins,
		RetriggerScatters: m.RetriggerScatter, RetriggerSpins: m.RetriggerSpins,
		MaxWinX: m.MaxWinX, RTP: m.RTP,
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
		UserID: uid, GameCode: c.GetString(keySessionGame), From: q.From, To: q.To, Offset: q.Offset(), Limit: q.Size})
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
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	r, err := ctrl.rounds.Get(c.Request.Context(), id, uid)
	if err != nil {
		return err
	}
	if r.GameCode != c.GetString(keySessionGame) {
		return errorx.NotFoundError
	}
	httpx.OK(c, r)
	return nil
}
