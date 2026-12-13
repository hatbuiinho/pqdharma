package phonetics

import "strings"

// Reviewed entries take precedence over automatic dictionary conversion.
// https://dictionary.cambridge.org/pronunciation/english/enlightenment
// https://www.oxfordlearnersdictionaries.com/definition/english/meditative
var reviewedIPA = map[string]map[string]string{
	"enlightenment": {"en-us": "ɪnˈlaɪ.tən.mənt", "en-gb": "ɪnˈlaɪ.tən.mənt"},
	"meditative":    {"en-us": "ˈmedɪteɪtɪv", "en-gb": "ˈmedɪtətɪv"},
}

// CMUdict supplies American pronunciations. Leave words with multiple entries
// to the existing fallback because this lookup has no sentence context.
func americanDictionaryIPA(word string) string {
	dictionaryOnce.Do(loadPronunciations)
	entries := pronunciations[word]
	if len(entries) != 1 {
		return ""
	}

	var result strings.Builder
	for _, phone := range strings.Fields(entries[0]) {
		symbol := arpabet[strings.TrimRight(phone, "012")]
		if symbol == "" {
			return ""
		}
		switch phone {
		case "AH0":
			symbol = "ə"
		case "ER1", "ER2":
			symbol = "ɝ"
		}
		switch phone[len(phone)-1] {
		case '1':
			result.WriteRune('ˈ')
		case '2':
			result.WriteRune('ˌ')
		}
		result.WriteString(symbol)
	}
	return normalizeStress(word, result.String())
}
