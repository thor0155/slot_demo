package mails

import (
	"strings"

	"golang.org/x/text/language"
)

// The languages a player's mails are written in, as BCP 47 tags; the same
// as the web clients' (docs/07-protocol.md#texts-and-translations).
const (
	English            = "en"
	TraditionalChinese = "zh-TW"
)

// Lang is a supported language for tag: any Chinese is Traditional
// Chinese, anything else English.
func Lang(tag string) string {
	if strings.HasPrefix(strings.ToLower(tag), "zh") {
		return TraditionalChinese
	}
	return English
}

// FromAcceptLanguage is the language of an Accept-Language header: the
// first it names that is supported, otherwise English.
func FromAcceptLanguage(header string) string {
	tags, _, err := language.ParseAcceptLanguage(header) // sorted by weight
	if err != nil {
		return English
	}
	for _, t := range tags {
		switch base, _ := t.Base(); base.String() {
		case "zh":
			return TraditionalChinese
		case "en":
			return English
		}
	}
	return English
}
