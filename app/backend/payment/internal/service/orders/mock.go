package orders

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/model/entity"
	"slotdemo/payment/internal/service/mockgw"

	"github.com/cockroachdb/errors"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/security"
)

// MockName is the provider name stored on orders.
const MockName = "mock"

// MockProvider is the merchant side of the mock payment provider: the pay
// URL, the callbacks it verifies and the order query it sends. The provider
// itself (checkout page, trades, query answers) is simulated by mockgw and
// reached over HTTP at MockAPIURL, as a real provider would be.
type MockProvider struct {
	secret  []byte
	baseURL string
	apiURL  string
	client  *http.Client
}

func NewMockProvider(cfg *config.Config) (*MockProvider, error) {
	s, err := security.ReadSecretFile(cfg.MockSecretFile)
	if err != nil {
		return nil, err
	}
	return &MockProvider{secret: []byte(s), baseURL: strings.TrimRight(cfg.PublicBaseURL, "/"),
		apiURL: strings.TrimRight(cfg.MockAPIURL, "/"), client: &http.Client{Timeout: cfg.QueryTimeout}}, nil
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
	return p.baseURL + "/api/payment/v1/mock/checkout/" + strconv.FormatUint(o.ID, 10) + "?t=" + p.CheckoutToken(o.ID), nil
}

func (p *MockProvider) ParseNotify(r *http.Request) (*Notify, error) {
	if err := r.ParseForm(); err != nil {
		return nil, errorx.Errorf(errorx.ErrorCodeInvalidRequest, "bad form")
	}
	v := r.PostForm
	if !mockgw.Verify(p.secret, v) {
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

// Query asks the mock provider, over its API, for the order's trade. The
// answer must be signed and echo the order and a fresh nonce.
func (p *MockProvider) Query(ctx context.Context, o *entity.PaymentOrder) (*Trade, error) {
	nonce, err := security.RandomToken(12)
	if err != nil {
		return nil, err
	}
	id := strconv.FormatUint(o.ID, 10)
	q := url.Values{"order_id": {id}, "nonce": {nonce}}
	q.Set("sig", mockgw.Sign(p.secret, q))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.apiURL+MockQueryPath, strings.NewReader(q.Encode()))
	if err != nil {
		return nil, errors.WithStack(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := p.client.Do(req)
	if err != nil {
		return nil, errors.Wrap(err, "query mock provider")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4096))
	if err != nil {
		return nil, errors.Wrap(err, "query mock provider")
	}
	if res.StatusCode != http.StatusOK {
		return nil, errors.Newf("query mock provider: %d %s", res.StatusCode, body)
	}
	v, err := url.ParseQuery(string(body))
	if err != nil || !mockgw.Verify(p.secret, v) || v.Get("order_id") != id || v.Get("nonce") != nonce {
		return nil, errors.New("query mock provider: unsigned or foreign answer")
	}
	amount, err := strconv.ParseInt(v.Get("amount"), 10, 64)
	status := v.Get("status")
	if err != nil || (status != TradePaid && status != TradeFailed && status != TradeNone) {
		return nil, errors.New("query mock provider: bad answer fields")
	}
	return &Trade{Status: status, Amount: amount, TradeNo: v.Get("trade_no")}, nil
}

// MockQueryPath is the mock provider's order query, under MockAPIURL.
const MockQueryPath = "/api/payment/v1/mock/query"
