package handler

import (
	"slotdemo/admin/internal/service/monitor"
	"slotdemo/admin/internal/service/rbac"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

// dashboardController serves the live dashboard's figures and feeds, which
// the dashboard reads when it opens; the WebSocket keeps them current.
type dashboardController struct {
	auth    *authenticated
	monitor *monitor.Service
}

func NewDashboardController(auth *authenticated, m *monitor.Service) *dashboardController {
	return &dashboardController{auth: auth, monitor: m}
}

func (ctrl *dashboardController) Register(rg *gin.RouterGroup) {
	g := rg.Group(Prefix, ctrl.auth.handlers()...)
	view := rbac.Require(rbac.PermMembersView)
	g.GET("/dashboard/summary", view, httpx.Handle(ctrl.summary))
	g.GET("/dashboard/feed", view, httpx.Handle(ctrl.feed))
}

func (ctrl *dashboardController) summary(c *gin.Context) error {
	d, err := ctrl.monitor.Dashboard(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, d)
	return nil
}

func (ctrl *dashboardController) feed(c *gin.Context) error {
	f, err := ctrl.monitor.Feed(c.Request.Context())
	if err != nil {
		return err
	}
	httpx.OK(c, f)
	return nil
}
