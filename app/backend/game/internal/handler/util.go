package handler

import (
	"strconv"
	"time"

	"slotdemo/game/internal/config"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

func pathID(c *gin.Context, name string) (uint64, error) {
	id, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil {
		return 0, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "invalid "+name)
	}
	return id, nil
}

// rangeQuery is an optional RFC 3339 time range: [from, to).
type rangeQuery struct {
	From *time.Time `form:"from" time_format:"2006-01-02T15:04:05Z07:00"`
	To   *time.Time `form:"to" time_format:"2006-01-02T15:04:05Z07:00"`
}

// limits applies rate limits scaled by game.rateLimitMultiplier.
type limits struct {
	limiter *httpx.RateLimiter
	scale   int64
}

func newLimits(cfg *config.Config, l *httpx.RateLimiter) limits {
	return limits{limiter: l, scale: max(cfg.RateLimitMultiplier, 1)}
}

// bySubject limits per player; it must run after httpx.RequireAuth.
func (ls limits) bySubject(scope string, l httpx.Limit) gin.HandlerFunc {
	l.Max *= ls.scale
	return func(c *gin.Context) {
		uid, err := httpx.SubjectID(c)
		if err == nil {
			err = ls.limiter.Allow(c.Request.Context(), scope, strconv.FormatUint(uid, 10), l)
		}
		if err != nil {
			httpx.Error(c, err)
			return
		}
		c.Next()
	}
}

// byIP limits per client IP.
func (ls limits) byIP(scope string, l httpx.Limit) gin.HandlerFunc {
	l.Max *= ls.scale
	return func(c *gin.Context) {
		if err := ls.limiter.Allow(c.Request.Context(), scope, c.ClientIP(), l); err != nil {
			httpx.Error(c, err)
			return
		}
		c.Next()
	}
}
