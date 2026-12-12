package handler

import (
	"time"

	"github.com/gin-gonic/gin"
	"github.com/thor0155/go-framework/errorx"
	"github.com/thor0155/go-framework/httpx"
)

// pathID reads an id path parameter. Ids start at 1: a 0 would otherwise
// reach the wallet endpoints, which create a missing wallet.
func pathID(c *gin.Context, name string) (uint64, error) {
	id, err := httpx.PathUint64(c, name)
	if err == nil && id == 0 {
		err = errorx.Errorf(errorx.ErrorCodeInvalidRequest, "invalid "+name)
	}
	return id, err
}

// rangeQuery is an optional RFC 3339 time range: [from, to).
type rangeQuery struct {
	From *time.Time `form:"from" time_format:"2006-01-02T15:04:05Z07:00"`
	To   *time.Time `form:"to" time_format:"2006-01-02T15:04:05Z07:00"`
}

type ledgerQuery struct {
	httpx.PageQuery
	rangeQuery
	Type string `form:"type" binding:"omitempty,oneof=signup_bonus bet payout bet_rollback deposit admin_adjust"`
}
