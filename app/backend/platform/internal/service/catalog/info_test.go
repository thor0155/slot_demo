package catalog

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/thor0155/go-framework/errorx"
)

func goodInfo() GameInfo {
	return GameInfo{RTPBP: 9600, Volatility: "high", MaxWinX: 5000,
		Description: map[string]string{"en": "A cascading slot.", "zh-TW": "消除連鎖的老虎機。"}}
}

func TestGameInfoCheck(t *testing.T) {
	assert.NoError(t, goodInfo().Check())
	enOnly := goodInfo()
	enOnly.Description = map[string]string{"en": "A cascading slot."}
	assert.NoError(t, enOnly.Check(), "zh-TW is optional")
	maxDesc := goodInfo()
	maxDesc.Description["zh-TW"] = strings.Repeat("字", MaxInfoDescRunes) // counted in characters, not bytes
	assert.NoError(t, maxDesc.Check(), "description at the limit")

	for name, change := range map[string]func(*GameInfo){
		"no rtp":             func(i *GameInfo) { i.RTPBP = 0 },
		"rtp over 100%":      func(i *GameInfo) { i.RTPBP = MaxInfoRTPBP + 1 },
		"unknown volatility": func(i *GameInfo) { i.Volatility = "extreme" },
		"no max win":         func(i *GameInfo) { i.MaxWinX = 0 },
		"max win too large":  func(i *GameInfo) { i.MaxWinX = MaxInfoMaxWinX + 1 },
		"no en":              func(i *GameInfo) { delete(i.Description, "en") },
		"no description":     func(i *GameInfo) { i.Description = nil },
		"unknown language":   func(i *GameInfo) { i.Description["fr"] = "Une machine à sous." },
		"empty zh-TW":        func(i *GameInfo) { i.Description["zh-TW"] = "" },
		"too long":           func(i *GameInfo) { i.Description["en"] = strings.Repeat("a", MaxInfoDescRunes+1) },
	} {
		t.Run(name, func(t *testing.T) {
			in := goodInfo()
			change(&in)
			err := in.Check()
			if assert.Error(t, err) {
				assert.Equal(t, errorx.ErrorCodeInvalidRequest, errorx.GetCode(err))
			}
		})
	}
}
