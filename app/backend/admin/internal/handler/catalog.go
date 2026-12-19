package handler

import (
	"io"
	"net/http"
	"time"

	"slotdemo/admin/internal/service/catalog"
	"slotdemo/admin/internal/service/rbac"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// maxIconUpload caps an icon upload read here; platform holds icons to its
// own, smaller limit and checks the image.
const maxIconUpload = 1 << 20

// catalogController serves the game catalog and the announcements.
type catalogController struct {
	auth    *authenticated
	catalog *catalog.Service
}

func NewCatalogController(auth *authenticated, c *catalog.Service) *catalogController {
	return &catalogController{auth: auth, catalog: c}
}

func (ctrl *catalogController) Register(rg *gin.RouterGroup) {
	// public, as platform's: an <img> sends no access token
	rg.GET(Prefix+"/games/:code/icon", httpx.Handle(ctrl.icon))

	g := rg.Group(Prefix, append(ctrl.auth.handlers(), rbac.Require(rbac.PermCatalogManage))...)
	g.GET("/games", httpx.Handle(ctrl.games))
	g.PUT("/games/:code", httpx.Handle(ctrl.putGame))
	g.DELETE("/games/:code", httpx.Handle(ctrl.deleteGame))
	g.PUT("/games/:code/icon", httpx.Handle(ctrl.putIcon))
	g.GET("/providers", httpx.Handle(ctrl.providers))
	g.GET("/announcements", httpx.Handle(ctrl.announcements))
	g.POST("/announcements", httpx.Handle(ctrl.createAnnouncement))
	g.PUT("/announcements/:id", httpx.Handle(ctrl.updateAnnouncement))
	g.DELETE("/announcements/:id", httpx.Handle(ctrl.deleteAnnouncement))
}

func (ctrl *catalogController) games(c *gin.Context) error {
	list, err := ctrl.catalog.Games(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

func (ctrl *catalogController) providers(c *gin.Context) error {
	list, err := ctrl.catalog.Providers(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

// gameReq is every field of a game; platform validates them.
type gameReq struct {
	Provider  string `json:"provider" binding:"required,max=32"`
	Name      string `json:"name" binding:"required,max=64"`
	Status    string `json:"status" binding:"required,oneof=active maintenance hidden"`
	Sort      int    `json:"sort" binding:"gte=-2147483648,lte=2147483647"` // platform keeps an int32
	LaunchURL string `json:"launch_url" binding:"max=255"`
	Reason    string `json:"reason" binding:"max=255"`
	// Create: the admin adds a new game, so an existing code is a conflict.
	Create bool `json:"create"`
}

func (ctrl *catalogController) putGame(c *gin.Context) error {
	var req gameReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	g, err := ctrl.catalog.PutGame(c.Request.Context(), actor(c), c.Param("code"), catalog.GameInput{
		Provider: req.Provider, Name: req.Name, Status: req.Status, Sort: req.Sort, LaunchURL: req.LaunchURL}, req.Reason, req.Create)
	if err != nil {
		return err
	}
	httpx.OK(c, g)
	return nil
}

type optionalReason struct {
	Reason string `json:"reason" binding:"max=255"`
}

func (ctrl *catalogController) deleteGame(c *gin.Context) error {
	var req optionalReason
	if c.Request.ContentLength != 0 { // the body is optional
		if err := httpx.Bind(c, &req); err != nil {
			return err
		}
	}
	if err := ctrl.catalog.DeleteGame(c.Request.Context(), actor(c), c.Param("code"), req.Reason); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}

// putIcon takes the image as the body.
func (ctrl *catalogController) putIcon(c *gin.Context) error {
	data, err := io.ReadAll(io.LimitReader(c.Request.Body, maxIconUpload+1))
	if err != nil || len(data) == 0 {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "the body is the image")
	}
	if len(data) > maxIconUpload {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "icon: too large")
	}
	g, err := ctrl.catalog.PutIcon(c.Request.Context(), actor(c), c.Param("code"), data)
	if err != nil {
		return err
	}
	httpx.OK(c, g)
	return nil
}

// icon hands on platform's answer: the image with its caching headers, or
// 304 for a matching If-None-Match.
func (ctrl *catalogController) icon(c *gin.Context) error {
	h := http.Header{}
	if v := c.GetHeader("If-None-Match"); v != "" {
		h.Set("If-None-Match", v)
	}
	raw, err := ctrl.catalog.Icon(c.Request.Context(), c.Param("code"), c.Request.URL.RawQuery, h)
	if err != nil {
		return err
	}
	for k, v := range raw.Header {
		c.Writer.Header()[k] = v
	}
	if raw.Status == http.StatusNotModified {
		c.Status(http.StatusNotModified)
		return nil
	}
	c.Data(raw.Status, raw.Header.Get("Content-Type"), raw.Body)
	return nil
}

func (ctrl *catalogController) announcements(c *gin.Context) error {
	list, err := ctrl.catalog.Announcements(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, list)
	return nil
}

type announcementReq struct {
	Text     string     `json:"text" binding:"required,max=500"`
	Sort     int        `json:"sort" binding:"gte=-2147483648,lte=2147483647"` // platform keeps an int32
	StartsAt *time.Time `json:"starts_at"`
	EndsAt   *time.Time `json:"ends_at"`
	// IdempotencyKey is required on a create (one per new announcement):
	// a retry adds it once. An update ignores it.
	IdempotencyKey string `json:"idempotency_key" binding:"omitempty,min=8,max=64"`
}

func bindAnnouncement(c *gin.Context) (catalog.AnnouncementInput, error) {
	var req announcementReq
	if err := httpx.Bind(c, &req); err != nil {
		return catalog.AnnouncementInput{}, err
	}
	return catalog.AnnouncementInput{Text: req.Text, Sort: req.Sort, StartsAt: req.StartsAt, EndsAt: req.EndsAt,
		IdempotencyKey: req.IdempotencyKey}, nil
}

func (ctrl *catalogController) createAnnouncement(c *gin.Context) error {
	in, err := bindAnnouncement(c)
	if err != nil {
		return err
	}
	if in.IdempotencyKey == "" {
		return errorx.Errorf(errorx.ErrorCodeInvalidRequest, "idempotency_key: required")
	}
	a, err := ctrl.catalog.CreateAnnouncement(c.Request.Context(), actor(c), in)
	if err != nil {
		return err
	}
	httpx.Status(c, http.StatusCreated, a)
	return nil
}

func (ctrl *catalogController) updateAnnouncement(c *gin.Context) error {
	id, err := idParam(c)
	if err != nil {
		return err
	}
	in, err := bindAnnouncement(c)
	if err != nil {
		return err
	}
	in.IdempotencyKey = ""
	a, err := ctrl.catalog.UpdateAnnouncement(c.Request.Context(), actor(c), id, in)
	if err != nil {
		return err
	}
	httpx.OK(c, a)
	return nil
}

func (ctrl *catalogController) deleteAnnouncement(c *gin.Context) error {
	id, err := idParam(c)
	if err != nil {
		return err
	}
	if err := ctrl.catalog.DeleteAnnouncement(c.Request.Context(), actor(c), id); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}
