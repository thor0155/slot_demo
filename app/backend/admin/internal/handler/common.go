package handler

import (
	"net/http"
	"time"

	"slotdemo/admin/internal/config"
	"slotdemo/admin/internal/dao/admind"
	"slotdemo/admin/internal/model"
	"slotdemo/admin/internal/model/entity"
	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/rbac"
	"slotdemo/admin/internal/service/stepup"
	"slotdemo/pkg/apierr"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// Prefix of the admin API.
const Prefix = "/api/admin/v1"

// The refresh token travels in an HttpOnly cookie that only the auth
// endpoints receive (docs/06-admin-web.md#security); the admin web and this
// API share an origin. Refresh and logout also need the CSRF header, which
// a cross-site form cannot send.
const (
	refreshCookie = "admin_refresh"
	cookiePath    = Prefix + "/auth"
	csrfHeader    = "X-Requested-With"
	// stepUpHeader carries the grant of a fresh TOTP code (stepup).
	stepUpHeader = "X-Step-Up"
)

var (
	limitLogin     = httpx.Limit{Max: 10, Window: time.Minute}
	limitCode      = httpx.Limit{Max: 10, Window: time.Minute}
	limitRefresh   = httpx.Limit{Max: 60, Window: time.Minute}
	limitSensitive = httpx.Limit{Max: 10, Window: 10 * time.Minute}
	limitAdjust    = httpx.Limit{Max: 30, Window: time.Minute} // wallet adjustments per admin
	limitStepUp    = httpx.Limit{Max: 10, Window: time.Minute} // step-up codes per admin
)

func clientMeta(c *gin.Context) model.ClientMeta {
	ua := c.Request.UserAgent()
	if len(ua) > 255 {
		ua = ua[:255]
	}
	return model.ClientMeta{IP: c.ClientIP(), UserAgent: ua}
}

func setRefreshCookie(c *gin.Context, cfg *config.Config, raw string) {
	http.SetCookie(c.Writer, &http.Cookie{Name: refreshCookie, Value: raw, Path: cookiePath,
		MaxAge: int(cfg.RefreshTTL.Seconds()), HttpOnly: true, Secure: cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
}

func clearRefreshCookie(c *gin.Context, cfg *config.Config) {
	http.SetCookie(c.Writer, &http.Cookie{Name: refreshCookie, Value: "", Path: cookiePath, MaxAge: -1,
		HttpOnly: true, Secure: cfg.CookieSecure, SameSite: http.SameSiteStrictMode})
}

// requireCSRF refuses a cookie-authenticated request without the CSRF header.
func requireCSRF(c *gin.Context) {
	if c.GetHeader(csrfHeader) == "" {
		httpx.Error(c, errorx.Errorf(errorx.ErrorCodeForbidden, "missing "+csrfHeader+" header"))
		return
	}
	c.Next()
}

// authenticated is the guard of every signed-in route: a valid admin access
// token, and the admin it names still active, kept for rbac and handlers.
// Role changes end sessions, but the role is read here on every request
// anyway, so a check never trusts a stale one.
type authenticated struct {
	verifier *authx.Verifier
	admins   admind.AdminDao
	mysql    db.MysqlDB
	stepUps  *stepup.Service
}

func NewAuthenticated(v *authx.Verifier, a admind.AdminDao, mysql db.MysqlDB, s *stepup.Service) *authenticated {
	return &authenticated{verifier: v, admins: a, mysql: mysql, stepUps: s}
}

func (m *authenticated) handlers() []gin.HandlerFunc {
	return []gin.HandlerFunc{httpx.RequireAuth(m.verifier), m.load}
}

func (m *authenticated) load(c *gin.Context) {
	id, err := httpx.SubjectID(c)
	if err != nil {
		httpx.Error(c, err)
		return
	}
	a, err := m.admins.FindByID(m.mysql.Session().WithContext(c.Request.Context()), id)
	if err != nil {
		httpx.Error(c, err)
		return
	}
	if a == nil || a.Status != entity.StatusActive {
		httpx.Error(c, errorx.InvalidTokenError)
		return
	}
	rbac.SetAdmin(c, a)
	c.Next()
}

// stepUp guards a sensitive action: it goes after the permission check
// (an admin who may not do it is refused before being asked for a code),
// and refuses a request without an open grant with StepUpRequired, which
// the admin web answers by asking for a code and sending it again.
func (m *authenticated) stepUp(c *gin.Context) {
	ok, err := m.stepUps.Valid(c.Request.Context(), rbac.Admin(c), c.GetHeader(stepUpHeader))
	if err != nil {
		httpx.Error(c, err)
		return
	}
	if !ok {
		httpx.Error(c, apierr.StepUpRequiredError)
		return
	}
	c.Next()
}

func actor(c *gin.Context) admins.Actor {
	return admins.Actor{Admin: rbac.Admin(c), IP: c.ClientIP()}
}
