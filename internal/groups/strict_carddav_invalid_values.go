package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictInvalidCardSpec struct {
	name     string
	category string
	lines    func(string) []string
}

type strictInvalidCardProbe struct {
	name     string
	version  string
	category string
	body     []byte
	baseline []byte
}

type strictInvalidCardAdaptive struct {
	fixture strictBoundaryFixture
	note    string
}

func strictInvalidCardLines(version, uid string, properties []string) []string {
	lines := []string{"BEGIN:VCARD", "VERSION:" + version, "UID:urn:uuid:" + uid}
	lines = append(lines, properties...)
	return append(lines, "END:VCARD")
}

func strictInvalidCardRequired(version string, includeN bool) []string {
	properties := []string{"FN:Alice Example"}
	if version == "3.0" && includeN {
		properties = append(properties, "N:Example;Alice;;;")
	}
	return properties
}

func strictInvalidCardStandard(version string, properties []string) func(string) []string {
	return func(uid string) []string {
		return strictInvalidCardLines(version, uid, properties)
	}
}

func strictInvalidCardWithProperties(version string, includeN bool, extra ...string) []string {
	return append(strictInvalidCardRequired(version, includeN), extra...)
}

func strictInvalidCardSpecs(version string) []strictInvalidCardSpec {
	specs := []strictInvalidCardSpec{
		{name: "missing-version", category: "required/version", lines: func(uid string) []string {
			lines := strictInvalidCardLines(version, uid, strictInvalidCardRequired(version, true))
			return append(lines[:1], lines[2:]...)
		}},
		{name: "missing-fn", category: "required/fn", lines: strictInvalidCardStandard(version, strictInvalidCardRequired(version, true)[1:])},
		{name: "n-six-fields", category: "structure", lines: strictInvalidCardStandard(version, []string{"FN:Alice Example", "N:A;B;C;D;E;F"})},
		{name: "adr-eight-fields", category: "structure", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "ADR:;;Street;Town;Region;12345;Country;Extra"))},
		{name: "org-unescaped-comma", category: "structure", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "ORG:ABC, Inc.;Division"))},
		{name: "language-parameter", category: "parameter", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "NOTE;LANGUAGE=en_US:Valid text"))},
		{name: "type-parameter-token", category: "parameter", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "TEL;TYPE=work image:+1-555-0100"))},
	}
	if version == "3.0" {
		return append(specs,
			strictInvalidCardSpec{name: "missing-n", category: "required/n", lines: strictInvalidCardStandard(version, []string{"FN:Alice Example"})},
			strictInvalidCardSpec{name: "bday-type-mismatch", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "BDAY;VALUE=date:1996-04-15T10:30:00Z"))},
			strictInvalidCardSpec{name: "bday-calendar", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "BDAY:1996-02-30"))},
			strictInvalidCardSpec{name: "rev-type-mismatch", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "REV;VALUE=date:1995-10-31T22:27:10Z"))},
			strictInvalidCardSpec{name: "class-token", category: "value", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "CLASS:PUBLIC PRIVATE"))},
			strictInvalidCardSpec{name: "tz-offset", category: "value", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "TZ:-24:00"))},
		)
	}
	v4 := []strictInvalidCardSpec{
		{name: "n-four-fields", category: "structure", lines: strictInvalidCardStandard(version, []string{"FN:Alice Example", "N:Too;Few;;"})},
		{name: "adr-six-fields", category: "structure", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "ADR:;;Street;Town;Region;12345"))},
		{name: "duplicate-version", category: "cardinality", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, true, "VERSION:4.0"))},
		{name: "version-moved", category: "required/version", lines: func(uid string) []string {
			return []string{"BEGIN:VCARD", "UID:urn:uuid:" + uid, "VERSION:4.0", "FN:Alice Example", "END:VCARD"}
		}},
		{name: "duplicate-n", category: "cardinality", lines: strictInvalidCardStandard(version, []string{"FN:Alice Example", "N:Example;Alice;;;", "N:Other;Alice;;;"})},
		{name: "duplicate-n-altid", category: "cardinality", lines: strictInvalidCardStandard(version, []string{"FN:Alice Example", "N;ALTID=one:Example;Alice;;;", "N;ALTID=two:Other;Alice;;;"})},
		{name: "duplicate-uid", category: "cardinality", lines: func(uid string) []string {
			return strictInvalidCardLines(version, uid, strictInvalidCardWithProperties(version, false, "UID:urn:uuid:"+uid))
		}},
		{name: "duplicate-bday", category: "cardinality", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "BDAY:19960415", "BDAY:19960416"))},
		{name: "duplicate-anniversary", category: "cardinality", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "ANNIVERSARY:19960415", "ANNIVERSARY:19960416"))},
		{name: "duplicate-gender", category: "cardinality", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "GENDER:M", "GENDER:F"))},
		{name: "duplicate-rev", category: "cardinality", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "REV:19951031T222710Z", "REV:19961022T140000Z"))},
		{name: "duplicate-kind", category: "cardinality", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "KIND:individual", "KIND:group"))},
		{name: "pref-zero", category: "parameter", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "TEL;PREF=0:+1-555-0100"))},
		{name: "pref-hundred-one", category: "parameter", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "TEL;PREF=101:+1-555-0100"))},
		{name: "pref-on-n", category: "parameter", lines: strictInvalidCardStandard(version, []string{"FN:Alice Example", "N;PREF=1:Example;Alice;;;"})},
		{name: "pid-on-n", category: "parameter", lines: strictInvalidCardStandard(version, []string{"FN:Alice Example", "N;PID=1.1:Example;Alice;;;"})},
		{name: "pid-zero-local", category: "parameter", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "TEL;PID=1.0:+1-555-0100", "CLIENTPIDMAP:1;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b"))},
		{name: "pid-without-map", category: "parameter", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "TEL;PID=9.1:+1-555-0100"))},
		{name: "clientpidmap-pid", category: "parameter", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "CLIENTPIDMAP;PID=1.1:1;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b"))},
		{name: "sort-as-count", category: "parameter", lines: strictInvalidCardStandard(version, []string{"FN:Alice Example", "N;SORT-AS=\"a,b,c,d,e,f\":Example;Alice;;;"})},
		{name: "clientpidmap-structure", category: "structure", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "CLIENTPIDMAP:1"))},
		{name: "clientpidmap-zero", category: "value", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "CLIENTPIDMAP:0;urn:uuid:3df403f4-5924-4bb7-b077-3c711d9eb34b"))},
		{name: "tel-uri-value", category: "value", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "TEL;VALUE=uri:+1-555-0100"))},
		{name: "boolean-value", category: "value", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "X-CALDAVTEST-BOOLEAN;VALUE=boolean:yes"))},
		{name: "integer-value", category: "value", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "X-CALDAVTEST-INTEGER;VALUE=integer:1.5"))},
		{name: "float-value", category: "value", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "X-CALDAVTEST-FLOAT;VALUE=float:1e3"))},
		{name: "language-value", category: "value", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "LANG;VALUE=language-tag:en_US"))},
		{name: "uid-uri-value", category: "value", lines: func(uid string) []string {
			lines := strictInvalidCardLines(version, uid, strictInvalidCardRequired(version, false))
			lines[2] = "UID;VALUE=uri:not-a-uri"
			return lines
		}},
		{name: "bday-extended", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "BDAY:1996-04-15"))},
		{name: "bday-reduced", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "BDAY:198504"))},
		{name: "bday-calendar", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "BDAY:19960230"))},
		{name: "bday-hour24", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "BDAY:T2400"))},
		{name: "bday-fraction", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "BDAY:T102200.5"))},
		{name: "anniversary-expanded", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "ANNIVERSARY:+019960415"))},
		{name: "rev-reduced", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "REV:19961022T1400Z"))},
		{name: "rev-truncated", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "REV:--1022T140000Z"))},
		{name: "rev-offset", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "REV:19961022T140000+2460"))},
		{name: "bday-list", category: "temporal", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "BDAY:19960415,19960416"))},
		{name: "kind-empty", category: "kind", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "KIND:"))},
		{name: "kind-token", category: "kind", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "KIND:individual group"))},
		{name: "gender-sex", category: "gender", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "GENDER:X"))},
		{name: "gender-fields", category: "gender", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "GENDER:M;identity;extra"))},
		{name: "tz-offset", category: "value", lines: strictInvalidCardStandard(version, strictInvalidCardWithProperties(version, false, "TZ;VALUE=utc-offset:-2460"))},
	}
	return append(specs, v4...)
}

func strictInvalidCardBody(lines []string) []byte {
	var folded []string
	for _, line := range lines {
		folded = append(folded, strictPayloadFoldLine(line, 75, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictInvalidCardProbes(version string, uid func(string) string) []strictInvalidCardProbe {
	prefix := "v" + strings.ReplaceAll(version, ".", "") + "-"
	specs := strictInvalidCardSpecs(version)
	probes := make([]strictInvalidCardProbe, 0, len(specs))
	for _, spec := range specs {
		name := prefix + spec.name
		unique := uid(name)
		baseline := strictInvalidCardBody(strictInvalidCardLines(version, unique, strictInvalidCardRequired(version, true)))
		probes = append(probes, strictInvalidCardProbe{name: name, version: version, category: spec.category, body: strictInvalidCardBody(spec.lines(unique)), baseline: baseline})
	}
	return probes
}

func strictInvalidCardControls(version string, uid func(string) string) []strictBoundaryFixture {
	selected := map[string]bool{
		"minimal": true, "cardinality": true, "extensions": true,
		"temporal-date": true, "temporal-date-time": true,
		"temporal-complete": true, "temporal-reduced": true, "temporal-truncated": true, "temporal-text": true,
	}
	var controls []strictBoundaryFixture
	for _, fixture := range strictBoundaryFixtures(version, uid) {
		name := strings.TrimPrefix(fixture.name, "v30-")
		name = strings.TrimPrefix(name, "v40-")
		if selected[name] {
			fixture.name = "control-" + fixture.name
			controls = append(controls, fixture)
		}
	}
	if version == "3.0" {
		name := "control-v30-temporal-basic"
		body := strictInvalidCardBody(strictInvalidCardLines(version, uid(name), strictInvalidCardWithProperties(version, true, "BDAY:19960415", "REV:19960811T123456,33Z")))
		controls = append(controls, strictBoundaryFixture{name: name, version: version, body: body})
	}
	if version == "4.0" {
		for _, kind := range []string{"group", "org", "location", "x-local"} {
			name := "control-v40-kind-" + kind
			body := strictInvalidCardBody(strictInvalidCardLines(version, uid(name), []string{"FN:Alice Example", "KIND:" + kind}))
			controls = append(controls, strictBoundaryFixture{name: name, version: version, body: body})
		}
		for _, gender := range []string{"M", "F", "O", "N", "U", "", "m"} {
			name := "control-v40-gender-" + gender
			if gender == "" {
				name = "control-v40-gender-empty"
			}
			body := strictInvalidCardBody(strictInvalidCardLines(version, uid(name), []string{"FN:Alice Example", "GENDER:" + gender}))
			controls = append(controls, strictBoundaryFixture{name: name, version: version, body: body})
		}
	}
	return controls
}

func strictInvalidCardAdaptiveProbes(version string, uid func(string) string) []strictInvalidCardAdaptive {
	prefix := "v" + strings.ReplaceAll(version, ".", "") + "-"
	ianaName := "adaptive-" + prefix + "iana"
	duplicateName := "adaptive-" + prefix + "duplicate"
	probes := []strictInvalidCardAdaptive{
		{fixture: strictBoundaryFixture{name: ianaName, version: version, body: strictInvalidCardBody(strictInvalidCardLines(version, uid(ianaName), strictInvalidCardWithProperties(version, true, "CALDAVTEST-UNREGISTERED;X-CALDAVTEST-PARAM=token:value")))}, note: "unregistered IANA property"},
		{fixture: strictBoundaryFixture{name: duplicateName, version: version, body: strictInvalidCardBody(strictInvalidCardLines(version, uid(duplicateName), strictInvalidCardWithProperties(version, true, "TEL;TYPE=WORK:+1-555-0100", "TEL;TYPE=WORK:+1-555-0100")))}, note: "SHOULD-NOT exact duplication"},
	}
	if version == "4.0" {
		name := "adaptive-v40-kind-iana"
		probes = append(probes, strictInvalidCardAdaptive{fixture: strictBoundaryFixture{name: name, version: version, body: strictInvalidCardBody(strictInvalidCardLines(version, uid(name), []string{"FN:Alice Example", "KIND:caldavtest-unregistered"}))}, note: "unregistered IANA KIND value"})
	}
	if version == "3.0" {
		for _, probe := range []struct{ name, note string }{
			{"n-four-fields", "RFC 2426 n-value ABNF allows 1-5 components; servers differ on shorter N values"},
			{"adr-six-fields", "RFC 2426 adr-value ABNF allows 1-7 components; servers differ on shorter ADR values"},
		} {
			name := "adaptive-v30-" + probe.name
			properties := []string{"FN:Alice Example", "N:Too;Few;;"}
			if probe.name == "adr-six-fields" {
				properties = strictInvalidCardWithProperties(version, true, "ADR:;;Street;Town;Region;12345")
			}
			probes = append(probes, strictInvalidCardAdaptive{fixture: strictBoundaryFixture{name: name, version: version, body: strictInvalidCardBody(strictInvalidCardLines(version, uid(name), properties))}, note: probe.note})
		}
	}
	return probes
}

func strictInvalidCardRunProbe(ctx context.Context, t *harness.T, addressbook string, probe strictInvalidCardProbe) error {
	label := "19e.15 " + probe.name
	createPath := fixtures.JoinPath(addressbook, probe.name+"-create.vcf")
	resp, err := strictBoundaryPut(ctx, t, createPath, probe.version, probe.body)
	if err != nil {
		return err
	}
	strictMalformedCardRejection(t, label+" create", resp)
	created, err := strictPayloadCardGET(ctx, t, createPath, probe.version)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" create GET", created)
	if created.Status != 404 {
		t.Errorf("%s create: target GET returned HTTP %d, want 404", label, created.Status)
	}
	overwritePath := fixtures.JoinPath(addressbook, probe.name+"-overwrite.vcf")
	baseline, err := strictBoundaryPut(ctx, t, overwritePath, probe.version, probe.baseline)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" baseline PUT", baseline, 200, 201, 204) {
		return fmt.Errorf("%s baseline PUT returned HTTP %d", label, baseline.Status)
	}
	resp, err = strictBoundaryPut(ctx, t, overwritePath, probe.version, probe.body)
	if err != nil {
		return err
	}
	strictMalformedCardRejection(t, label+" overwrite", resp)
	stored, err := strictPayloadCardGET(ctx, t, overwritePath, probe.version)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" overwrite GET", stored)
	if stored.Status != 200 {
		t.Errorf("%s overwrite: source GET returned HTTP %d, want 200", label, stored.Status)
	} else {
		strictBoundaryCompare(t, label+" preserved baseline", probe.baseline, stored.Body, probe.version)
	}
	return nil
}

func strictInvalidCardRunControl(ctx context.Context, t *harness.T, addressbook string, fixture strictBoundaryFixture) error {
	label := "19e.15 valid control " + fixture.name
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	resp, err := strictBoundaryPut(ctx, t, path, fixture.version, fixture.body)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" PUT", resp, 200, 201, 204) {
		return fmt.Errorf("%s PUT returned HTTP %d", label, resp.Status)
	}
	stored, err := strictPayloadCardGET(ctx, t, path, fixture.version)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" GET", stored, 200) {
		return fmt.Errorf("%s GET returned HTTP %d", label, stored.Status)
	}
	strictBoundaryCompare(t, label+" semantic GET", fixture.body, stored.Body, fixture.version)
	strictPayloadAuditCardOutput(t, label+" output", fixture.version, stored.Body)
	return nil
}

func strictInvalidCardRunAdaptive(ctx context.Context, t *harness.T, addressbook string, probe strictInvalidCardAdaptive) error {
	fixture := probe.fixture
	label := "19e.15 adaptive " + fixture.name
	path := fixtures.JoinPath(addressbook, fixture.name+".vcf")
	resp, err := strictBoundaryPut(ctx, t, path, fixture.version, fixture.body)
	if err != nil {
		return err
	}
	if resp.Status >= 200 && resp.Status < 300 {
		if !strictExpectStatus(t, label+" PUT", resp, 200, 201, 204) {
			return fmt.Errorf("%s PUT returned HTTP %d", label, resp.Status)
		}
		stored, err := strictPayloadCardGET(ctx, t, path, fixture.version)
		if err != nil {
			return err
		}
		if !strictExpectStatus(t, label+" GET", stored, 200) {
			return fmt.Errorf("%s GET returned HTTP %d", label, stored.Status)
		}
		strictBoundaryCompare(t, label+" semantic GET", fixture.body, stored.Body, fixture.version)
		strictPayloadAuditCardOutput(t, label+" output", fixture.version, stored.Body)
		t.Notef("%s: %s accepted and preserved; recorded separately from MUST-level failures", label, probe.note)
		return nil
	}
	if resp.Status >= 400 && resp.Status < 600 {
		strictMalformedCardRejection(t, label+" PUT", resp)
		stored, err := strictPayloadCardGET(ctx, t, path, fixture.version)
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" rejected GET", stored)
		if stored.Status != 404 {
			t.Errorf("%s rejected target GET returned HTTP %d, want 404", label, stored.Status)
		}
		t.Notef("%s: %s rejected with HTTP %d; outcome recorded separately", label, probe.note, resp.Status)
		return nil
	}
	strictNoteStatus(t, label+" PUT", resp)
	t.Errorf("%s: PUT returned HTTP %d, want 2xx or adaptive 4xx/5xx", label, resp.Status)
	return fmt.Errorf("%s returned HTTP %d", label, resp.Status)
}

func strictRunInvalidCardValues(ctx context.Context, t *harness.T) error {
	addressbook := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "strict-carddav-invalid-values"), "/")
	resp, err := t.Fixtures.Request(ctx, "MKCOL", addressbook, dav.MkcolAddressbookBody("strict-carddav-invalid-values"), nil)
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		return fmt.Errorf("address book invalid-value fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("address book invalid-value MKCOL returned HTTP %d", resp.Status)
	}
	t.Fixtures.Track(addressbook)
	versions, err := strictNonstandardAddressDataVersions(ctx, t, addressbook)
	if err != nil {
		return err
	}
	uid := func(name string) string {
		return fmt.Sprintf("%016x%016x", t.Fixtures.RNG().Uint64(), t.Fixtures.RNG().Uint64())
	}
	for _, version := range versions {
		for _, control := range strictInvalidCardControls(version, uid) {
			if err := strictInvalidCardRunControl(ctx, t, addressbook, control); err != nil {
				return err
			}
		}
		for _, probe := range strictInvalidCardProbes(version, uid) {
			if err := strictInvalidCardRunProbe(ctx, t, addressbook, probe); err != nil {
				return err
			}
		}
		for _, probe := range strictInvalidCardAdaptiveProbes(version, uid) {
			if err := strictInvalidCardRunAdaptive(ctx, t, addressbook, probe); err != nil {
				return err
			}
		}
	}
	return nil
}

func registerStrictInvalidCardValues(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-invalid-values",
		Cases: []harness.Case{
			{
				ID: "19e.15-carddav-invalid-values", Group: "strict-carddav-invalid-values", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunInvalidCardValues,
			},
		},
	})
}
