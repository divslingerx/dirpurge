package format

import "testing"

func TestBytes(t *testing.T) {
	tests := []struct {
		n        int64
		unit     string
		decimals int
		want     string
	}{
		{0, "auto", 2, "0 B"},
		{1023, "auto", 1, "1023 B"},
		{1536, "auto", 1, "1.5 KB"},
		{1536, "auto", 2, "1.50 KB"},
		{5 << 30, "auto", 1, "5.0 GB"},
		{1 << 20, "mb", 2, "1.00 MB"},
		{1 << 29, "gb", 2, "0.50 GB"},
	}
	for _, tt := range tests {
		if got := Bytes(tt.n, tt.unit, tt.decimals); got != tt.want {
			t.Errorf("Bytes(%d, %q, %d) = %q, want %q", tt.n, tt.unit, tt.decimals, got, tt.want)
		}
	}
}

func TestSafeText(t *testing.T) {
	for in, want := range map[string]string{
		"/home/ü/日本 🎉/vendor": "/home/ü/日本 🎉/vendor",
		`C:\dev\vendor`:       `C:\dev\vendor`,
		"a\x1b[31m\nb":        `a\x1b[31m\nb`,
		"a\u009bb":            `a\u009bb`, // One-character form of ESC [
		"a\x9bb":              `a\x9bb`,   // Not valid UTF-8
		"a\u202eb":            `a\u202eb`, // Reverses the text after it
	} {
		if got := SafeText(in); got != want {
			t.Errorf("SafeText(%q) = %q, want %q", in, got, want)
		}
	}
}
