// Package mockgw is the mock payment provider's own side: the trades it
// records when a player pays or fails on its checkout page, the signed
// callback it sends, and the order query it answers. A real provider runs
// this on its servers; here it shares the payment service (and payment_db,
// table mock_trades) only because the provider is simulated. The merchant
// side, which payment uses, is orders.MockProvider.
//
// Both directions are signed with the merchant secret: HMAC-SHA256 over the
// parameters sorted by key ("k1=v1&k2=v2", sig excluded), as real providers do.
package mockgw

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"slotdemo/payment/internal/config"
	"slotdemo/payment/internal/model/entity"

	"github.com/cockroachdb/errors"
	"github.com/google/wire"
	"github.com/thor0155/go-framework/db"
	"github.com/thor0155/go-framework/security"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ProvideSet = wire.NewSet(NewGateway)

// Query answers: the order's trade, or none when the player never paid nor
// failed it on the checkout page.
const (
	StatusPaid   = entity.TradePaid
	StatusFailed = entity.TradeFailed
	StatusNone   = "none"
)

// Sign is the signature of v (its "sig" left out).
func Sign(secret []byte, v url.Values) string {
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
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(strings.Join(pairs, "&")))
	return hex.EncodeToString(h.Sum(nil))
}

// Verify reports whether v carries its right signature.
func Verify(secret []byte, v url.Values) bool {
	return hmac.Equal([]byte(v.Get("sig")), []byte(Sign(secret, v)))
}

// ErrClosed is a decision after the order's payment window.
var ErrClosed = errors.New("payment window closed")

// Gateway is the simulated provider.
type Gateway struct {
	secret []byte
	mysql  db.MysqlDB
	// window is how long an order can be paid at the provider: the order
	// TTL, so once payment has asked about an order past its TTL and been
	// told none, the player can no longer pay it (see orders.ExpireDue).
	window time.Duration
}

func NewGateway(cfg *config.Config, mysql db.MysqlDB) (*Gateway, error) {
	s, err := security.ReadSecretFile(cfg.MockSecretFile)
	if err != nil {
		return nil, err
	}
	return &Gateway{secret: []byte(s), mysql: mysql, window: cfg.OrderTTL}, nil
}

func (g *Gateway) db(ctx context.Context) *gorm.DB { return g.mysql.Session().WithContext(ctx) }

// Open reports whether the order can still be paid or failed at the
// provider: it is pending and inside the payment window.
func (g *Gateway) Open(o *entity.PaymentOrder) bool {
	return o.Status == entity.OrderPending && time.Since(o.CreatedAt) < g.window
}

// Decide records the player paying (or failing) the order on the checkout
// page. The first decision stands: a second click gets the first trade.
// Without one, a decision after the payment window is ErrClosed.
func (g *Gateway) Decide(ctx context.Context, o *entity.PaymentOrder, pay bool) (*entity.MockTrade, error) {
	if t, err := g.trade(ctx, o.ID); err != nil || t != nil {
		return t, err
	}
	if time.Since(o.CreatedAt) >= g.window {
		return nil, ErrClosed
	}
	no, err := security.RandomToken(12)
	if err != nil {
		return nil, err
	}
	t := &entity.MockTrade{OrderID: o.ID, TradeNo: "MOCK" + no, Amount: o.Amount, Status: StatusFailed, CreatedAt: time.Now()}
	if pay {
		t.Status = StatusPaid
	}
	if err := g.db(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(t).Error; err != nil {
		return nil, errors.WithStack(err)
	}
	return g.trade(ctx, o.ID)
}

func (g *Gateway) trade(ctx context.Context, orderID uint64) (*entity.MockTrade, error) {
	var t entity.MockTrade
	err := g.db(ctx).Where("order_id = ?", orderID).Take(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &t, errors.WithStack(err)
}

// Notify is the signed callback the provider sends for a trade.
func (g *Gateway) Notify(t *entity.MockTrade) url.Values {
	status := "fail"
	if t.Status == StatusPaid {
		status = "success"
	}
	v := url.Values{
		"order_id": {strconv.FormatUint(t.OrderID, 10)},
		"amount":   {strconv.FormatInt(t.Amount, 10)},
		"status":   {status},
		"trade_no": {t.TradeNo},
	}
	v.Set("sig", Sign(g.secret, v))
	return v
}

// ErrBadQuery is a query that is unsigned or malformed.
var ErrBadQuery = errors.New("bad query")

// Query answers a signed order query (order_id, nonce) with the order's
// trade, signed, echoing the nonce so that an old answer cannot be replayed.
func (g *Gateway) Query(ctx context.Context, q url.Values) (url.Values, error) {
	id, err := strconv.ParseUint(q.Get("order_id"), 10, 64)
	if !Verify(g.secret, q) || err != nil || q.Get("nonce") == "" {
		return nil, ErrBadQuery
	}
	t, err := g.trade(ctx, id)
	if err != nil {
		return nil, err
	}
	v := url.Values{"order_id": {q.Get("order_id")}, "nonce": {q.Get("nonce")}, "status": {StatusNone},
		"amount": {"0"}, "trade_no": {""}}
	if t != nil {
		v.Set("status", t.Status)
		v.Set("amount", strconv.FormatInt(t.Amount, 10))
		v.Set("trade_no", t.TradeNo)
	}
	v.Set("sig", Sign(g.secret, v))
	return v, nil
}
