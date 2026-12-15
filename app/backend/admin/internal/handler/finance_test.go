package handler

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCSVValues(t *testing.T) {
	for in, want := range map[int64]string{0: "0.00", 5: "0.05", 12345: "123.45", -12345: "-123.45", -7: "-0.07"} {
		assert.Equal(t, want, cents(in), "cents(%d)", in)
	}
	for in, want := range map[string]string{"": "", "Lucky": "Lucky", "=1+1": "'=1+1", "+cmd": "'+cmd", "-2": "'-2",
		"@SUM(A1)": "'@SUM(A1)", "\tx": "'\tx", "a=b": "a=b"} {
		assert.Equal(t, want, text(in), "text(%q)", in)
	}
	assert.Equal(t, "0.9654", rate(0.96543))
}
