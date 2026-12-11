package handler

import (
	"strconv"
	"time"

	"slotdemo/auth/internal/config"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

// Rate limits (see docs/01-auth-service.md), scaled by auth.rateLimitMultiplier.
var (
	// per client IP
	limitRegister = httpx.Limit{Max: 10, Window: time.Hour}
	limitLogin    = httpx.Limit{Max: 20, Window: time.Minute}
	limitVerify   = httpx.Limit{Max: 30, Window: time.Minute}
	limitRefresh  = httpx.Limit{Max: 60, Window: time.Minute}
	// per signed-in player: password change and TOTP setup/enable/disable
	limitSensitive = httpx.Limit{Max: 10, Window: time.Minute}
)

type limits struct {
	limiter *httpx.RateLimiter
	scale   int64
}

func newLimits(cfg *config.Config, l *httpx.RateLimiter) limits {
	scale := cfg.RateLimitMultiplier
	if scale < 1 {
		scale = 1
	}
	return limits{limiter: l, scale: scale}
}

// byIP limits requests per client IP.
func (ls limits) byIP(scope string, l httpx.Limit) gin.HandlerFunc {
	return ls.handler(scope, l, func(c *gin.Context) (string, error) { return c.ClientIP(), nil })
}

// bySubject limits requests per player; it must run after httpx.RequireAuth.
func (ls limits) bySubject(scope string, l httpx.Limit) gin.HandlerFunc {
	return ls.handler(scope, l, func(c *gin.Context) (string, error) {
		uid, err := httpx.SubjectID(c)
		return strconv.FormatUint(uid, 10), err
	})
}

func (ls limits) handler(scope string, l httpx.Limit, key func(*gin.Context) (string, error)) gin.HandlerFunc {
	l.Max *= ls.scale
	return func(c *gin.Context) {
		k, err := key(c)
		if err == nil {
			err = ls.limiter.Allow(c.Request.Context(), scope, k, l)
		}
		if err != nil {
			httpx.Error(c, err)
			return
		}
		c.Next()
	}
}
