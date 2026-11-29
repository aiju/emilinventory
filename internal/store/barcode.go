package store

import "strings"

// NormalizeBarcode canonicalises a scanned or typed barcode so that the same
// product always ends up with the same code:
//   - whitespace and hyphens are removed from numeric codes
//   - UPC-A (12 digits) becomes its EAN-13 form with a leading 0
//   - ISBN-10 becomes ISBN-13 (which is what's printed as the EAN on books)
func NormalizeBarcode(code string) string {
	code = strings.TrimSpace(code)
	compact := strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, code)
	if isISBN10(compact) {
		return ISBN10to13(compact)
	}
	if isDigits(compact) {
		if len(compact) == 12 {
			return "0" + compact
		}
		return compact
	}
	return code
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isISBN10(s string) bool {
	if len(s) != 10 || !isDigits(s[:9]) {
		return false
	}
	last := s[9]
	if !(last >= '0' && last <= '9') && last != 'X' && last != 'x' {
		return false
	}
	sum := 0
	for i := 0; i < 10; i++ {
		v := int(s[i] - '0')
		if i == 9 && (s[i] == 'X' || s[i] == 'x') {
			v = 10
		}
		sum += v * (10 - i)
	}
	return sum%11 == 0
}

// ISBN10to13 converts a valid ISBN-10 to ISBN-13.
func ISBN10to13(s string) string {
	base := "978" + s[:9]
	return base + string(rune('0'+ean13Check(base)))
}

func ean13Check(first12 string) int {
	sum := 0
	for i, r := range first12 {
		d := int(r - '0')
		if i%2 == 1 {
			d *= 3
		}
		sum += d
	}
	return (10 - sum%10) % 10
}

// ValidEAN13 checks the check digit of a 13-digit code.
func ValidEAN13(s string) bool {
	return len(s) == 13 && isDigits(s) && ean13Check(s[:12]) == int(s[12]-'0')
}

// IsISBN reports whether a (normalised) code is a book ISBN-13.
func IsISBN(code string) bool {
	return ValidEAN13(code) && (strings.HasPrefix(code, "978") || strings.HasPrefix(code, "979"))
}
