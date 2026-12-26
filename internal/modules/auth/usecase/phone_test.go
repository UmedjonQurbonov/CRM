package usecase

import "testing"

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"+992901234567":       "+992901234567",
		" +992 90 123 4567 ":  "+992901234567",
		"+992 (90) 123-45-67": "+992901234567",
		"992901234567":        "+992901234567",
		"90 123 45 67":        "+992901234567",
		"+79161234567":        "+79161234567",
		"abc":                 "",
	} {
		if got := normalizePhone(in); got != want {
			t.Errorf("normalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}
