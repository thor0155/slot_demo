package handler

import (
	"strings"

	"slotdemo/game/internal/service/infra"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// claimsKey holds the verified claims of a request.
const claimsKey = "game.claims"

// requireAuth is httpx.RequireAuth for game's TokenVerifier, which accepts a
// game session token or, until phase 4.6.3, auth's player token.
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
		c.Set(claimsKey, claims)
		c.Next()
	}
}

// subjectID returns the player ID set by requireAuth.
func subjectID(c *gin.Context) (uint64, error) {
	v, _ := c.Get(claimsKey)
	claims, _ := v.(*authx.Claims)
	if claims == nil {
		return 0, errorx.UnauthorizedError
	}
	id, err := claims.SubjectID()
	if err != nil {
		return 0, errorx.InvalidTokenError
	}
	return id, nil
}
