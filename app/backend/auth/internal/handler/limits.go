package handler

import (
	"time"

	"github.com/thor0155/go-framework/httpx"
)

// Rate limits (see docs/01-auth-service.md). The limiter scales them by
// auth.rateLimitMultiplier (service/infra).
var (
	// per client IP
	limitRegister = httpx.Limit{Max: 10, Window: time.Hour}
	limitLogin    = httpx.Limit{Max: 20, Window: time.Minute}
	limitVerify   = httpx.Limit{Max: 30, Window: time.Minute}
	limitRefresh  = httpx.Limit{Max: 60, Window: time.Minute}
	// per signed-in player: password change and TOTP setup/enable/disable
	limitSensitive = httpx.Limit{Max: 10, Window: time.Minute}
)
