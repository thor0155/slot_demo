// Package health provides the Kubernetes probe endpoints every service exposes.
package health

import (
	"net/http"

	"slotdemo/pkg/frameworks/obj"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type Controller struct {
	logger  *zap.Logger
	manager *obj.Manager
}

func NewController(logger *zap.Logger, m *obj.Manager) *Controller {
	return &Controller{logger: logger.Named("health"), manager: m}
}

func (c *Controller) Register(rg *gin.RouterGroup) {
	rg.GET("/healthz", c.healthz)
	rg.GET("/readyz", c.readyz)
	rg.GET("/livez", c.livez)
}

func (*Controller) healthz(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (*Controller) readyz(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, gin.H{"status": "ready"})
}

func (*Controller) livez(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, gin.H{"status": "alive"})
}
