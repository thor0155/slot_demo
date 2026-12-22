package apierr

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// Every platform code must map to its status; an unregistered code would be
// reported to clients as a 500 Failure. Add each new Code* constant here.
func TestStatuses(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for code, want := range map[errorx.ErrorCode]int{
		CodeInvalidPassword:      http.StatusBadRequest,
		CodeInvalidOTP:           http.StatusBadRequest,
		CodeWeakPassword:         http.StatusBadRequest,
		CodeInvalidCredentials:   http.StatusUnauthorized,
		CodeMfaRequired:          http.StatusUnauthorized,
		CodeEmailNotVerified:     http.StatusForbidden,
		CodeAccountBanned:        http.StatusForbidden,
		CodeInsufficientBalance:  http.StatusConflict,
		CodeAccountLocked:        http.StatusLocked,
		CodeMaintenance:          http.StatusServiceUnavailable,
		CodeDepositLimitExceeded: http.StatusConflict,
		CodeProviderUnavailable:  http.StatusServiceUnavailable,
		CodeStepUpRequired:       http.StatusForbidden,
		CodeEmailTaken:           http.StatusConflict,
		CodeLastSuperAdmin:       http.StatusConflict,
		CodeSelfChange:           http.StatusForbidden,
		CodeGameExists:           http.StatusConflict,
		CodeMemberNotVerified:    http.StatusConflict,
		CodeBonusOnly:            http.StatusForbidden,
		CodeAdjustLimitExceeded:  http.StatusForbidden,
		CodeOwnRequest:           http.StatusForbidden,
		CodeApprovalInProgress:   http.StatusConflict,
		CodeRequestClosed:        http.StatusConflict,
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		got, gotCode := httpx.StatusOf(c, errorx.Errorf(code, "test"))
		assert.Equal(t, want, got, code)
		assert.Equal(t, code, gotCode)
	}
}
