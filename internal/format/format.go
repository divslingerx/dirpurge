// Package format turns values into text for display.
package format

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Bytes formats a size in the given unit (auto, mb or gb) with the given
// number of decimals.
func Bytes(n int64, unit string, decimals int) string {
	switch unit {
	case "mb":
		return fmt.Sprintf("%.*f MB", decimals, float64(n)/(1<<20))
	case "gb":
		return fmt.Sprintf("%.*f GB", decimals, float64(n)/(1<<30))
	}

	const base = 1024
	if n < base {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(base), 0
	for rest := n / base; rest >= base; rest /= base {
		div *= base
		exp++
	}
	return fmt.Sprintf("%.*f %cB", decimals, float64(n)/float64(div), "KMGTPE"[exp])
}

// SafeText escapes characters that could control the terminal or reorder the
// text around them, since folder names can contain any character.
func SafeText(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		char := s[i : i+size]
		if r == utf8.RuneError && size == 1 || unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			quoted := strconv.QuoteToASCII(char)
			char = quoted[1 : len(quoted)-1]
		}
		b.WriteString(char)
		i += size
	}
	return b.String()
}
