package handler

import (
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/model/entity"
	"slotdemo/game/internal/service/payments"
	"slotdemo/pkg/frameworks/errorx"
	"slotdemo/pkg/security"
	"slotdemo/pkg/server/httpx"

	"github.com/gin-gonic/gin"
)

var limitCheckout = httpx.Limit{Max: 60, Window: time.Minute}

// mockPayController plays the payment provider: its checkout page, and the
// signed server-to-server callback (notify) the game service verifies.
type mockPayController struct {
	payments *payments.Service
	mock     *payments.MockProvider
	limits   limits
}

func NewMockPayController(cfg *config.Config, p *payments.Service, mock *payments.MockProvider, l *httpx.RateLimiter) *mockPayController {
	return &mockPayController{payments: p, mock: mock, limits: newLimits(cfg, l)}
}

func (ctrl *mockPayController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/api/game/v1/payments/mock", ctrl.limits.byIP("mockpay", limitCheckout))
	g.GET("/checkout/:id", ctrl.checkoutPage)
	g.POST("/checkout/:id", ctrl.checkoutAction)
	g.POST("/notify", ctrl.notify)
}

var checkoutTmpl = template.Must(template.New("checkout").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Mock Pay</title>
<style>
body{font-family:system-ui,sans-serif;background:#0f1226;color:#e8e8f0;display:flex;min-height:100vh;align-items:center;justify-content:center;margin:0}
.card{background:#1b1f3b;border-radius:12px;padding:28px 32px;min-width:300px;box-shadow:0 8px 30px #0008}
h1{font-size:18px;margin:0 0 4px}.note{color:#9aa0c0;font-size:12px;margin-bottom:18px}
dl{display:grid;grid-template-columns:auto 1fr;gap:6px 16px;margin:0 0 20px}dt{color:#9aa0c0}dd{margin:0}
button{border:0;border-radius:8px;padding:10px 18px;font-size:15px;cursor:pointer;margin-right:8px}
.pay{background:#3ddc97;color:#08101f}.fail{background:#ff5d73;color:#fff}.status{font-weight:600}
</style></head><body><div class="card">
<h1>Mock Pay</h1><div class="note">Simulated payment provider. No real money is charged.</div>
<dl><dt>Order</dt><dd>#{{.ID}}</dd><dt>Pack</dt><dd>{{.Pack}}</dd><dt>Amount</dt><dd>TWD {{.Amount}}</dd>
<dt>Credits</dt><dd>{{.Credits}}</dd><dt>Status</dt><dd class="status">{{.Status}}</dd></dl>
{{if .Pending}}<form method="post"><input type="hidden" name="t" value="{{.Token}}">
<button class="pay" name="action" value="pay">Pay</button><button class="fail" name="action" value="fail">Fail</button></form>
{{else}}<p>You can close this window and return to the game.</p>{{end}}
</div></body></html>`))

type checkoutData struct {
	ID, Pack, Status, Token string
	Amount, Credits         int64
	Pending                 bool
}

// order loads the order named in the path after checking the checkout token.
func (ctrl *mockPayController) order(c *gin.Context, token string) (*entity.PaymentOrder, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || !ctrl.mock.ValidCheckoutToken(id, token) {
		c.String(http.StatusForbidden, "invalid checkout link")
		return nil, false
	}
	o, err := ctrl.payments.Order(c.Request.Context(), id)
	if err != nil {
		c.String(http.StatusNotFound, "order not found")
		return nil, false
	}
	return o, true
}

func (ctrl *mockPayController) checkoutPage(c *gin.Context) {
	token := c.Query("t")
	o, ok := ctrl.order(c, token)
	if !ok {
		return
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	_ = checkoutTmpl.Execute(c.Writer, checkoutData{
		ID: strconv.FormatUint(o.ID, 10), Pack: o.PackCode, Status: o.Status, Token: token,
		Amount: o.Amount, Credits: o.Credits / config.CreditCents, Pending: o.Status == entity.OrderPending,
	})
}

// checkoutAction is the provider deciding the payment: it signs a callback and
// delivers it through the same verification path as an external callback.
func (ctrl *mockPayController) checkoutAction(c *gin.Context) {
	o, ok := ctrl.order(c, c.PostForm("t"))
	if !ok {
		return
	}
	action := c.PostForm("action")
	if action != "pay" && action != "fail" {
		c.String(http.StatusBadRequest, "unknown action")
		return
	}
	tradeNo, err := security.RandomToken(12)
	if err != nil {
		httpx.Error(c, err)
		return
	}
	form := ctrl.mock.SignNotify(o.ID, o.Amount, action == "pay", "MOCK"+tradeNo)
	req, _ := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, "/notify", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	n, err := ctrl.mock.ParseNotify(req)
	if err == nil {
		err = ctrl.payments.HandleNotify(c.Request.Context(), n)
	}
	if err != nil {
		httpx.Error(c, err)
		return
	}
	// back to the page, which now shows the final status
	c.Redirect(http.StatusSeeOther, c.Request.URL.Path+"?t="+url.QueryEscape(c.PostForm("t")))
}

// notify is the provider's server-to-server callback.
func (ctrl *mockPayController) notify(c *gin.Context) {
	n, err := ctrl.mock.ParseNotify(c.Request)
	if err == nil {
		err = ctrl.payments.HandleNotify(c.Request.Context(), n)
	}
	if err != nil {
		code := http.StatusBadRequest
		if errorx.GetCode(err) == errorx.ErrorCodeForbidden {
			code = http.StatusForbidden
		}
		c.String(code, "0|"+errorx.GetCode(err))
		return
	}
	c.String(http.StatusOK, ctrl.payments.Provider().AckBody())
}
