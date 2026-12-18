// Package pbx converts between the generated gRPC messages (pkg/pb) and the
// services' own types: pages as httpx.PageQuery reads them, and times.
package pbx

import (
	"math"
	"time"

	commonv1 "slotdemo/pkg/pb/slotdemo/common/v1"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// Page reads a PageRequest as httpx.PageQuery does: page from 1, size 1-100
// (default 20). A nil request is the first page.
type Page struct {
	Page, Size int
}

// PageOf normalizes r.
func PageOf(r *commonv1.PageRequest) Page {
	p := Page{Page: int(r.GetPage()), Size: int(r.GetSize())}
	if p.Page < 1 {
		p.Page = 1
	}
	if p.Size < 1 {
		p.Size = 20
	}
	if p.Size > 100 {
		p.Size = 100
	}
	return p
}

// Offset is the rows before the page.
func (p Page) Offset() int { return (p.Page - 1) * p.Size }

// Info describes the page in an answer.
func (p Page) Info(total int64) *commonv1.PageInfo {
	return &commonv1.PageInfo{Page: int32(p.Page), Size: int32(p.Size), Total: total}
}

// Request asks for page and size, clamped to what a PageRequest holds and
// allows, so a huge page cannot wrap around int32.
func Request(page, size int) *commonv1.PageRequest {
	return &commonv1.PageRequest{Page: int32(min(max(page, 0), math.MaxInt32)), Size: int32(min(max(size, 0), 100))}
}

// Time converts t; the zero time is unset.
func Time(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// TimePtr converts t; nil is unset.
func TimePtr(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

// FromTimePtr converts ts back; unset is nil.
func FromTimePtr(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	t := ts.AsTime()
	return &t
}
