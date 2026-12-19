package groups

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func strictTestASCIIPrepare(value string) string {
	prepared := []byte(value)
	for i, c := range prepared {
		if c >= 'a' && c <= 'z' {
			prepared[i] = c - ('a' - 'A')
		}
	}
	return string(prepared)
}

func strictTestTitlecase(r rune) rune {
	switch r {
	case '\u01c4', '\u01c6':
		return '\u01c5'
	case '\u00e4':
		return '\u00c4'
	default:
		return unicode.ToTitle(r)
	}
}

func strictTestDecompose(r rune, prepared *strings.Builder) {
	switch r {
	case '\u00c4':
		prepared.WriteRune('A')
		prepared.WriteRune('\u0308')
	case '\u01c5':
		prepared.WriteRune('D')
		strictTestDecompose('\u017e', prepared)
	case '\u017d':
		prepared.WriteRune('Z')
		prepared.WriteRune('\u030c')
	case '\u017e':
		prepared.WriteRune('z')
		prepared.WriteRune('\u030c')
	default:
		prepared.WriteRune(r)
	}
}

func strictTestUnicodePrepare(value string) string {
	if !utf8.ValidString(value) {
		return value
	}
	var prepared strings.Builder
	for _, r := range value {
		strictTestDecompose(strictTestTitlecase(r), &prepared)
	}
	return prepared.String()
}

func strictTestTitleOnlyPrepare(value string) string {
	var prepared strings.Builder
	for _, r := range value {
		prepared.WriteRune(strictTestTitlecase(r))
	}
	return prepared.String()
}

func strictTestPrepare(collation, defaultCollation, value string) (string, bool) {
	if collation == "" || collation == strictCollationDefault {
		collation = defaultCollation
	}
	switch collation {
	case strictCollationASCII:
		return strictTestASCIIPrepare(value), true
	case strictCollationOctet:
		return value, true
	case strictCollationUnicode:
		return strictTestUnicodePrepare(value), true
	default:
		return "", false
	}
}

func strictTestMatch(collation, defaultCollation, matchType, query, target string) bool {
	preparedQuery, valid := strictTestPrepare(collation, defaultCollation, query)
	if !valid {
		return false
	}
	preparedTarget, valid := strictTestPrepare(collation, defaultCollation, target)
	if !valid {
		return false
	}
	switch matchType {
	case "equals":
		return preparedQuery == preparedTarget
	case "starts-with":
		return strings.HasPrefix(preparedTarget, preparedQuery)
	case "ends-with":
		return strings.HasSuffix(preparedTarget, preparedQuery)
	default:
		return strings.Contains(preparedTarget, preparedQuery)
	}
}

func strictTestCollationProbes(t *testing.T, prefix, defaultCollation string, probes []strictCollationProbe) {
	t.Helper()
	for i, probe := range probes {
		marker := strictCollationMarker(prefix, i)
		query := strictCollationProbeQuery(probe, marker)
		for _, value := range probe.values {
			target := strictCollationProbeValue(probe, marker, value)
			if got := strictTestMatch(probe.collation, defaultCollation, probe.matchType, query, target); got != probe.wantMatch {
				t.Errorf("%s value %q: reference match = %v, want %v (query %q target %q)", probe.name, value, got, probe.wantMatch, query, target)
			}
		}
	}
}

func TestStrictCollationReferenceVectors(t *testing.T) {
	for _, input := range []string{"\u01c4", "\u01c5", "\u01c6"} {
		if got := strictTestUnicodePrepare(input); got != "Dz\u030c" {
			t.Errorf("Unicode preparation of %q = %q, want %q", input, got, "Dz\u030c")
		}
	}
	if got := strictTestUnicodePrepare("Dz\u030c"); got != "DZ\u030c" {
		t.Errorf("decomposed preparation = %q, want %q", got, "DZ\u030c")
	}
	for _, input := range []string{"\u00c4", "\u00e4", "A\u0308", "a\u0308"} {
		if got := strictTestUnicodePrepare(input); got != "A\u0308" {
			t.Errorf("Unicode preparation of %q = %q, want %q", input, got, "A\u0308")
		}
	}
	if strictTestMatch(strictCollationUnicode, strictCollationUnicode, "equals", "\u01c5", "\u01c4") != true {
		t.Error("U+01C5 did not match U+01C4")
	}
	if strictTestMatch(strictCollationUnicode, strictCollationUnicode, "equals", "Dz\u030c", "\u01c4") {
		t.Error("explicitly decomposed D-z-caron unexpectedly matched U+01C4")
	}
	if strictTestMatch(strictCollationASCII, strictCollationASCII, "contains", "\u00e4PFEL", "\u00c4pfel") {
		t.Error("ASCII casemap folded a non-ASCII codepoint")
	}
}

func TestStrictCollationIdentifierSyntax(t *testing.T) {
	for _, identifier := range []string{strictCollationASCII, strictCollationOctet, strictCollationUnicode, strictCollationDefault, "x;example-1;version=2.0"} {
		if !strictCollationIdentifierSyntaxValid(identifier) {
			t.Errorf("valid identifier %q was rejected", identifier)
		}
	}
	for _, identifier := range []string{"", "i;*", "i;bad collation", "i;bad/collation", strings.Repeat("a", 255)} {
		if strictCollationIdentifierSyntaxValid(identifier) {
			t.Errorf("invalid identifier %q was accepted", identifier)
		}
	}
}
