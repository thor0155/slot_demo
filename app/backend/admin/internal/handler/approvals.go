package handler

import (
	"slotdemo/admin/internal/service/approvals"
	"slotdemo/admin/internal/service/rbac"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

// approvalsController serves the wallet adjustment requests that wait for a
// second admin (package approvals): to the admins who adjust wallets.
type approvalsController struct {
	auth      *authenticated
	approvals *approvals.Service
}

func NewApprovalsController(auth *authenticated, ap *approvals.Service) *approvalsController {
	return &approvalsController{auth: auth, approvals: ap}
}

func (ctrl *approvalsController) Register(rg *gin.RouterGroup) {
	g := rg.Group(Prefix, ctrl.auth.handlers()...)
	adjusters := rbac.RequireAny(rbac.PermWalletAdjust, rbac.PermWalletBonus)
	g.GET("/approvals", adjusters, httpx.Handle(ctrl.list))
	// approving moves money: step-up, as adjusting does
	g.POST("/approvals/:id/approve", adjusters, ctrl.auth.stepUp, httpx.Handle(ctrl.approve))
	g.POST("/approvals/:id/reject", adjusters, httpx.Handle(ctrl.reject))
}

type approvalsQuery struct {
	httpx.PageQuery
	Status string `form:"status" binding:"omitempty,oneof=pending approved rejected expired all"`
}

func (ctrl *approvalsController) list(c *gin.Context) error {
	var q approvalsQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	status := q.Status
	if status == "" {
		status = "pending"
	}
	if status == "all" {
		status = ""
	}
	list, total, err := ctrl.approvals.List(c.Request.Context(), status, q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

func (ctrl *approvalsController) approve(c *gin.Context) error {
	id, err := idParam(c)
	if err != nil {
		return err
	}
	r, err := ctrl.approvals.Approve(c.Request.Context(), actor(c), id)
	if err != nil {
		return err
	}
	httpx.OK(c, r)
	return nil
}

type rejectReq struct {
	Reason string `json:"reason" binding:"required,max=255"`
}

func (ctrl *approvalsController) reject(c *gin.Context) error {
	id, err := idParam(c)
	if err != nil {
		return err
	}
	var req rejectReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	r, err := ctrl.approvals.Reject(c.Request.Context(), actor(c), id, req.Reason)
	if err != nil {
		return err
	}
	httpx.OK(c, r)
	return nil
}
