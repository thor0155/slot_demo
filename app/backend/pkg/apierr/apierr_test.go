package apierr

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/frameworks/httpx"
)

// Every platform code must map to its status; an unregistered code would be
// reported to clients as a 500 Failure.
func TestStatuses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for err, want := range map[error]int{
		InvalidPasswordError:     http.StatusBadRequest,
		InvalidOTPError:          http.StatusBadRequest,
		InvalidCredentialsError:  http.StatusUnauthorized,
		MfaRequiredError:         http.StatusUnauthorized,
		EmailNotVerifiedError:    http.StatusForbidden,
		AccountBannedError:       http.StatusForbidden,
		InsufficientBalanceError: http.StatusConflict,
		AccountLockedError:       http.StatusLocked,
		MaintenanceError:         http.StatusServiceUnavailable,
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		if got, code := httpx.StatusOf(c, err); got != want || code == "Failure" {
			t.Errorf("%v: got %d %s, want %d", err, got, code, want)
		}
	}
}
