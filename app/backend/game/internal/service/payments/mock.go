package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/model/entity"

	"github.com/thor0155/frameworks/errorx"
	"github.com/thor0155/frameworks/security"
)

// MockName is the provider name stored on orders.
const MockName = "mock"

// MockProvider simulates a payment provider. Its checkout page is served by
// the game service itself; the "provider server" signs callbacks with
// HMAC-SHA256 over the parameters sorted by key, like real providers do.
type MockProvider struct {
	secret  []byte
	baseURL string
}

func NewMockProvider(cfg *config.Config) (*MockProvider, error) {
	s, err := security.ReadSecretFile(cfg.Payment.MockSecretFile)
	if err != nil {
		return nil, err
	}
	return &MockProvider{secret: []byte(s), baseURL: strings.TrimRight(cfg.Payment.PublicBaseURL, "/")}, nil
}

func (p *MockProvider) Name() string    { return MockName }
func (p *MockProvider) AckBody() string { return "1|OK" }

func (p *MockProvider) mac(parts ...string) string {
	h := hmac.New(sha256.New, p.secret)
	h.Write([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(h.Sum(nil))
}

// CheckoutToken authorises opening and acting on the checkout page of one
// order, so order IDs cannot be guessed to pay or fail other orders.
func (p *MockProvider) CheckoutToken(orderID uint64) string {
	return p.mac("checkout", strconv.FormatUint(orderID, 10))
}

func (p *MockProvider) ValidCheckoutToken(orderID uint64, token string) bool {
	return hmac.Equal([]byte(token), []byte(p.CheckoutToken(orderID)))
}

func (p *MockProvider) CreatePayment(_ context.Context, o *entity.PaymentOrder) (string, error) {
	return p.baseURL + "/api/game/v1/payments/mock/checkout/" + strconv.FormatUint(o.ID, 10) + "?t=" + p.CheckoutToken(o.ID), nil
}

// SignNotify returns the signed callback parameters the mock provider sends.
func (p *MockProvider) SignNotify(orderID uint64, amount int64, success bool, tradeNo string) url.Values {
	status := "fail"
	if success {
		status = "success"
	}
	v := url.Values{
		"order_id": {strconv.FormatUint(orderID, 10)},
		"amount":   {strconv.FormatInt(amount, 10)},
		"status":   {status},
		"trade_no": {tradeNo},
	}
	v.Set("sig", p.sign(v))
	return v
}

// sign: HMAC-SHA256 of "k1=v1&k2=v2..." (keys sorted, sig excluded).
func (p *MockProvider) sign(v url.Values) string {
	keys := make([]string, 0, len(v))
	for k := range v {
		if k != "sig" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	pairs := make([]string, len(keys))
	for i, k := range keys {
		pairs[i] = k + "=" + v.Get(k)
	}
	h := hmac.New(sha256.New, p.secret)
	h.Write([]byte(strings.Join(pairs, "&")))
	return hex.EncodeToString(h.Sum(nil))
}

func (p *MockProvider) ParseNotify(r *http.Request) (*Notify, error) {
	if err := r.ParseForm(); err != nil {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bad form")
	}
	v := r.PostForm
	if !hmac.Equal([]byte(v.Get("sig")), []byte(p.sign(v))) {
		return nil, errorx.Errorf(errorx.ErrorCodeForbidden, "bad signature")
	}
	id, err1 := strconv.ParseUint(v.Get("order_id"), 10, 64)
	amount, err2 := strconv.ParseInt(v.Get("amount"), 10, 64)
	status := v.Get("status")
	if err1 != nil || err2 != nil || (status != "success" && status != "fail") {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bad notify fields")
	}
	return &Notify{OrderID: id, Amount: amount, Success: status == "success", TradeNo: v.Get("trade_no")}, nil
}
