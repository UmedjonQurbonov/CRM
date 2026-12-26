package usecase

import "strings"

const countryCode = "992"

// normalizePhone brings the usual ways of typing a Tajik number to the stored
// form, e.g. "+992 90 123-45-67", "992901234567" and "901234567" all become
// "+992901234567". Anything else keeps its digits and its plus sign.
func normalizePhone(phone string) string {
	phone = strings.TrimSpace(phone)
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, phone)

	switch {
	case digits == "":
		return ""
	case len(digits) == 9 && !strings.HasPrefix(phone, "+"):
		return "+" + countryCode + digits
	case strings.HasPrefix(phone, "+"),
		len(digits) == 12 && strings.HasPrefix(digits, countryCode):
		return "+" + digits
	default:
		return digits
	}
}
