package handler

import (
	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/model"
	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/rbac"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

type meController struct {
	cfg     *config.Config
	auth    *authenticated
	admins  *admins.Service
	limiter *httpx.RateLimiter
}

func NewMeController(cfg *config.Config, auth *authenticated, a *admins.Service, l *httpx.RateLimiter) *meController {
	return &meController{cfg: cfg, auth: auth, admins: a, limiter: l}
}

func (ctrl *meController) Register(rg *gin.RouterGroup) {
	g := rg.Group(Prefix+"/me", ctrl.auth.handlers()...)
	g.GET("", httpx.Handle(ctrl.get))
	g.PUT("/password", ctrl.limiter.BySubject("password", limitSensitive), httpx.Handle(ctrl.password))
}

func (ctrl *meController) get(c *gin.Context) error {
	a := rbac.Admin(c)
	v := model.NewAdminView(a).WithLimits(a.Role, ctrl.cfg.AdjustLimit)
	httpx.OK(c, v)
	return nil
}

type passwordReq struct {
	CurrentPassword string `json:"current_password" binding:"required,max=128"`
	NewPassword     string `json:"new_password" binding:"required,max=128"`
}

// password changes the admin's password; every other session ends, and this
// one goes on with a new token pair.
func (ctrl *meController) password(c *gin.Context) error {
	var req passwordReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	s, err := ctrl.admins.ChangePassword(c.Request.Context(), actor(c), req.CurrentPassword, req.NewPassword, clientMeta(c))
	if err != nil {
		return err
	}
	setRefreshCookie(c, ctrl.cfg, s.RefreshToken)
	httpx.OK(c, s)
	return nil
}
