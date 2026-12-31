package groups

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictXCardTemporalCaseID = "19e.21e-xcard-temporal-schema-conflict"

type strictXCardTemporalFixture struct {
	name     string
	property string
	element  string
	value    string
	mismatch bool
}

type strictXCardTemporalOutcome int

const (
	strictXCardTemporalSuccess strictXCardTemporalOutcome = iota
	strictXCardTemporalRefusal
)

var strictXCardTemporalSchemaPatterns = map[string]*regexp.Regexp{
	"date":       regexp.MustCompile(`^(\d{8}|\d{4}-\d{2}|--\d{2}(\d{2})?|---\d{2})$`),
	"time":       regexp.MustCompile(`^(\d{2}(\d{2}(\d{2})?)?|-\d{2}(\d{2})?|--\d{2})(Z|[+-]\d{2}(\d{2})?)?$`),
	"date-time":  regexp.MustCompile(`^(\d{8}|--\d{4}|---\d{2})T\d{2}(\d{2}(\d{2})?)?(Z|[+-]\d{2}(\d{2})?)?$`),
	"timestamp":  regexp.MustCompile(`^\d{8}T\d{6}(Z|[+-]\d{2}(\d{2})?)?$`),
	"utc-offset": regexp.MustCompile(`^[+-]\d{2}(\d{2})?$`),
}

func strictXCardTemporalFixtures() []strictXCardTemporalFixture {
	return []strictXCardTemporalFixture{
		{name: "control-date", property: "BDAY:19960415", element: "date", value: "19960415"},
		{name: "control-time-erratum", property: "ANNIVERSARY:T-22", element: "time", value: "-22"},
		{name: "mismatch-bday-year", property: "BDAY:1985", element: "date", value: "1985", mismatch: true},
		{name: "mismatch-anniversary-year", property: "ANNIVERSARY:1987", element: "date", value: "1987", mismatch: true},
	}
}

func strictXCardTemporalPropertyName(fixture strictXCardTemporalFixture) string {
	name := strings.SplitN(fixture.property, ":", 2)[0]
	name = strings.SplitN(name, ";", 2)[0]
	return strings.ToLower(name)
}

func strictXCardTemporalValueFixture(fixture strictXCardTemporalFixture) strictXCardValueFixture {
	property := strictXCardTemporalPropertyName(fixture)
	return strictXCardValueFixture{
		name:     fixture.name,
		property: fixture.property,
		expected: "<" + property + "><" + fixture.element + ">" + xmlEsc(fixture.value) + "</" + fixture.element + "></" + property + ">",
	}
}

func strictXCardTemporalSource(uid string, fixture strictXCardTemporalFixture) []byte {
	return strictXCardValueSource(uid, strictXCardTemporalValueFixture(fixture))
}

func strictXCardTemporalExpected(uid string, fixture strictXCardTemporalFixture) []byte {
	return strictXCardValueExpected(uid, strictXCardTemporalValueFixture(fixture))
}

func strictXCardTemporalSchemaValid(element, value string) bool {
	pattern := strictXCardTemporalSchemaPatterns[element]
	return pattern != nil && pattern.MatchString(strings.TrimSpace(value))
}

func strictXCardTemporalVerify(t *harness.T, label string, body []byte, uid string, fixture strictXCardTemporalFixture) bool {
	valid := strictXCardValueVerify(t, label, body, uid, strictXCardTemporalValueFixture(fixture))
	root, err := strictParseXML(body)
	if err != nil {
		return false
	}
	card := strictXMLFirst(root, strictCardXCardNamespace, "vcard")
	property := strictXMLFirst(card, strictCardXCardNamespace, strictXCardTemporalPropertyName(fixture))
	if property == nil || len(property.Children) != 1 {
		t.Errorf("%s: temporal property must contain exactly one value element", label)
		return false
	}
	value := property.Children[0]
	if value.Name.Space != strictCardXCardNamespace || value.Name.Local != fixture.element {
		t.Errorf("%s: temporal value element = {%s}%s, want {%s}%s", label, value.Name.Space, value.Name.Local, strictCardXCardNamespace, fixture.element)
		valid = false
	}
	if !strictXCardTemporalSchemaValid(value.Name.Local, strictXMLText(value)) {
		t.Errorf("%s: temporal value %q is outside the RFC 6351 %s schema, including verified erratum 4247", label, strings.TrimSpace(strictXMLText(value)), value.Name.Local)
		valid = false
	}
	return valid
}

func strictXCardTemporalSourceGET(ctx context.Context, t *harness.T, path string, source []byte, fixture strictXCardTemporalFixture) error {
	response, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	label := "19e.21e " + fixture.name + " source preservation"
	strictNoteStatus(t, label, response)
	if response.Status != 200 {
		t.Errorf("%s: HTTP %d, want 200", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	valid := strictCardConversionMediaType(t, label, response.Headers.Get("Content-Type"), "4.0")
	if err := strictXCardConversionPlainEqual(source, response.Body); err != nil {
		t.Errorf("%s: %v", label, err)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s changed the plain vCard source", label)
	}
	return nil
}

func strictXCardTemporalGET(ctx context.Context, t *harness.T, path, uid string, fixture strictXCardTemporalFixture) (strictXCardTemporalOutcome, error) {
	response, err := t.Fixtures.Request(ctx, "GET", path, nil, map[string]string{"Accept": strictXCardConversionMediaType})
	if err != nil {
		return strictXCardTemporalSuccess, err
	}
	label := "19e.21e " + fixture.name + " xCard GET"
	strictNoteStatus(t, label, response)
	if response.Status == 200 {
		valid := strictXCardConversionExpectMediaType(t, label, response.Headers.Get("Content-Type"))
		valid = strictXCardTemporalVerify(t, label, response.Body, uid, fixture) && valid
		if !valid {
			return strictXCardTemporalSuccess, fmt.Errorf("%s returned invalid xCard", label)
		}
		return strictXCardTemporalSuccess, nil
	}
	if response.Status >= 400 && response.Status < 600 {
		if !strictCardConversionRequireTopLevelPrecondition(t, label, response, "supported-address-data-conversion") {
			return strictXCardTemporalRefusal, fmt.Errorf("%s returned an invalid conversion refusal", label)
		}
		return strictXCardTemporalRefusal, nil
	}
	t.Errorf("%s: HTTP %d, want 200 or a 4xx/5xx supported-address-data-conversion refusal", label, response.Status)
	return strictXCardTemporalSuccess, fmt.Errorf("%s returned HTTP %d", label, response.Status)
}

func strictXCardTemporalVerifyReport(t *harness.T, label string, response *strictXMLNode, uid string, fixture strictXCardTemporalFixture) bool {
	valid := true
	if status := strictXMLText(strictXMLFirst(response, davNamespace, "status")); status != "" {
		code := strictStatusCode(t, label+" response status", status)
		if code < 200 || code >= 300 {
			t.Errorf("%s: successful response status = %q, want 2xx", label, status)
			valid = false
		}
	}
	if strictXMLFirst(response, davNamespace, "error") != nil {
		t.Errorf("%s: successful response contains DAV:error", label)
		valid = false
	}
	nodes := strictCardReportDataNodes(response)
	data := strictXMLProperty(response, carddavNamespace, "address-data", 200)
	if len(nodes) != 1 || data == nil {
		t.Errorf("%s: address-data count = %d with 200 propstat %v, want exactly one", label, len(nodes), data != nil)
		return false
	}
	if len(data.Children) != 0 {
		t.Errorf("%s: address-data contains XML children instead of an escaped payload", label)
		valid = false
	}
	valid = strictXCardConversionDataMediaType(t, label, data) && valid
	valid = strictXCardTemporalVerify(t, label, []byte(strings.TrimSpace(strictXMLText(data))), uid, fixture) && valid
	return valid
}

func strictXCardTemporalREPORT(ctx context.Context, t *harness.T, addressbook, path, uid, report string, fixture strictXCardTemporalFixture) (strictXCardTemporalOutcome, error) {
	depth := "1"
	if report == "addressbook-multiget" {
		depth = "0"
	}
	target := strictCardDataFormat{MediaType: strictXCardConversionMediaType, Version: "4.0"}
	body := strictCardAdditionalReportBody(report, target, path, uid)
	response, err := t.Fixtures.Request(ctx, "REPORT", addressbook, body, map[string]string{
		"Depth": depth, "Accept": strictXCardConversionMediaType, "Content-Type": "application/xml; charset=utf-8",
	})
	if err != nil {
		return strictXCardTemporalSuccess, err
	}
	label := "19e.21e " + fixture.name + " " + report
	strictNoteStatus(t, label, response)
	var targetResponse *strictXMLNode
	if response.Status == 207 {
		targetResponse, err = strictCardAdditionalReportResponse(t.Client, response, path)
		if err != nil {
			if errors.Is(err, fixtures.ErrUnsupported) {
				return strictXCardTemporalSuccess, err
			}
			t.Errorf("%s: %v", label, err)
			return strictXCardTemporalSuccess, err
		}
	}
	if targetResponse != nil {
		status := strictXMLText(strictXMLFirst(targetResponse, davNamespace, "status"))
		code, statusErr := dav.StatusCode(status)
		if strictXMLFirst(targetResponse, davNamespace, "error") != nil || statusErr == nil && code >= 400 {
			if !strictCardConversionRequireHrefPrecondition(t, label, targetResponse, "supported-address-data-conversion") {
				return strictXCardTemporalRefusal, fmt.Errorf("%s returned an invalid per-href conversion refusal", label)
			}
			return strictXCardTemporalRefusal, nil
		}
		if !strictXCardTemporalVerifyReport(t, label, targetResponse, uid, fixture) {
			return strictXCardTemporalSuccess, fmt.Errorf("%s returned invalid xCard address data", label)
		}
		return strictXCardTemporalSuccess, nil
	}
	if response.Status >= 400 && response.Status < 600 {
		if !strictCardConversionRequireTopLevelPrecondition(t, label, response, "supported-address-data-conversion") {
			return strictXCardTemporalRefusal, fmt.Errorf("%s returned an invalid top-level conversion refusal", label)
		}
		return strictXCardTemporalRefusal, nil
	}
	t.Errorf("%s: HTTP %d, want 207 or a 4xx/5xx supported-address-data-conversion refusal", label, response.Status)
	return strictXCardTemporalSuccess, fmt.Errorf("%s returned HTTP %d", label, response.Status)
}

func strictXCardTemporalRunFixture(ctx context.Context, t *harness.T, addressbook string, fixture strictXCardTemporalFixture, initialSource bool) error {
	uid := fmt.Sprintf("urn:caldavtest:xcard-temporal:%s:%x", fixture.name, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	source := strictXCardTemporalSource(uid, fixture)
	t.Fixtures.Track(path)
	created, err := t.Fixtures.Request(ctx, "PUT", path, source, map[string]string{"Content-Type": strictExtensionVCard4MediaType})
	if err != nil {
		return err
	}
	label := "19e.21e " + fixture.name + " source PUT"
	strictNoteStatus(t, label, created)
	if created.Status < 200 || created.Status >= 300 {
		t.Errorf("%s: HTTP %d, want 2xx for advertised valid text/vCard 4.0 storage", label, created.Status)
		return fmt.Errorf("%s returned HTTP %d", label, created.Status)
	}
	if initialSource {
		if err := strictXCardTemporalSourceGET(ctx, t, path, source, fixture); err != nil {
			return err
		}
	}
	outcome, err := strictXCardTemporalGET(ctx, t, path, uid, fixture)
	if err != nil {
		return err
	}
	if fixture.mismatch && outcome != strictXCardTemporalRefusal {
		t.Errorf("19e.21e %s: schema-mismatched year-only value returned successful xCard", fixture.name)
		return fmt.Errorf("%s has no schema-valid lossless xCard representation", fixture.name)
	}
	if !fixture.mismatch && outcome != strictXCardTemporalSuccess {
		t.Errorf("19e.21e %s: aligned valid control was refused instead of round-tripping", fixture.name)
		return fmt.Errorf("%s valid control was refused", fixture.name)
	}
	for _, report := range []string{"addressbook-query", "addressbook-multiget"} {
		reportOutcome, err := strictXCardTemporalREPORT(ctx, t, addressbook, path, uid, report, fixture)
		if err != nil {
			return err
		}
		if reportOutcome != outcome {
			t.Errorf("19e.21e %s: GET and %s outcomes differ", fixture.name, report)
			return fmt.Errorf("%s conversion outcomes differ", fixture.name)
		}
	}
	if fixture.mismatch {
		t.Notef("19e.21e %s: RFC 6350 year-only date has no RFC 6351 value-date representation; exact conversion refusal verified for GET, query, and multiget", fixture.name)
	} else {
		t.Notef("19e.21e %s: aligned temporal control round-tripped through GET, query, and multiget", fixture.name)
	}
	return strictXCardTemporalSourceGET(ctx, t, path, source, fixture)
}

func strictXCardTemporalRun(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-xcard-temporal")
	if err != nil {
		return err
	}
	formats, err := strictCardDataFormats(ctx, t, addressbook)
	if err != nil {
		return err
	}
	text4 := false
	xcard4 := false
	for _, format := range formats {
		if format.MediaType == "text/vcard" && format.Version == "4.0" {
			text4 = true
		}
		if format.MediaType == strictXCardConversionMediaType && format.Version == "4.0" {
			xcard4 = true
		}
	}
	if !text4 {
		return fmt.Errorf("address book does not advertise text/vCard 4.0 storage: %w", fixtures.ErrUnsupported)
	}
	if !xcard4 {
		return fmt.Errorf("address book does not advertise xCard 4.0: %w", fixtures.ErrUnsupported)
	}
	controls := 0
	refusals := 0
	for index, fixture := range strictXCardTemporalFixtures() {
		if err := strictXCardTemporalRunFixture(ctx, t, addressbook, fixture, index == 0); err != nil {
			return err
		}
		if fixture.mismatch {
			refusals++
		} else {
			controls++
		}
	}
	t.Notef("19e.21e validated %d aligned controls and %d year-only schema conflicts across GET, addressbook-query, and addressbook-multiget", controls, refusals)
	return nil
}

func registerStrictXCardTemporal(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-xcard-temporal",
		Cases: []harness.Case{
			{
				ID: strictXCardTemporalCaseID, Group: "strict-xcard-temporal", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: xcardRequired,
				Run: strictXCardTemporalRun,
			},
		},
	})
}
