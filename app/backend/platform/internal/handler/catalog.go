package handler

import (
	"time"

	"slotdemo/platform/internal/service/catalog"

	"github.com/gin-gonic/gin"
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
	Name   string `json:"name" binding:"required,max=64"`
	Status string `json:"status" binding:"required,oneof=active maintenance hidden"`
	Sort   int    `json:"sort"`
	// LaunchURL is where a launch sends the player; empty: the game cannot be launched.
	LaunchURL string `json:"launch_url" binding:"omitempty,http_url,max=255"`
}

func (ctrl *internalController) putGame(c *gin.Context) error {
	var req gameReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	g, err := ctrl.catalog.PutGame(c.Request.Context(), c.Param("code"),
		catalog.GameInput{Name: req.Name, Status: req.Status, Sort: req.Sort, LaunchURL: req.LaunchURL})
	if err != nil {
		return err
	}
	httpx.OK(c, g)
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
}

func (r announcementReq) input() catalog.AnnouncementInput {
	return catalog.AnnouncementInput{Text: r.Text, Sort: r.Sort, StartsAt: r.StartsAt, EndsAt: r.EndsAt, Operator: r.Operator}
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
	id, err := httpx.PathUint64(c, "id")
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
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	if err := ctrl.catalog.DeleteAnnouncement(c.Request.Context(), id); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}

type redeemReq struct {
	Token string `json:"token" binding:"required,max=128"`
}

// redeemLaunch uses up a launch token for game: who is playing, at which
// token version, which game and in which language.
func (ctrl *internalController) redeemLaunch(c *gin.Context) error {
	var req redeemReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	t, err := ctrl.launch.Redeem(c.Request.Context(), req.Token)
	if err != nil {
		return err
	}
	httpx.OK(c, t)
	return nil
}
