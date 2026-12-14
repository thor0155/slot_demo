package handler

import (
	"io"
	"strconv"
	"time"

	"slotdemo/platform/internal/model"
	"slotdemo/platform/internal/service/catalog"
	"slotdemo/platform/internal/service/launch"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// The catalog part of the internal API, for admin.

func (ctrl *internalController) games(c *gin.Context) error {
	list, err := ctrl.catalog.Games(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

type gameReq struct {
	Provider string `json:"provider" binding:"required,max=32"`
	Name     string `json:"name" binding:"required,max=64"`
	Status   string `json:"status" binding:"required,oneof=active maintenance hidden"`
	Sort     int    `json:"sort"`
	// LaunchURL is where a launch sends the player; empty: the game cannot be launched.
	LaunchURL string `json:"launch_url" binding:"omitempty,http_url,max=255"`
}

func (ctrl *internalController) putGame(c *gin.Context) error {
	var req gameReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	g, err := ctrl.catalog.PutGame(c.Request.Context(), c.Param("code"),
		catalog.GameInput{Provider: req.Provider, Name: req.Name, Status: req.Status, Sort: req.Sort, LaunchURL: req.LaunchURL})
	if err != nil {
		return err
	}
	httpx.OK(c, g)
	return nil
}

// putIcon replaces a game's icon for its provider (one that sent the image
// some other way). The body is the image itself.
func (ctrl *internalController) putIcon(c *gin.Context) error {
	data, err := io.ReadAll(io.LimitReader(c.Request.Body, catalog.MaxIconBytes+1))
	if err != nil {
		return errorx.InvalidRequestError
	}
	g, err := ctrl.catalog.PutIcon(c.Request.Context(), "", c.Param("code"), data)
	if err != nil {
		return err
	}
	httpx.OK(c, model.NewGameView(g))
	return nil
}

func (ctrl *internalController) deleteGame(c *gin.Context) error {
	if err := ctrl.catalog.DeleteGame(c.Request.Context(), c.Param("code")); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}

func (ctrl *internalController) announcements(c *gin.Context) error {
	list, err := ctrl.catalog.Announcements(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

type announcementReq struct {
	Text     string     `json:"text" binding:"required,max=500"`
	Sort     int        `json:"sort"`
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	Operator string     `json:"operator" binding:"required,max=64"`
	// IdempotencyKey, on a create: a retry returns the first announcement.
	IdempotencyKey string `json:"idempotency_key" binding:"omitempty,min=8,max=64"`
}

func (r announcementReq) input() catalog.AnnouncementInput {
	return catalog.AnnouncementInput{Text: r.Text, Sort: r.Sort, StartsAt: r.StartsAt, EndsAt: r.EndsAt,
		Operator: r.Operator, IdempotencyKey: r.IdempotencyKey}
}

func (ctrl *internalController) createAnnouncement(c *gin.Context) error {
	var req announcementReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	a, err := ctrl.catalog.CreateAnnouncement(c.Request.Context(), req.input())
	if err != nil {
		return err
	}
	httpx.OK(c, a)
	return nil
}

func (ctrl *internalController) updateAnnouncement(c *gin.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	var req announcementReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	a, err := ctrl.catalog.UpdateAnnouncement(c.Request.Context(), id, req.input())
	if err != nil {
		return err
	}
	httpx.OK(c, a)
	return nil
}

func (ctrl *internalController) deleteAnnouncement(c *gin.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	if err := ctrl.catalog.DeleteAnnouncement(c.Request.Context(), id); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}

func (ctrl *internalController) listProviders(c *gin.Context) error {
	list, err := ctrl.providers.List(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

type providerReq struct {
	Name   string `json:"name" binding:"required,max=64"`
	Status string `json:"status" binding:"required,oneof=active suspended"`
	// CallbackURL receives the provider's balance callbacks; omitted: none.
	CallbackURL string `json:"callback_url" binding:"omitempty,http_url,max=255"`
}

// putProvider adds a provider or replaces its name, status and callback URL.
// A new provider has no secret: set one with setProviderSecret.
func (ctrl *internalController) putProvider(c *gin.Context) error {
	var req providerReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	p, err := ctrl.providers.Put(c.Request.Context(), c.Param("code"), req.Name, req.Status, req.CallbackURL)
	if err != nil {
		return err
	}
	httpx.OK(c, p)
	return nil
}

type secretReq struct {
	// Secret to import; empty asks platform for a new random one.
	Secret string `json:"secret" binding:"max=128"`
}

// setProviderSecret replaces a provider's API secret and answers it, the only
// time platform shows it. The previous secret stops working at once.
func (ctrl *internalController) setProviderSecret(c *gin.Context) error {
	var req secretReq
	if c.Request.ContentLength != 0 {
		if err := httpx.Bind(c, &req); err != nil {
			return err
		}
	}
	secret, err := ctrl.providers.SetSecret(c.Request.Context(), c.Param("code"), req.Secret)
	if err != nil {
		return err
	}
	httpx.OK(c, gin.H{"provider": c.Param("code"), "secret": secret})
	return nil
}

// deleteProvider removes a provider whose games are all gone.
func (ctrl *internalController) deleteProvider(c *gin.Context) error {
	if err := ctrl.providers.Delete(c.Request.Context(), c.Param("code")); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}

type callbacksQuery struct {
	Status string `form:"status" binding:"omitempty,oneof=pending delivered failed"`
	Limit  int    `form:"limit" binding:"omitempty,min=1,max=200"`
}

// providerCallbacks lists a provider's latest balance callbacks, newest
// first (50 unless limit says otherwise).
func (ctrl *internalController) providerCallbacks(c *gin.Context) error {
	var q callbacksQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	list, err := ctrl.callbacks.List(c.Request.Context(), c.Param("code"), q.Status, q.Limit)
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

// resendCallback sends a failed callback again.
func (ctrl *internalController) resendCallback(c *gin.Context) error {
	id, err := pathID(c, "id")
	if err != nil {
		return err
	}
	if err := ctrl.callbacks.Resend(c.Request.Context(), c.Param("code"), id); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}

type testLaunchReq struct {
	UserID   string `json:"user_id" binding:"required,max=20"`
	Lang     string `json:"lang" binding:"omitempty,oneof=en zh-TW"`
	Operator string `json:"operator" binding:"required,max=64"`
}

// testLaunch issues a launch of any game, listed or not, for a test player,
// so its provider can test it before it is listed. Who asked is logged.
func (ctrl *internalController) testLaunch(c *gin.Context) error {
	var req testLaunchReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	uid, err := strconv.ParseUint(req.UserID, 10, 64)
	if err != nil || uid == 0 {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "user_id: a player ID")
	}
	if req.Lang == "" {
		req.Lang = launch.Langs[0]
	}
	v, err := ctrl.launch.TestLaunch(c.Request.Context(), uid, c.Param("code"), req.Lang, req.Operator)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

func (ctrl *internalController) testPlayers(c *gin.Context) error {
	list, err := ctrl.providers.TestPlayers(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

type testPlayerReq struct {
	Operator string `json:"operator" binding:"required,max=64"`
	Note     string `json:"note" binding:"max=255"`
}

// putTestPlayer marks a player account as kept for testing: test launches
// are issued for these only.
func (ctrl *internalController) putTestPlayer(c *gin.Context) error {
	uid, err := pathID(c, "uid")
	if err != nil {
		return err
	}
	var req testPlayerReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.providers.PutTestPlayer(c.Request.Context(), uid, req.Operator, req.Note); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}

func (ctrl *internalController) deleteTestPlayer(c *gin.Context) error {
	uid, err := pathID(c, "uid")
	if err != nil {
		return err
	}
	if err := ctrl.providers.DeleteTestPlayer(c.Request.Context(), uid); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}

// unlinkPlayer takes a player away from a provider, which then reaches the
// player again only after the player opens one of its games.
func (ctrl *internalController) unlinkPlayer(c *gin.Context) error {
	uid, err := pathID(c, "uid")
	if err != nil {
		return err
	}
	if err := ctrl.providers.Unlink(c.Request.Context(), c.Param("code"), uid); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}
