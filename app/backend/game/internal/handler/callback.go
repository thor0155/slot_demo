package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"time"

	"slotdemo/game/internal/config"
	"slotdemo/game/internal/service/balancecb"
	"slotdemo/game/internal/service/infra"
	"slotdemo/pkg/providerapi"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// CallbackPath is where platform sends game its balance callbacks: the
// callback URL onboarding gives provider slotdemo.
const CallbackPath = "/callbacks/v1/balance"

// callbackController takes platform's callbacks to game as a provider. Each
// is signed with game's provider code and secret (pkg/providerapi).
type callbackController struct {
	provider string
	secret   infra.ProviderSecret
	balance  *balancecb.Service
	now      func() time.Time
}

func NewCallbackController(cfg *config.Config, secret infra.ProviderSecret, b *balancecb.Service) *callbackController {
	return &callbackController{provider: cfg.ProviderCode, secret: secret, balance: b, now: time.Now}
}

func (ctrl *callbackController) Register(rg *gin.RouterGroup) {
	rg.POST(CallbackPath, ctrl.verify, httpx.Handle(ctrl.balanceChanged))
}

// verify refuses a callback that is not platform's: wrong provider, bad
// signature or stale timestamp, all with the same 401.
func (ctrl *callbackController) verify(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, providerapi.MaxBody+1))
	if err != nil || len(body) > providerapi.MaxBody {
		httpx.Error(c, errorx.InvalidRequestError)
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if c.GetHeader(providerapi.HeaderProvider) != ctrl.provider ||
		!providerapi.Verify(string(ctrl.secret), ctrl.provider, c.GetHeader(providerapi.HeaderTimestamp),
			c.Request.Method, c.Request.URL.RequestURI(), body, c.GetHeader(providerapi.HeaderSignature), ctrl.now()) {
		httpx.Error(c, errorx.UnauthorizedError)
		return
	}
	c.Next()
}

func (ctrl *callbackController) balanceChanged(c *gin.Context) error {
	var e providerapi.BalanceChanged
	if err := json.NewDecoder(c.Request.Body).Decode(&e); err != nil || e.Event != providerapi.EventBalanceChanged {
		return errorx.InvalidRequestError
	}
	if err := ctrl.balance.Take(c.Request.Context(), &e); err != nil {
		return err
	}
	httpx.OK(c, gin.H{})
	return nil
}
