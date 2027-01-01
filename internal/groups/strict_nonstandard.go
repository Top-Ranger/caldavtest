package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const (
	strictExtensionComponent         = "X-CALDAVTEST-EXT-COMPONENT"
	strictExtensionComponentProperty = "X-CALDAVTEST-EXT-COMPONENT-PROP"
	strictExtensionProperty          = "X-CALDAVTEST-EXT-PROPERTY"
	strictExtensionParameter         = "X-CALDAVTEST-EXT-PARAM"
	strictExtensionGroupedProperty   = "X-CALDAVTEST-GROUPED"
	strictExtensionGroupOne          = "X-CALDAVTEST-GROUP-ONE"
	strictExtensionGroupTwo          = "X-CALDAVTEST-GROUP-TWO"
	strictExtensionCalendarDataLocal = "calendar-data"
	strictExtensionAddressDataLocal  = "address-data"
	strictExtensionCalendarMediaType = "text/calendar; charset=utf-8"
	strictExtensionVCard3MediaType   = "text/vcard; charset=utf-8; version=3.0"
	strictExtensionVCard4MediaType   = "text/vcard; charset=utf-8; version=4.0"
)

type strictExtensionContentProperty struct {
	Components []string
	Name       string
	Group      string
	Value      string
	Raw        string
	Parameters map[string]string
}

func strictExtensionContentProperties(body []byte) []strictExtensionContentProperty {
	var properties []strictExtensionContentProperty
	var components []string
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			components = append(components, strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):])))
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			if len(components) > 0 {
				components = components[:len(components)-1]
			}
			continue
		}
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		fullName := strings.ToUpper(strings.TrimSpace(nameAndParameters[0]))
		property := strictExtensionContentProperty{
			Components: append([]string(nil), components...),
			Name:       fullName,
			Value:      strings.Join(parts[1:], ":"),
			Raw:        line,
			Parameters: map[string]string{},
		}
		if dot := strings.Index(fullName, "."); dot >= 0 {
			property.Group = fullName[:dot]
			property.Name = fullName[dot+1:]
		}
		for _, parameter := range nameAndParameters[1:] {
			name, value, found := strings.Cut(parameter, "=")
			if found {
				property.Parameters[strings.ToUpper(strings.TrimSpace(name))] = strings.Trim(strings.TrimSpace(value), `"`)
			}
		}
		properties = append(properties, property)
	}
	return properties
}

func strictExtensionComponentCount(body []byte, component string) int {
	count := 0
	for _, line := range ical.Unfold(string(body)) {
		if strings.EqualFold(strings.TrimSpace(line), "BEGIN:"+component) {
			count++
		}
	}
	return count
}

func strictExtensionProperties(body []byte, component, name string) []strictExtensionContentProperty {
	var properties []strictExtensionContentProperty
	for _, property := range strictExtensionContentProperties(body) {
		if len(property.Components) == 0 || property.Components[len(property.Components)-1] != strings.ToUpper(component) || property.Name != strings.ToUpper(name) {
			continue
		}
		properties = append(properties, property)
	}
	return properties
}

func strictExtensionExpectCount(t *harness.T, label string, properties []strictExtensionContentProperty, want int) bool {
	if len(properties) != want {
		t.Errorf("%s: property count = %d, want %d: %+v", label, len(properties), want, properties)
		return false
	}
	return true
}

func strictExtensionExpectSingle(t *harness.T, label string, properties []strictExtensionContentProperty, value, parameter, parameterValue string) bool {
	if !strictExtensionExpectCount(t, label, properties, 1) {
		return false
	}
	property := properties[0]
	if property.Value != value {
		t.Errorf("%s: value = %q, want %q", label, property.Value, value)
		return false
	}
	if parameter != "" && property.Parameters[parameter] != parameterValue {
		t.Errorf("%s: parameter %s = %q, want %q", label, parameter, property.Parameters[parameter], parameterValue)
		return false
	}
	return true
}

type strictExtensionExpectedProperty struct {
	Path               []string
	Name               string
	Group              string
	Value              string
	Parameter          string
	ParameterValue     string
	ParameterEqualFold bool
}

func strictExtensionSameIdentity(property strictExtensionContentProperty, want strictExtensionExpectedProperty) bool {
	if len(property.Components) != len(want.Path) || property.Name != strings.ToUpper(want.Name) || property.Group != strings.ToUpper(want.Group) {
		return false
	}
	for i := range want.Path {
		if property.Components[i] != strings.ToUpper(want.Path[i]) {
			return false
		}
	}
	return true
}

func strictExtensionIdentityCount(want []strictExtensionExpectedProperty, expected strictExtensionExpectedProperty) int {
	count := 0
	for _, candidate := range want {
		property := strictExtensionContentProperty{Components: candidate.Path, Name: strings.ToUpper(candidate.Name), Group: strings.ToUpper(candidate.Group)}
		if strictExtensionSameIdentity(property, expected) {
			count++
		}
	}
	return count
}

func strictExtensionPropertyMatches(property strictExtensionContentProperty, want strictExtensionExpectedProperty) bool {
	if !strictExtensionSameIdentity(property, want) || property.Value != want.Value {
		return false
	}
	if want.Parameter == "" {
		return true
	}
	value, present := property.Parameters[strings.ToUpper(want.Parameter)]
	if !present {
		return false
	}
	if want.ParameterEqualFold {
		return strings.EqualFold(value, want.ParameterValue)
	}
	return value == want.ParameterValue
}

func strictExtensionExpectProperties(t *harness.T, label string, body []byte, want []strictExtensionExpectedProperty, exact bool) bool {
	actual := strictExtensionContentProperties(body)
	if exact && len(actual) != len(want) {
		t.Errorf("%s: returned property count = %d, want exactly %d; lines = %q", label, len(actual), len(want), ical.Unfold(string(body)))
		return false
	}
	used := make([]bool, len(actual))
	valid := true
	for _, expected := range want {
		matched := false
		for i, property := range actual {
			if !used[i] && strictExtensionPropertyMatches(property, expected) {
				used[i] = true
				matched = true
				break
			}
		}
		if !matched {
			t.Errorf("%s: missing property path=%v group=%q name=%s value=%q parameter=%s=%q; lines = %q", label, expected.Path, expected.Group, expected.Name, expected.Value, expected.Parameter, expected.ParameterValue, ical.Unfold(string(body)))
			valid = false
		}
	}
	return valid
}

func strictExtensionExpectComplete(t *harness.T, label string, body []byte, want []strictExtensionExpectedProperty) bool {
	actual := strictExtensionContentProperties(body)
	valid := true
	for _, expected := range want {
		count := 0
		for _, property := range actual {
			if strictExtensionSameIdentity(property, expected) {
				count++
			}
		}
		if count != 1 {
			t.Errorf("%s: property path=%v group=%q name=%s occurs %d times, want exactly once", label, expected.Path, expected.Group, expected.Name, count)
			valid = false
		}
	}
	if !strictExtensionExpectProperties(t, label, body, want, false) {
		valid = false
	}
	return valid
}

func strictExtensionPut(ctx context.Context, t *harness.T, path, contentType string, body []byte, label string) ([]byte, error) {
	return strictExtensionPutAccept(ctx, t, path, contentType, "", body, label)
}

func strictExtensionPutAccept(ctx context.Context, t *harness.T, path, contentType, accept string, body []byte, label string) ([]byte, error) {
	t.Fixtures.Track(path)
	resp, err := t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": contentType})
	if err != nil {
		return nil, err
	}
	if !strictExpectStatus(t, label+" PUT", resp, 201) {
		return nil, fmt.Errorf("%s PUT returned HTTP %d", label, resp.Status)
	}
	headers := map[string]string{}
	if accept != "" {
		headers["Accept"] = accept
	}
	stored, err := t.Fixtures.Request(ctx, "GET", path, nil, headers)
	if err != nil {
		return nil, err
	}
	if !strictExpectStatus(t, label+" GET", stored, 200) {
		return nil, fmt.Errorf("%s GET returned HTTP %d", label, stored.Status)
	}
	return stored.Body, nil
}

func strictExtensionReport(ctx context.Context, t *harness.T, collection string, body []byte, path, space, local, depth, label string) ([]byte, error) {
	headers := map[string]string{}
	if depth != "" {
		headers["Depth"] = depth
	}
	resp, err := t.Fixtures.Request(ctx, "REPORT", collection, body, headers)
	if err != nil {
		return nil, err
	}
	if !strictExpectStatus(t, label, resp, 207) {
		return nil, fmt.Errorf("%s returned HTTP %d", label, resp.Status)
	}
	responses, valid, err := strictCalendarQueryResponseDocument(t, label, resp.Body, []string{"/" + strings.TrimPrefix(path, "/")})
	if err != nil {
		return nil, err
	}
	if !valid {
		return nil, fmt.Errorf("%s returned an invalid response set", label)
	}
	response := responses[strictHrefPath("/"+strings.TrimPrefix(path, "/"))]
	if response == nil {
		t.Errorf("%s: target response %s is missing", label, path)
		return nil, fmt.Errorf("%s target missing", label)
	}
	data := strictXMLProperty(response, space, local, 200)
	if data == nil {
		t.Errorf("%s: successful {%s}%s data is missing", label, space, local)
		return nil, fmt.Errorf("%s data missing", label)
	}
	return []byte(strictXMLText(data)), nil
}
