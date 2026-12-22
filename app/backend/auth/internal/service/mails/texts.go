package mails

import (
	"embed"
	"encoding/json"

	"github.com/nicksnyder/go-i18n/v2/i18n"
	"golang.org/x/text/language"
)

// The mails' texts, one file per language like the web clients', read by
// go-i18n: Go templates for the values, and CLDR plural forms where a text
// counts something.
//
//go:embed locales/*.json
var localeFiles embed.FS

type texts struct {
	localizers map[string]*i18n.Localizer
}

func newTexts() (*texts, error) {
	bundle := i18n.NewBundle(language.English)
	bundle.RegisterUnmarshalFunc("json", json.Unmarshal)
	t := &texts{localizers: map[string]*i18n.Localizer{}}
	for _, lang := range []string{English, TraditionalChinese} {
		if _, err := bundle.LoadMessageFileFS(localeFiles, "locales/"+lang+".json"); err != nil {
			return nil, err
		}
		t.localizers[lang] = i18n.NewLocalizer(bundle, lang)
	}
	return t, nil
}

// text is message id in lang, filled from data; count, when not nil, picks
// the plural form and is {{.Count}}.
func (t *texts) text(lang, id string, data map[string]any, count any) (string, error) {
	if count != nil {
		if data == nil {
			data = map[string]any{}
		}
		data["Count"] = count
	}
	return t.localizers[Lang(lang)].Localize(&i18n.LocalizeConfig{MessageID: id, TemplateData: data, PluralCount: count})
}
