package handler

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/payment/internal/service/mockgw"
	"slotdemo/payment/internal/service/orders"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/httpx"
)

var limitCheckout = httpx.Limit{Max: 60, Window: time.Minute}

// mockPayController plays the payment provider: its checkout page and its
// order query (mockgw), and the endpoint its signed server-to-server
// callback (notify) reaches, which payment verifies and confirms by a query.
type mockPayController struct {
	orders  *orders.Service
	mock    *orders.MockProvider
	gw      *mockgw.Gateway
	limiter *httpx.RateLimiter
}

func NewMockPayController(p *orders.Service, mock *orders.MockProvider, gw *mockgw.Gateway, l *httpx.RateLimiter) *mockPayController {
	return &mockPayController{orders: p, mock: mock, gw: gw, limiter: l}
}

func (ctrl *mockPayController) Register(rg *gin.RouterGroup) {
	g := rg.Group("/api/payment/v1/mock", ctrl.limiter.ByIP("mockpay", limitCheckout))
	g.GET("/checkout/:id", ctrl.checkoutPage)
	g.POST("/checkout/:id", ctrl.checkoutAction)
	g.POST("/notify", ctrl.notify)
	// server to server and signed, like notify, but asked by payment itself
	// (for every callback, and by reconciliation): not under the browsers'
	// limit
	rg.POST(orders.MockQueryPath, ctrl.query)
	rg.POST(orders.MockStatementPath, ctrl.statement)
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
.odd{background:#3a3f6b;color:#e8e8f0;font-size:13px;margin-top:10px}.odds{border-top:1px solid #2c3160;margin-top:16px;padding-top:6px}
</style></head><body><div class="card">
<h1>Mock Pay</h1><div class="note">Simulated payment provider. No real money is charged.</div>
<dl><dt>Order</dt><dd>#{{.ID}}</dd><dt>Pack</dt><dd>{{.Pack}}</dd><dt>Amount</dt><dd>TWD {{.Amount}}</dd>
<dt>Credits</dt><dd>{{.Credits}}</dd><dt>Status</dt><dd class="status">{{.Status}}</dd>
{{if .Trade}}<dt>Provider</dt><dd>{{.Trade}}</dd>{{end}}</dl>
{{if .Pending}}<form method="post"><input type="hidden" name="t" value="{{.Token}}">
<button class="pay" name="action" value="pay">Pay</button><button class="fail" name="action" value="fail">Fail</button>
<div class="odds"><div class="note">Mismatches for reconciliation to find:</div>
<button class="odd" name="action" value="pay_lost">Pay, lose the callback</button>
<button class="odd" name="action" value="pay_wrong">Pay a wrong amount</button></div></form>
{{else}}<p>You can close this window and return to the game.</p>{{end}}
</div></body></html>`))

type checkoutData struct {
	ID, Pack, Status, Token, Trade string
	Amount, Credits                int64
	Pending                        bool
}

// checkout actions: the two odd ones make mismatches on purpose
// (docs/12-accounting.md#reconciliation). pay_lost charges but sends no
// callback; pay_wrong charges 1 more than the price, and its callback is
// rejected.
var checkoutActions = map[string]bool{"pay": true, "fail": true, "pay_lost": true, "pay_wrong": true}

// order loads the order named in the path after checking the checkout token.
func (ctrl *mockPayController) order(c *gin.Context, token string) (*entity.PaymentOrder, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || !ctrl.mock.ValidCheckoutToken(id, token) {
		c.String(http.StatusForbidden, "invalid checkout link")
		return nil, false
	}
	o, err := ctrl.orders.Order(c.Request.Context(), id)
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
	t, err := ctrl.gw.Trade(c.Request.Context(), o.ID)
	if err != nil {
		c.String(http.StatusInternalServerError, "error")
		return
	}
	d := checkoutData{
		ID: strconv.FormatUint(o.ID, 10), Pack: o.PackCode, Status: o.Status, Token: token,
		Amount: o.Amount, Credits: o.Credits / config.CreditCents, Pending: t == nil && ctrl.gw.Open(o),
	}
	if t != nil {
		d.Trade = t.Status + ", TWD " + strconv.FormatInt(t.Amount, 10)
	}
	c.Header("Content-Type", "text/html; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	_ = checkoutTmpl.Execute(c.Writer, d)
}

// checkoutAction is the provider deciding the payment: it records the trade,
// then signs a callback and delivers it through the same path as an
// external one (verified, then confirmed by a query).
func (ctrl *mockPayController) checkoutAction(c *gin.Context) {
	o, ok := ctrl.order(c, c.PostForm("t"))
	if !ok {
		return
	}
	action := c.PostForm("action")
	if !checkoutActions[action] {
		c.String(http.StatusBadRequest, "unknown action")
		return
	}
	back := c.Request.URL.Path + "?t=" + url.QueryEscape(c.PostForm("t"))
	if !ctrl.gw.Open(o) {
		// a stale page: the order is settled, expired or past its window
		c.Redirect(http.StatusSeeOther, back)
		return
	}
	amount := o.Amount
	if action == "pay_wrong" {
		amount++
	}
	trade, err := ctrl.gw.Decide(c.Request.Context(), o, action != "fail", amount)
	if errors.Is(err, mockgw.ErrClosed) {
		c.Redirect(http.StatusSeeOther, back)
		return
	}
	if err != nil {
		httpx.Error(c, err)
		return
	}
	if action == "pay_lost" && trade.Amount == o.Amount {
		// charged, but the callback never arrives
		c.Redirect(http.StatusSeeOther, back)
		return
	}
	form := ctrl.gw.Notify(trade)
	req, _ := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, "/notify", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	n, err := ctrl.mock.ParseNotify(req)
	if err == nil {
		err = ctrl.orders.HandleNotify(c.Request.Context(), n)
	}
	if err != nil && trade.Amount == o.Amount {
		httpx.Error(c, err)
		return
	}
	// back to the page, which now shows the final status (a callback for a
	// wrong amount is rejected: the order stays pending)
	c.Redirect(http.StatusSeeOther, back)
}

// notify is the provider's server-to-server callback.
func (ctrl *mockPayController) notify(c *gin.Context) {
	n, err := ctrl.mock.ParseNotify(c.Request)
	if err == nil {
		err = ctrl.orders.HandleNotify(c.Request.Context(), n)
	}
	if err != nil {
		// 4xx: the callback itself is wrong; 5xx: our fault, so a real
		// provider retries it later.
		status, code := httpx.StatusOf(c, err)
		c.String(status, "0|"+code)
		return
	}
	c.String(http.StatusOK, ctrl.orders.Provider().AckBody())
}

// query is the provider answering an order query, signed.
func (ctrl *mockPayController) query(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusBadRequest, "bad form")
		return
	}
	v, err := ctrl.gw.Query(c.Request.Context(), c.Request.PostForm)
	if errors.Is(err, mockgw.ErrBadQuery) {
		c.String(http.StatusForbidden, "bad query")
		return
	}
	if err != nil {
		c.String(http.StatusInternalServerError, "error")
		return
	}
	c.Data(http.StatusOK, "application/x-www-form-urlencoded", []byte(v.Encode()))
}

// statement is the provider answering a statement request, signed.
func (ctrl *mockPayController) statement(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		c.String(http.StatusBadRequest, "bad form")
		return
	}
	body, sig, err := ctrl.gw.Statement(c.Request.Context(), c.Request.PostForm)
	if errors.Is(err, mockgw.ErrBadQuery) {
		c.String(http.StatusForbidden, "bad query")
		return
	}
	if err != nil {
		c.String(http.StatusInternalServerError, "error")
		return
	}
	c.Header(orders.MockStatementSigHeader, sig)
	c.Data(http.StatusOK, "application/json", body)
}
