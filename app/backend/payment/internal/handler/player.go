package handler

import (
	"net/http"
	"time"

	"slotdemo/payment/internal/service/orders"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/authx"
	"github.com/thor0155/go-framework/httpx"
)

var limitCreateOrder = httpx.Limit{Max: 10, Window: time.Minute}

// playerController serves /api/payment/v1 to logged-in players.
type playerController struct {
	verifier *authx.Verifier
	orders   *orders.Service
	limiter  *httpx.RateLimiter
}

func NewPlayerController(v *authx.Verifier, o *orders.Service, l *httpx.RateLimiter) *playerController {
	return &playerController{verifier: v, orders: o, limiter: l}
}

func (ctrl *playerController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/api/payment/v1", httpx.RequireAuth(ctrl.verifier))
	g.GET("/packs", httpx.Handle(ctrl.packs))
	g.POST("/orders", ctrl.limiter.BySubject("order", limitCreateOrder), httpx.Handle(ctrl.createOrder))
	g.GET("/orders", httpx.Handle(ctrl.listOrders))
	g.GET("/orders/:id", httpx.Handle(ctrl.getOrder))
	g.GET("/limits", httpx.Handle(ctrl.limits))
	g.PATCH("/limits", httpx.Handle(ctrl.setLimits))
}

func (ctrl *playerController) limits(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	v, err := ctrl.orders.Limits(c.Request.Context(), uid)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

func (ctrl *playerController) setLimits(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	// a patch: {daily, weekly, monthly}, each a limit or null for none; a
	// period left out keeps its limit and its pending raise
	var req orders.LimitsInput
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	v, err := ctrl.orders.SetLimits(c.Request.Context(), uid, req)
	if err != nil {
		return err
	}
	httpx.OK(c, v)
	return nil
}

func (ctrl *playerController) packs(c *gin.Context) error {
	httpx.OK(c, ctrl.orders.Packs())
	return nil
}

type createOrderReq struct {
	Pack string `json:"pack" binding:"required,max=32"`
}

func (ctrl *playerController) createOrder(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var req createOrderReq
	if err := httpx.Bind(c, &req); err != nil {
		return err
	}
	o, err := ctrl.orders.Create(c.Request.Context(), uid, req.Pack)
	if err != nil {
		return err
	}
	httpx.Status(c, http.StatusCreated, o)
	return nil
}

func (ctrl *playerController) listOrders(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	var q httpx.PageQuery
	if err := httpx.BindQuery(c, &q); err != nil {
		return err
	}
	q.Normalize()
	list, total, err := ctrl.orders.List(c.Request.Context(), uid, q.Offset(), q.Size)
	if err != nil {
		return err
	}
	httpx.List(c, list, httpx.Page{Page: q.Page, Size: q.Size, Total: total})
	return nil
}

func (ctrl *playerController) getOrder(c *gin.Context) error {
	uid, err := httpx.SubjectID(c)
	if err != nil {
		return err
	}
	id, err := httpx.PathUint64(c, "id")
	if err != nil {
		return err
	}
	o, err := ctrl.orders.Get(c.Request.Context(), id, uid)
	if err != nil {
		return err
	}
	httpx.OK(c, o)
	return nil
}
