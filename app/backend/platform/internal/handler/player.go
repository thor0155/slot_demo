package handler

import (
	"net/http"

	"slotdemo/platform/internal/dao/roundd"
	"slotdemo/platform/internal/dao/walletd"
	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/service/catalog"
	"slotdemo/platform/internal/service/launch"
	"slotdemo/platform/internal/service/rounds"
	"slotdemo/platform/internal/service/wallets"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// playerController serves /api/platform/v1 to players (auth's access token).
type playerController struct {
	verifier *authx.Verifier
	wallets  *wallets.Service
	catalog  *catalog.Service
	rounds   *rounds.Service
	launch   *launch.Service
}

func NewPlayerController(v *authx.Verifier, w *wallets.Service, cat *catalog.Service, r *rounds.Service,
	l *launch.Service) *playerController {
	return &playerController{verifier: v, wallets: w, catalog: cat, rounds: r, launch: l}
}

func (ctrl *playerController) Register(rg *gin.RouterGroup) {
	// public: an <img> sends no access token
	rg.GET("/api/platform/v1/games/:code/icon", httpx.Handle(ctrl.icon))
	g := rg.Group("/api/platform/v1", httpx.RequireAuth(ctrl.verifier))
	g.GET("/lobby", httpx.Handle(ctrl.lobby))
	g.GET("/wallet", httpx.Handle(ctrl.wallet))
	g.GET("/wallet/ledger", httpx.Handle(ctrl.ledger))
	g.GET("/rounds", httpx.Handle(ctrl.roundList))
	g.POST("/games/:code/launch", httpx.Handle(ctrl.launchGame))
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

type launchReq struct {
	Lang string `json:"lang" binding:"omitempty,oneof=en zh-TW"`
}

// launchGame returns the game's launch URL with a one-time token that keeps
// the token version of the caller's access token.
func (ctrl *playerController) launchGame(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var req launchReq
	if c.Request.ContentLength != 0 {
		if err := httpx.Bind(c, &req); err != nil {
			return err
		}
	}
	if req.Lang == "" {
		req.Lang = launch.Langs[0]
	}
	v, err := ctrl.launch.Launch(c.Request.Context(), uid, httpx.Claims(c).TokenVersion, c.Param("code"), req.Lang)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

// icon serves a listed game's icon. Fetched at the version the lobby gave
// (?v=, the icon's hash), it never changes and may be cached for good;
// otherwise the browser checks back. nosniff and the CSP keep a browser from
// treating the bytes as anything but the image they were checked to be.
func (ctrl *playerController) icon(c *gin.Context) error {
	icon, err := ctrl.catalog.Icon(c.Request.Context(), c.Param("code"))
	if err != nil {
		return err
	}
	if icon == nil {
		return errorx.Errorf(errorx.ErrorCodeNotFound, "icon not found")
	}
	etag := `"` + icon.Hash + `"`
	h := c.Writer.Header()
	h.Set("ETag", etag)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("Cross-Origin-Resource-Policy", "cross-origin") // the lobby is on another origin
	if c.Query("v") == model.IconVersion(icon.Hash) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if c.GetHeader("If-None-Match") == etag {
		c.Status(http.StatusNotModified)
		return nil
	}
	c.Data(http.StatusOK, icon.ContentType, icon.Data)
	return nil
}
