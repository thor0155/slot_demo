package handler

import (
	"net/http"
	"time"

	"slotdemo/auth/internal/config"
	"slotdemo/auth/internal/service/accounts"
	"slotdemo/auth/internal/service/sessions"
	"slotdemo/pkg/server/httpx"

	"github.com/gin-gonic/gin"
)

// Rate limits per client IP (see docs/01-auth-service.md).
var (
	limitRegister = httpx.Limit{Max: 10, Window: time.Hour}
	limitLogin    = httpx.Limit{Max: 20, Window: time.Minute}
	limitVerify   = httpx.Limit{Max: 30, Window: time.Minute}
	limitRefresh  = httpx.Limit{Max: 60, Window: time.Minute}
)

type authController struct {
	accounts *accounts.Service
	sessions *sessions.Service
	limiter  *httpx.RateLimiter
	scale    int64
}

func NewAuthController(cfg *config.Config, a *accounts.Service, s *sessions.Service, l *httpx.RateLimiter) *authController {
	scale := cfg.RateLimitMultiplier
	if scale < 1 {
		scale = 1
	}
	return &authController{accounts: a, sessions: s, limiter: l, scale: scale}
}

func (ctrl *authController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/api/auth/v1")
	g.POST("/register", ctrl.limit("register", limitRegister), httpx.Handle(ctrl.register))
	g.POST("/register/verify", ctrl.limit("verify", limitVerify), httpx.Handle(ctrl.verify))
	g.POST("/register/resend", ctrl.limit("register", limitRegister), httpx.Handle(ctrl.resend))
	g.POST("/login", ctrl.limit("login", limitLogin), httpx.Handle(ctrl.login))
	g.POST("/login/mfa", ctrl.limit("verify", limitVerify), httpx.Handle(ctrl.loginMFA))
	g.POST("/token/refresh", ctrl.limit("refresh", limitRefresh), httpx.Handle(ctrl.refresh))
	g.POST("/logout", ctrl.limit("refresh", limitRefresh), httpx.Handle(ctrl.logout))
	g.POST("/password/forgot", ctrl.limit("register", limitRegister), httpx.Handle(ctrl.forgot))
	g.POST("/password/reset", ctrl.limit("verify", limitVerify), httpx.Handle(ctrl.reset))
}

func (ctrl *authController) limit(scope string, l httpx.Limit) gin.HandlerFunc {
	l.Max *= ctrl.scale
	return func(c *gin.Context) {
		if err := ctrl.limiter.Allow(c.Request.Context(), scope, c.ClientIP(), l); err != nil {
			httpx.Error(c, err)
			return
		}
		c.Next()
	}
}

var accepted = gin.H{"status": "accepted"}

type registerReq struct {
	Email    string `json:"email" binding:"required,max=254"`
	Password string `json:"password" binding:"required,max=128"`
	Nickname string `json:"nickname" binding:"required,max=64"`
}

func (ctrl *authController) register(c *gin.Context) error {
	var req registerReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.accounts.Register(c.Request.Context(), req.Email, req.Password, req.Nickname); err != nil {
		return err
	}
	httpx.Status(c, http.StatusAccepted, accepted)
	return nil
}

type emailCodeReq struct {
	Email string `json:"email" binding:"required,max=254"`
	Code  string `json:"code" binding:"required,len=6,numeric"`
}

func (ctrl *authController) verify(c *gin.Context) error {
	var req emailCodeReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	pair, err := ctrl.accounts.VerifyEmail(c.Request.Context(), req.Email, req.Code, clientMeta(c))
	if err != nil {
		return err
	}
	httpx.OK(c, pair)
	return nil
}

type emailReq struct {
	Email string `json:"email" binding:"required,max=254"`
}

func (ctrl *authController) resend(c *gin.Context) error {
	var req emailReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.accounts.ResendVerification(c.Request.Context(), req.Email); err != nil {
		return err
	}
	httpx.Status(c, http.StatusAccepted, accepted)
	return nil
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
	res, err := ctrl.sessions.Login(c.Request.Context(), req.Email, req.Password, clientMeta(c))
	if err != nil {
		return err
	}
	httpx.OK(c, res)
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
	pair, err := ctrl.sessions.LoginMFA(c.Request.Context(), req.MfaToken, req.Code, clientMeta(c))
	if err != nil {
		return err
	}
	httpx.OK(c, pair)
	return nil
}

type refreshReq struct {
	RefreshToken string `json:"refresh_token" binding:"required,max=128"`
}

func (ctrl *authController) refresh(c *gin.Context) error {
	var req refreshReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	pair, err := ctrl.sessions.Refresh(c.Request.Context(), req.RefreshToken, clientMeta(c))
	if err != nil {
		return err
	}
	httpx.OK(c, pair)
	return nil
}

func (ctrl *authController) logout(c *gin.Context) error {
	var req refreshReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.sessions.Logout(c.Request.Context(), req.RefreshToken); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (ctrl *authController) forgot(c *gin.Context) error {
	var req emailReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.accounts.ForgotPassword(c.Request.Context(), req.Email); err != nil {
		return err
	}
	httpx.Status(c, http.StatusAccepted, accepted)
	return nil
}

type resetReq struct {
	Email       string `json:"email" binding:"required,max=254"`
	Code        string `json:"code" binding:"required,len=6,numeric"`
	NewPassword string `json:"new_password" binding:"required,max=128"`
}

func (ctrl *authController) reset(c *gin.Context) error {
	var req resetReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if err := ctrl.accounts.ResetPassword(c.Request.Context(), req.Email, req.Code, req.NewPassword); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}
