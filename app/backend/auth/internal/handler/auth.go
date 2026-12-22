package handler

import (
	"net/http"

	"slotdemo/auth/internal/service/accounts"
	"slotdemo/auth/internal/service/mails"
	"slotdemo/auth/internal/service/sessions"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

type authController struct {
	accounts *accounts.Service
	sessions *sessions.Service
	limiter  *httpx.RateLimiter
}

func NewAuthController(a *accounts.Service, s *sessions.Service, l *httpx.RateLimiter) *authController {
	return &authController{accounts: a, sessions: s, limiter: l}
}

func (ctrl *authController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/api/auth/v1")
	g.POST("/register", ctrl.limiter.ByIP("register", limitRegister), httpx.Handle(ctrl.register))
	g.POST("/register/verify", ctrl.limiter.ByIP("verify", limitVerify), httpx.Handle(ctrl.verify))
	g.POST("/register/resend", ctrl.limiter.ByIP("register", limitRegister), httpx.Handle(ctrl.resend))
	g.POST("/login", ctrl.limiter.ByIP("login", limitLogin), httpx.Handle(ctrl.login))
	g.POST("/login/mfa", ctrl.limiter.ByIP("verify", limitVerify), httpx.Handle(ctrl.loginMFA))
	g.POST("/login/totp-reset", ctrl.limiter.ByIP("verify", limitVerify), httpx.Handle(ctrl.requestTOTPReset))
	g.POST("/token/refresh", ctrl.limiter.ByIP("refresh", limitRefresh), httpx.Handle(ctrl.refresh))
	g.POST("/logout", ctrl.limiter.ByIP("refresh", limitRefresh), httpx.Handle(ctrl.logout))
	g.POST("/password/forgot", ctrl.limiter.ByIP("register", limitRegister), httpx.Handle(ctrl.forgot))
	g.POST("/password/reset", ctrl.limiter.ByIP("verify", limitVerify), httpx.Handle(ctrl.reset))
}

var accepted = gin.H{"status": "accepted"}

type registerReq struct {
	Email    string `json:"email" binding:"required,max=254"`
	Password string `json:"password" binding:"required,max=128"`
	Nickname string `json:"nickname" binding:"required,max=64"`
	// Lang is the language of the player's mails; the Accept-Language
	// header's when empty.
	Lang string `json:"lang" binding:"omitempty,oneof=en zh-TW"`
}

func (ctrl *authController) register(c *gin.Context) error {
	var req registerReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	if req.Lang == "" {
		req.Lang = mails.FromAcceptLanguage(c.GetHeader("Accept-Language"))
	}
	if err := ctrl.accounts.Register(c.Request.Context(), req.Email, req.Password, req.Nickname, req.Lang); err != nil {
		return err
	}
	httpx.Status(c, http.StatusAccepted, accepted)
	return nil
}

type verifyReq struct {
	Email    string `json:"email" binding:"required,max=254"`
	Password string `json:"password" binding:"required,max=128"`
	Code     string `json:"code" binding:"required,len=6,numeric"`
}

func (ctrl *authController) verify(c *gin.Context) error {
	var req verifyReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	pair, err := ctrl.accounts.VerifyEmail(c.Request.Context(), req.Email, req.Password, req.Code, clientMeta(c))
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

// mfaReq carries a TOTP code or a recovery code, exactly one of them.
type mfaReq struct {
	MfaToken     string `json:"mfa_token" binding:"required,max=64"`
	Code         string `json:"code" binding:"required_without=RecoveryCode,excluded_with=RecoveryCode,omitempty,len=6,numeric"`
	RecoveryCode string `json:"recovery_code" binding:"omitempty,max=32"`
}

func (ctrl *authController) loginMFA(c *gin.Context) error {
	var req mfaReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	pair, err := ctrl.sessions.LoginMFA(c.Request.Context(), req.MfaToken, req.Code, req.RecoveryCode, clientMeta(c))
	if err != nil {
		return err
	}
	httpx.OK(c, pair)
	return nil
}

type mfaTokenReq struct {
	MfaToken string `json:"mfa_token" binding:"required,max=64"`
}

// requestTOTPReset asks, at the second step, to turn TOTP off after the wait.
func (ctrl *authController) requestTOTPReset(c *gin.Context) error {
	var req mfaTokenReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	pending, err := ctrl.sessions.RequestTOTPReset(c.Request.Context(), req.MfaToken, clientMeta(c))
	if err != nil {
		return err
	}
	httpx.Status(c, http.StatusAccepted, pending)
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
