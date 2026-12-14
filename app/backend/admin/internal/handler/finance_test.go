package handler

import "testing"

func TestCSVValues(t *testing.T) {
	for in, want := range map[int64]string{0: "0.00", 5: "0.05", 12345: "123.45", -12345: "-123.45", -7: "-0.07"} {
		if got := cents(in); got != want {
			t.Errorf("cents(%d) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"": "", "Lucky": "Lucky", "=1+1": "'=1+1", "+cmd": "'+cmd", "-2": "'-2",
		"@SUM(A1)": "'@SUM(A1)", "\tx": "'\tx", "a=b": "a=b"} {
		if got := text(in); got != want {
			t.Errorf("text(%q) = %q, want %q", in, got, want)
		}
	}
	if got := rate(0.96543); got != "0.9654" {
		t.Errorf("rate: %q", got)
	}
}
