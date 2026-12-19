package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/harness"
)

const (
	strictCollationASCII   = "i;ascii-casemap"
	strictCollationOctet   = "i;octet"
	strictCollationUnicode = "i;unicode-casemap"
	strictCollationDefault = "default"
)

type strictCollationProbe struct {
	name         string
	collation    string
	matchType    string
	values       []string
	query        string
	wantMatch    bool
	cdata        bool
	suffixMarker bool
}

func strictCollationIdentifierSyntaxValid(identifier string) bool {
	if !strictValidCollationIdentifier(identifier) || len(identifier) > 254 {
		return false
	}
	for i := 0; i < len(identifier); i++ {
		c := identifier[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == ';' || c == '=' || c == '.' {
			continue
		}
		return false
	}
	return true
}

func strictCollationSet(ctx context.Context, t *harness.T, path, space, label string) (map[string]bool, error) {
	response, err := strictReportPropfind(ctx, t, path, false, `<C:supported-collation-set xmlns:C="`+space+`"/>`)
	if err != nil {
		return nil, err
	}
	property := strictXMLProperty(response, space, "supported-collation-set", 200)
	if property == nil {
		t.Errorf("%s: missing successful {%s}supported-collation-set", label, space)
		return map[string]bool{}, nil
	}
	collations := map[string]bool{}
	for _, child := range strictXMLChildren(property, space, "supported-collation") {
		identifier := strings.TrimSpace(strictXMLText(child))
		if !strictCollationIdentifierSyntaxValid(identifier) {
			t.Errorf("%s: invalid or wildcard collation identifier %q", label, identifier)
			continue
		}
		collations[identifier] = true
	}
	return collations, nil
}

func strictCollationRequire(t *harness.T, label string, collations map[string]bool, required ...string) bool {
	valid := true
	for _, identifier := range required {
		if !collations[identifier] {
			t.Errorf("%s: supported-collation-set lacks mandatory %s", label, identifier)
			valid = false
		}
	}
	return valid
}

func strictCollationAttribute(collation string) string {
	if collation == "" {
		return ""
	}
	return ` collation="` + xmlEsc(collation) + `"`
}

func strictCollationMatchAttribute(matchType string) string {
	if matchType == "" {
		return ""
	}
	return ` match-type="` + xmlEsc(matchType) + `"`
}

func strictCollationXMLText(value string, cdata bool) string {
	if cdata && !strings.Contains(value, "]]>") {
		return `<![CDATA[` + value + `]]>`
	}
	return xmlEsc(value)
}

func strictCollationMarker(prefix string, index int) string {
	return fmt.Sprintf("%s%02d", prefix, index)
}

func strictCollationValue(marker, value string) string {
	return marker + " " + value
}

func strictCollationProbeValue(probe strictCollationProbe, marker, value string) string {
	if probe.suffixMarker {
		return value + " " + marker
	}
	return strictCollationValue(marker, value)
}

func strictCollationProbeQuery(probe strictCollationProbe, marker string) string {
	if probe.suffixMarker {
		return probe.query + " " + marker
	}
	return strictCollationValue(marker, probe.query)
}

func strictCollationReport(ctx context.Context, t *harness.T, collection string, body []byte, want []string, label string) (bool, error) {
	resp, err := t.Fixtures.Request(ctx, "REPORT", collection, body, map[string]string{"Depth": "1"})
	if err != nil {
		return false, err
	}
	if !strictExpectStatus(t, label, resp, 207) {
		return false, nil
	}
	_, valid, err := strictCalendarQueryResponseDocument(t, label, resp.Body, want)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return false, nil
	}
	return valid, nil
}
