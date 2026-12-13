package handler

import (
	"net/http"

	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/model"
	"slotdemo/admin/internal/service/sessions"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

type authController struct {
	cfg      *config.Config
	sessions *sessions.Service
	limiter  *httpx.RateLimiter
}

func NewAuthController(cfg *config.Config, s *sessions.Service, l *httpx.RateLimiter) *authController {
	return &authController{cfg: cfg, sessions: s, limiter: l}
}

func (ctrl *authController) Register(rg *gin.RouterGroup) {
	g := rg.Group(Prefix + "/auth")
	g.POST("/login", ctrl.limiter.ByIP("login", limitLogin), httpx.Handle(ctrl.login))
	g.POST("/login/mfa", ctrl.limiter.ByIP("code", limitCode), httpx.Handle(ctrl.loginMFA))
	g.POST("/totp/enable", ctrl.limiter.ByIP("code", limitCode), httpx.Handle(ctrl.enroll))
	g.POST("/refresh", ctrl.limiter.ByIP("refresh", limitRefresh), requireCSRF, httpx.Handle(ctrl.refresh))
	g.POST("/logout", ctrl.limiter.ByIP("refresh", limitRefresh), requireCSRF, httpx.Handle(ctrl.logout))
}

type loginReq struct {
	Email    string `json:"email" binding:"required,max=254"`
	Password string `json:"password" binding:"required,max=128"`
}

func (ctrl *authController) login(c *gin.Context) error {
	var req loginReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	step, err := ctrl.sessions.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		return err
	}
	httpx.OK(c, step)
	return nil
}

type mfaReq struct {
	MfaToken string `json:"mfa_token" binding:"required,max=64"`
	Code     string `json:"code" binding:"required,len=6,numeric"`
}

func (ctrl *authController) loginMFA(c *gin.Context) error {
	var req mfaReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	s, err := ctrl.sessions.LoginMFA(c.Request.Context(), req.MfaToken, req.Code, clientMeta(c))
	return ctrl.started(c, s, err)
}

type enrollReq struct {
	EnrollToken string `json:"enroll_token" binding:"required,max=64"`
	Code        string `json:"code" binding:"required,len=6,numeric"`
}

func (ctrl *authController) enroll(c *gin.Context) error {
	var req enrollReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	s, err := ctrl.sessions.EnrollTOTP(c.Request.Context(), req.EnrollToken, req.Code, clientMeta(c))
	return ctrl.started(c, s, err)
}

// started answers a new session: the refresh token as the cookie, the rest
// in the body.
func (ctrl *authController) started(c *gin.Context, s *model.Session, err error) error {
	if err != nil {
		return err
	}
	setRefreshCookie(c, ctrl.cfg, s.RefreshToken)
	httpx.OK(c, s)
	return nil
}

func (ctrl *authController) refresh(c *gin.Context) error {
	raw, err := c.Cookie(refreshCookie)
	if err != nil || raw == "" || len(raw) > 128 {
		return errorx.InvalidTokenError
	}
	s, err := ctrl.sessions.Refresh(c.Request.Context(), raw, clientMeta(c))
	if err != nil {
		if errorx.GetCode(err) == errorx.ErrorCodeInvalidToken {
			clearRefreshCookie(c, ctrl.cfg)
		}
		return err
	}
	return ctrl.started(c, s, nil)
}

func (ctrl *authController) logout(c *gin.Context) error {
	if raw, err := c.Cookie(refreshCookie); err == nil && raw != "" && len(raw) <= 128 {
		if err := ctrl.sessions.Logout(c.Request.Context(), raw); err != nil {
			return err
		}
	}
	clearRefreshCookie(c, ctrl.cfg)
	c.Status(http.StatusNoContent)
	return nil
}
