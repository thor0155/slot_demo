package handler

import (
	"strconv"
	"strings"

	"slotdemo/auth/internal/dao/userd"
	"slotdemo/auth/internal/service/infra"
	"slotdemo/auth/internal/service/members"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// internalController serves /internal/v1 for the admin service. The gateway
// never routes /internal; the shared token is a second line of defence.
type internalController struct {
	members *members.Service
	token   infra.InternalToken
}

func NewInternalController(m *members.Service, token infra.InternalToken) *internalController {
	return &internalController{members: m, token: token}
}

func (ctrl *internalController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/internal/v1", httpx.RequireInternalToken(string(ctrl.token)))
	g.GET("/users", httpx.Handle(ctrl.list))
	g.GET("/users/:id", httpx.Handle(ctrl.get))
	g.PUT("/users/:id/status", httpx.Handle(ctrl.setStatus))
}

type listUsersReq struct {
	httpx.PageQuery
	Keyword string `form:"keyword" binding:"max=254"`
	Status  string `form:"status" binding:"omitempty,oneof=pending active banned"`
	// IDs is a comma-separated list of up to 100 user IDs (admin's online
	// players page reads one page of them at once).
	IDs string `form:"ids" binding:"max=2100"`
}

const maxListIDs = 100

// parseIDs reads a comma-separated list of IDs.
func parseIDs(s string) ([]uint64, error) {
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	if len(parts) > maxListIDs {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "ids: at most 100")
	}
	ids := make([]uint64, 0, len(parts))
	for _, p := range parts {
		id, err := strconv.ParseUint(strings.TrimSpace(p), 10, 64)
		if err != nil || id == 0 {
			return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "ids: comma-separated user IDs")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func (ctrl *internalController) list(c *gin.Context) error {
	var req listUsersReq
	if err := httpx.BindQuery(c, &req); err != nil {
		return err
	}
	req.Normalize()
	ids, err := parseIDs(req.IDs)
	if err != nil {
		return err
	}
	users, total, err := ctrl.members.List(c.Request.Context(), userd.ListFilter{
		Keyword: req.Keyword, Status: req.Status, IDs: ids, Offset: req.Offset(), Limit: req.Size,
	})
	if err != nil {
		return err
	}
	httpx.List(c, users, httpx.Page{Page: req.Page, Size: req.Size, Total: total})
	return nil
}

func (ctrl *internalController) get(c *gin.Context) error {
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	d, err := ctrl.members.Get(c.Request.Context(), id)
	if err != nil {
		return err
	}
	httpx.OK(c, d)
	return nil
}

type setStatusReq struct {
	Status string `json:"status" binding:"required,oneof=active banned"`
}

func (ctrl *internalController) setStatus(c *gin.Context) error {
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	var req setStatusReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	v, err := ctrl.members.SetStatus(c.Request.Context(), id, req.Status)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}
