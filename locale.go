package aula

import (
	"github.com/duxweb/runa/route"
	"golang.org/x/text/language"
)

// Locale matches the browser or API client's language preferences to module
// translations. English is the fallback; configured frontend i18n still wins.
func (kit *Kit) Locale(acceptLanguage string) string {
	names := []string{"en-US"}
	tags := []language.Tag{language.AmericanEnglish}
	for _, locale := range kit.assets.Locales() {
		if locale == "en-US" {
			continue
		}
		names = append(names, locale)
		tags = append(tags, language.Make(locale))
	}
	_, index := language.MatchStrings(language.NewMatcher(tags), acceptLanguage)
	return names[index]
}

// Locales returns the enabled translation locales.
func (kit *Kit) Locales() []string {
	return kit.assets.Locales()
}

// Translate returns key's text in a locale, or fallback when the key is empty
// or has no translation there.
type Translate func(key, fallback string) string

// Translator translates for the requester. Lumi sends the interface language
// as Accept-Language on every data request, so API responses that carry text,
// such as a permission tree, follow the language the administrator is using.
// Page JSON and navigation are translated in the browser from the same module
// locale files and only carry keys.
func (kit *Kit) Translator(ctx *route.Context) Translate {
	return kit.TranslatorFor(kit.Locale(ctx.Request().Header.Get("Accept-Language")))
}

// TranslatorFor translates into one locale.
func (kit *Kit) TranslatorFor(locale string) Translate {
	return func(key, fallback string) string {
		if text, ok := kit.assets.Translate(locale, key); ok {
			return text
		}
		return fallback
	}
}
