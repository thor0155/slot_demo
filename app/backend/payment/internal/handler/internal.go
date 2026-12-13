package handler

import (
	"time"

	"slotdemo/payment/internal/dao/orderd"
	"slotdemo/payment/internal/service/infra"
	"slotdemo/payment/internal/service/orders"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

// internalController serves /internal/v1 for the admin service. The gateway
// never routes /internal; the shared token is a second line of defence.
type internalController struct {
	orders *orders.Service
	token  infra.InternalToken
}

func NewInternalController(o *orders.Service, token infra.InternalToken) *internalController {
	return &internalController{orders: o, token: token}
}

func (ctrl *internalController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/internal/v1", httpx.RequireInternalToken(string(ctrl.token)))
	g.GET("/orders", httpx.Handle(ctrl.listOrders))
}

// ordersQuery filters every player's orders; from/to is an RFC 3339 range
// [from, to) on the creation time.
type ordersQuery struct {
	httpx.PageQuery
	ID     uint64     `form:"id"`
	UserID uint64     `form:"user_id"`
	Status string     `form:"status" binding:"omitempty,oneof=pending paid credited failed expired"`
	From   *time.Time `form:"from" time_format:"2006-01-02T15:04:05Z07:00"`
	To     *time.Time `form:"to" time_format:"2006-01-02T15:04:05Z07:00"`
}

func (ctrl *internalController) listOrders(c *gin.Context) error {
	var q ordersQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.orders.Search(c.Request.Context(), orderd.Filter{
		ID: q.ID, UserID: q.UserID, Status: q.Status, From: q.From, To: q.To, Offset: q.Offset(), Limit: q.Size})
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}
