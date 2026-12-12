package handler

import (
	"strings"

	"slotdemo/game/internal/service/infra"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// requireAuth is httpx.RequireAuth for game's TokenVerifier, which accepts a
// game session token or, until phase 4.6.3, auth's player token. It stores the
// claims with httpx.SetClaims, so httpx.SubjectID and BySubject read them.
func requireAuth(v *infra.TokenVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || raw == "" {
			httpx.Error(c, errorx.UnauthorizedError)
			return
		}
		claims, err := v.Verify(c.Request.Context(), raw)
		if err != nil {
			httpx.Error(c, err)
			return
		}
		httpx.SetClaims(c, claims)
		c.Next()
	}
}
