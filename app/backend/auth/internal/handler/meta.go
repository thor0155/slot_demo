package handler

import (
	"slotdemo/auth/internal/model"

	"github.com/gin-gonic/gin"
)

func clientMeta(c *gin.Context) model.ClientMeta {
	ua := c.Request.UserAgent()
	if len(ua) > 255 {
		ua = ua[:255]
	}
	return model.ClientMeta{IP: c.ClientIP(), UserAgent: ua}
}
