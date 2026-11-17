package aula

import "golang.org/x/text/language"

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
