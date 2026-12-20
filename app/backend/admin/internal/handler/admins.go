package handler

import (
	"net/http"
	"strconv"
	"time"

	"slotdemo/admin/internal/dao/auditd"
	"slotdemo/admin/internal/service/admins"
	"slotdemo/admin/internal/service/audit"
	"slotdemo/admin/internal/service/rbac"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// adminsController is the super admin's: admin accounts and the audit log.
type adminsController struct {
	auth   *authenticated
	admins *admins.Service
	audit  *audit.Service
}

func NewAdminsController(auth *authenticated, a *admins.Service, au *audit.Service) *adminsController {
	return &adminsController{auth: auth, admins: a, audit: au}
}

func (ctrl *adminsController) Register(rg *gin.RouterGroup) {
	g := rg.Group(Prefix, ctrl.auth.handlers()...)
	m := g.Group("/admins", rbac.Require(rbac.PermAdminsManage))
	m.GET("", httpx.Handle(ctrl.list))
	m.POST("", ctrl.auth.stepUp, httpx.Handle(ctrl.create))
	m.PUT("/:id", ctrl.auth.stepUp, httpx.Handle(ctrl.update))
	m.POST("/:id/totp/reset", ctrl.auth.stepUp, httpx.Handle(ctrl.resetTOTP))
	g.GET("/roles", httpx.Handle(ctrl.roles))
	g.GET("/audit-logs", rbac.Require(rbac.PermAuditView), httpx.Handle(ctrl.auditLogs))
}

func (ctrl *adminsController) list(c *gin.Context) error {
	var q httpx.PageQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.admins.List(c.Request.Context(), q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

type createReq struct {
	Email    string `json:"email" binding:"required,max=254"`
	Name     string `json:"name" binding:"required,max=64"`
	Role     string `json:"role" binding:"required,max=16"`
	Password string `json:"password" binding:"required,max=128"`
	Reason   string `json:"reason" binding:"max=255"`
}

func (ctrl *adminsController) create(c *gin.Context) error {
	var req createReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	v, err := ctrl.admins.Create(c.Request.Context(), actor(c), admins.CreateInput{
		Email: req.Email, Name: req.Name, Role: req.Role, Password: req.Password, Reason: req.Reason})
	if err != nil {
		return err
	}
	httpx.Status(c, http.StatusCreated, v)
	return nil
}

type updateReq struct {
	Name   *string `json:"name" binding:"omitempty,max=64"`
	Role   *string `json:"role" binding:"omitempty,max=16"`
	Status *string `json:"status" binding:"omitempty,max=16"`
	Reason string  `json:"reason" binding:"max=255"`
}

func (ctrl *adminsController) update(c *gin.Context) error {
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	var req updateReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	v, err := ctrl.admins.Update(c.Request.Context(), actor(c), id,
		admins.UpdateInput{Name: req.Name, Role: req.Role, Status: req.Status, Reason: req.Reason})
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

type reasonReq struct {
	Reason string `json:"reason" binding:"required,max=255"`
}

func (ctrl *adminsController) resetTOTP(c *gin.Context) error {
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	var req reasonReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	v, err := ctrl.admins.ResetTOTP(c.Request.Context(), actor(c), id, req.Reason)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

type roleView struct {
	Role        string            `json:"role"`
	Permissions []rbac.Permission `json:"permissions"`
}

// roles lists the roles and their permissions (for the admins page).
func (ctrl *adminsController) roles(c *gin.Context) error {
	out := make([]roleView, 0, len(rbac.Roles))
	for _, r := range rbac.Roles {
		p := rbac.Permissions(r)
		if p == nil {
			p = []rbac.Permission{}
		}
		out = append(out, roleView{Role: r, Permissions: p})
	}
	httpx.OK(c, out)
	return nil
}

type auditQuery struct {
	httpx.PageQuery
	AdminID    string `form:"admin_id" binding:"omitempty,numeric,max=20"`
	Action     string `form:"action" binding:"max=64"`
	TargetType string `form:"target_type" binding:"max=32"`
	TargetID   string `form:"target_id" binding:"max=64"`
	From       string `form:"from" binding:"max=40"`
	To         string `form:"to" binding:"max=40"`
}

func parseTime(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "from and to are RFC 3339 times")
	}
	return &t, nil
}

func (ctrl *adminsController) auditLogs(c *gin.Context) error {
	var q auditQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	f := auditd.Filter{Action: q.Action, TargetType: q.TargetType, TargetID: q.TargetID}
	if q.AdminID != "" {
		f.AdminID, _ = strconv.ParseUint(q.AdminID, 10, 64)
	}
	var err error
	if f.From, err = parseTime(q.From); err != nil {
		return err
	}
	if f.To, err = parseTime(q.To); err != nil {
		return err
	}
	list, total, err := ctrl.audit.List(c.Request.Context(), f, q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}
