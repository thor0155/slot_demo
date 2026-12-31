package mails

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"testing"
	"time"

	"slotdemo/auth/internal/config"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func newTestMailer(t *testing.T) *SMTPMailer {
	m, err := NewMailer(&config.Config{SMTP: config.SMTPConfig{From: "Spinstack <noreply@slotdemo.local>"}}, zap.NewNop())
	require.NoError(t, err)
	return m
}

func TestComposeInEachLanguage(t *testing.T) {
	m := newTestMailer(t)
	data := codeData("123456", 10*time.Minute)

	subject, text, err := m.compose(English, "verify", "verify.body", data, nil)
	require.NoError(t, err)
	assert.Equal(t, "Spinstack: Verification code", subject)
	assert.Equal(t, "Your verification code: 123456\nIt expires in 10 minutes.\n", text)

	subject, text, err = m.compose(TraditionalChinese, "verify", "verify.body", data, nil)
	require.NoError(t, err)
	assert.Equal(t, "Spinstack：驗證碼", subject)
	assert.Equal(t, "你的驗證碼：123456\n10 分鐘內有效。\n", text)

	// a tag with no texts of its own reads English
	subject, _, err = m.compose("fr", "verify", "verify.body", data, nil)
	require.NoError(t, err)
	assert.Equal(t, "Spinstack: Verification code", subject)
}

func TestComposeCountsInEachLanguage(t *testing.T) {
	m := newTestMailer(t)
	_, one, err := m.compose(English, "recoveryUsed", "recoveryUsed.signInLeft", nil, 1)
	require.NoError(t, err)
	assert.Contains(t, one, " 1 recovery code is left.")
	_, many, err := m.compose(English, "recoveryUsed", "recoveryUsed.signInLeft", nil, 9)
	require.NoError(t, err)
	assert.Contains(t, many, " 9 recovery codes are left.")
	_, zh, err := m.compose(TraditionalChinese, "recoveryUsed", "recoveryUsed.signInLeft", nil, 1)
	require.NoError(t, err)
	assert.Contains(t, zh, "還剩 1 組救援碼")
}

// Both languages have every message and the same placeholders, so no mail
// falls back to English or misses a value.
func TestLocalesMatch(t *testing.T) {
	read := func(lang string) map[string]any {
		b, err := os.ReadFile("locales/" + lang + ".json")
		require.NoError(t, err)
		var m map[string]any
		require.NoError(t, json.Unmarshal(b, &m))
		return m
	}
	en, zh := read(English), read(TraditionalChinese)
	assert.ElementsMatch(t, keys(en), keys(zh))
	for k, v := range en {
		assert.Equal(t, placeholders(v), placeholders(zh[k]), k)
	}
}

func keys(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// placeholders of a text, or of every plural form of one.
func placeholders(v any) []string {
	var texts []string
	switch v := v.(type) {
	case string:
		texts = []string{v}
	case map[string]any:
		for _, f := range v {
			texts = append(texts, f.(string))
		}
	}
	seen := map[string]bool{}
	for _, s := range texts {
		for _, m := range placeholderRe.FindAllString(s, -1) {
			seen[m] = true
		}
	}
	out := []string{}
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

func TestFromAcceptLanguage(t *testing.T) {
	for header, want := range map[string]string{
		"":                           English,
		"zh-TW,zh;q=0.9,en;q=0.8":    TraditionalChinese,
		"zh-CN":                      TraditionalChinese,
		"en-US,en;q=0.9,zh-TW;q=0.8": English,
		"fr-FR,zh-HK;q=0.5":          TraditionalChinese,
		"fr-FR":                      English,
		"not a header;;":             English,
	} {
		assert.Equal(t, want, FromAcceptLanguage(header), header)
	}
}

func TestLang(t *testing.T) {
	assert.Equal(t, TraditionalChinese, Lang("zh-Hant"))
	assert.Equal(t, English, Lang("en-GB"))
	assert.Equal(t, English, Lang(""))
}

var placeholderRe = regexp.MustCompile(`\{\{\.\w+\}\}`)
