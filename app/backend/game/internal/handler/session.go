package handler

import (
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/service/sessions"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

// limitSessions caps session starts per client IP: a launch token is 43
// random characters, so this only keeps a client from hammering platform.
var limitSessions = httpx.Limit{Max: 30, Window: time.Minute}

// sessionController starts game sessions from launch tokens; it needs no
// token of its own.
type sessionController struct {
	sessions *sessions.Service
	limits   limits
}

func NewSessionController(cfg *config.Config, s *sessions.Service, l *httpx.RateLimiter) *sessionController {
	return &sessionController{sessions: s, limits: newLimits(cfg, l)}
}

func (ctrl *sessionController) Register(rg *gin.RouterGroup) {
	rg.POST("/api/game/v1/sessions", ctrl.limits.byIP("sessions", limitSessions), httpx.Handle(ctrl.start))
}

type sessionReq struct {
	LaunchToken string `json:"launch_token" binding:"required,max=128"`
}

func (ctrl *sessionController) start(c *gin.Context) error {
	var req sessionReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	s, err := ctrl.sessions.Start(c.Request.Context(), req.LaunchToken)
	if err != nil {
		return err
	}
	httpx.OK(c, s)
	return nil
}
