package pbx_test

import (
	"math"
	"testing"
	"time"

	"slotdemo/pkg/pbx"

	"github.com/stretchr/testify/assert"
)

func TestPageOf(t *testing.T) {
	assert.Equal(t, pbx.Page{Page: 1, Size: 20}, pbx.PageOf(nil))
	p := pbx.PageOf(pbx.Request(3, 50))
	assert.Equal(t, pbx.Page{Page: 3, Size: 50}, p)
	assert.Equal(t, 100, p.Offset())
	assert.Equal(t, 100, pbx.PageOf(pbx.Request(1, 500)).Size)
	info := p.Info(135)
	assert.EqualValues(t, 3, info.GetPage())
	assert.EqualValues(t, 50, info.GetSize())
	assert.EqualValues(t, 135, info.GetTotal())
}

func TestRequestClamps(t *testing.T) {
	r := pbx.Request(math.MaxInt32+1, 500)
	assert.EqualValues(t, math.MaxInt32, r.GetPage())
	assert.EqualValues(t, 100, r.GetSize())
	assert.EqualValues(t, math.MaxInt32, pbx.Request(1<<32+1, 20).GetPage())
	r = pbx.Request(-1, -1)
	assert.Zero(t, r.GetPage())
	assert.Zero(t, r.GetSize())
}

func TestTimes(t *testing.T) {
	assert.Nil(t, pbx.Time(time.Time{}))
	assert.Nil(t, pbx.TimePtr(nil))
	assert.Nil(t, pbx.FromTimePtr(nil))
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	assert.True(t, now.Equal(pbx.Time(now).AsTime()))
	assert.True(t, now.Equal(*pbx.FromTimePtr(pbx.TimePtr(&now))))
}
