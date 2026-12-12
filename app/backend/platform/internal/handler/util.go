package handler

import (
	"time"

	"github.com/thor0155/go-framework/httpx"
)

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
