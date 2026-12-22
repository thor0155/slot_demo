package handler

import (
	"slotdemo/auth/internal/service/accounts"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/httpx"
)

type meController struct {
	accounts *accounts.Service
	verifier *authx.Verifier
	limiter  *httpx.RateLimiter
}

func NewMeController(a *accounts.Service, v *authx.Verifier, l *httpx.RateLimiter) *meController {
	return &meController{accounts: a, verifier: v, limiter: l}
}

func (ctrl *meController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/api/auth/v1/me", httpx.RequireAuth(ctrl.verifier))
	g.GET("", httpx.Handle(ctrl.get))
	g.PATCH("", httpx.Handle(ctrl.update))
	// cancelling the player's own pending TOTP reset: any signed-in session
	g.DELETE("/totp/reset", httpx.Handle(ctrl.cancelTOTPReset))
	// These check a password or a TOTP code (or start doing so): limit them
	// per player so a stolen access token cannot be used to brute-force them.
	sensitive := g.Group("", ctrl.limiter.BySubject("me", limitSensitive))
	sensitive.POST("/password", httpx.Handle(ctrl.changePassword))
	sensitive.POST("/totp/setup", httpx.Handle(ctrl.totpSetup))
	sensitive.POST("/totp/enable", httpx.Handle(ctrl.totpEnable))
	sensitive.POST("/totp/disable", httpx.Handle(ctrl.totpDisable))
	sensitive.POST("/totp/recovery-codes", httpx.Handle(ctrl.recoveryCodes))
}

func (ctrl *meController) get(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	v, err := ctrl.accounts.Me(c.Request.Context(), uid)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

func (ctrl *meController) cancelTOTPReset(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	v, err := ctrl.accounts.CancelTOTPReset(c.Request.Context(), uid)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

// updateMeReq changes what it carries: the nickname, the language of the
// player's mails, or both.
type updateMeReq struct {
	Nickname *string `json:"nickname" binding:"required_without=Lang,omitempty,max=64"`
	Lang     *string `json:"lang" binding:"required_without=Nickname,omitempty,oneof=en zh-TW"`
}

func (ctrl *meController) update(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var req updateMeReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	v, err := ctrl.accounts.UpdateMe(c.Request.Context(), uid, req.Nickname, req.Lang)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

type changePasswordReq struct {
	OldPassword string `json:"old_password" binding:"required,max=128"`
	NewPassword string `json:"new_password" binding:"required,max=128"`
}

func (ctrl *meController) changePassword(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var req changePasswordReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	pair, err := ctrl.accounts.ChangePassword(c.Request.Context(), uid, req.OldPassword, req.NewPassword, clientMeta(c))
	if err != nil {
		return err
	}
	httpx.OK(c, pair)
	return nil
}

// reenrollReq carries the reenroll token of a recovery-code sign-in, to
// replace the authenticator while TOTP is on; the body may be empty.
type reenrollReq struct {
	Reenroll string `json:"reenroll_token" binding:"omitempty,max=64"`
}

func (ctrl *meController) totpSetup(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var req reenrollReq
	if c.Request.ContentLength != 0 {
		if err := httpx.Bind(c, &req); err != nil {
			return err
		}
	}
	setup, err := ctrl.accounts.SetupTOTP(c.Request.Context(), uid, req.Reenroll)
	if err != nil {
		return err
	}
	httpx.OK(c, setup)
	return nil
}

type codeReq struct {
	Code string `json:"code" binding:"required,len=6,numeric"`
}

type enableReq struct {
	Code     string `json:"code" binding:"required,len=6,numeric"`
	Reenroll string `json:"reenroll_token" binding:"omitempty,max=64"`
}

func (ctrl *meController) totpEnable(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var req enableReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	v, err := ctrl.accounts.EnableTOTP(c.Request.Context(), uid, req.Code, req.Reenroll)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

func (ctrl *meController) recoveryCodes(c *gin.Context) error {
	return ctrl.withCode(c, func(uid uint64, code string) (any, error) {
		return ctrl.accounts.NewRecoveryCodes(c.Request.Context(), uid, code)
	})
}

func (ctrl *meController) withCode(c *gin.Context, run func(uid uint64, code string) (any, error)) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var req codeReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	v, err := run(uid, req.Code)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

// disableReq carries a TOTP code or a recovery code, exactly one of them.
type disableReq struct {
	Code         string `json:"code" binding:"required_without=RecoveryCode,excluded_with=RecoveryCode,omitempty,len=6,numeric"`
	RecoveryCode string `json:"recovery_code" binding:"omitempty,max=32"`
}

func (ctrl *meController) totpDisable(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var req disableReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	v, err := ctrl.accounts.DisableTOTP(c.Request.Context(), uid, req.Code, req.RecoveryCode)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}
