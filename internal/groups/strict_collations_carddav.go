package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictCollationCardProbes(includeOctet bool) []strictCollationProbe {
	probes := []strictCollationProbe{
		{name: "ascii-equals-fold", collation: strictCollationASCII, matchType: "equals", values: []string{"CaseTest"}, query: "casetest", wantMatch: true},
		{name: "ascii-equals-substring-negative", collation: strictCollationASCII, matchType: "equals", values: []string{"CaseTest Event"}, query: "casetest"},
		{name: "ascii-contains-multiple", collation: strictCollationASCII, matchType: "contains", values: []string{"CaseTest Event", "CaseTest Other"}, query: "casetest", wantMatch: true},
		{name: "ascii-contains-missing-negative", collation: strictCollationASCII, matchType: "contains", values: []string{"CaseTest"}, query: "missing"},
		{name: "ascii-starts-with", collation: strictCollationASCII, matchType: "starts-with", values: []string{"CaseTest Event"}, query: "casetest", wantMatch: true},
		{name: "ascii-starts-with-negative", collation: strictCollationASCII, matchType: "starts-with", values: []string{"Event CaseTest"}, query: "casetest"},
		{name: "ascii-ends-with", collation: strictCollationASCII, matchType: "ends-with", values: []string{"Event CaseTest"}, query: "casetest", wantMatch: true, suffixMarker: true},
		{name: "ascii-ends-with-negative", collation: strictCollationASCII, matchType: "ends-with", values: []string{"CaseTest Event"}, query: "casetest", suffixMarker: true},
		{name: "ascii-non-ascii-negative", collation: strictCollationASCII, matchType: "contains", values: []string{"Äpfel"}, query: "äPFEL"},
		{name: "unicode-equals-fold", collation: strictCollationUnicode, matchType: "equals", values: []string{"Äpfel"}, query: "äPFEL", wantMatch: true},
		{name: "unicode-contains-decomposition", collation: strictCollationUnicode, matchType: "contains", values: []string{"Ä"}, query: "A\u0308", wantMatch: true},
		{name: "unicode-contains-missing-negative", collation: strictCollationUnicode, matchType: "contains", values: []string{"Äpfel"}, query: "missing"},
		{name: "unicode-titlecase-01c5", collation: strictCollationUnicode, matchType: "equals", values: []string{"Ǆ"}, query: "ǅ", wantMatch: true, cdata: true},
		{name: "unicode-titlecase-01c6", collation: strictCollationUnicode, matchType: "equals", values: []string{"Ǆ"}, query: "ǆ", wantMatch: true},
		{name: "unicode-decomposed-negative", collation: strictCollationUnicode, matchType: "equals", values: []string{"Ǆ"}, query: "Dz\u030c"},
		{name: "unicode-decomposed-upper-negative", collation: strictCollationUnicode, matchType: "equals", values: []string{"Ǆ"}, query: "DZ\u030c"},
		{name: "unicode-starts-with-fold", collation: strictCollationUnicode, matchType: "starts-with", values: []string{"Äpfel"}, query: "ä", wantMatch: true},
		{name: "unicode-ends-with-fold", collation: strictCollationUnicode, matchType: "ends-with", values: []string{"Äpfel"}, query: "PFEL", wantMatch: true, suffixMarker: true},
		{name: "default-absent-unicode", matchType: "contains", values: []string{"Äpfel"}, query: "äPFEL", wantMatch: true},
		{name: "default-explicit-unicode", collation: strictCollationDefault, matchType: "equals", values: []string{"Äpfel"}, query: "äPFEL", wantMatch: true},
		{name: "default-collation-and-match-type-omitted", values: []string{"Äpfel Event"}, query: "äPFEL", wantMatch: true},
	}
	if includeOctet {
		probes = append(probes,
			strictCollationProbe{name: "octet-equals-exact", collation: strictCollationOctet, matchType: "equals", values: []string{"CaseTest"}, query: "CaseTest", wantMatch: true},
			strictCollationProbe{name: "octet-equals-case-negative", collation: strictCollationOctet, matchType: "equals", values: []string{"CaseTest"}, query: "casetest"},
		)
	}
	return probes
}

func strictCollationCardBody(version, uid, fn string) []byte {
	return []byte("BEGIN:VCARD\r\nVERSION:" + version + "\r\nUID:" + uid + "\r\nFN:" + fn + "\r\nN:Collation;Test;;;\r\nEND:VCARD\r\n")
}

func strictCollationCardQuery(collation, matchType, query string, cdata bool) []byte {
	filter := `<C:prop-filter name="FN"><C:text-match` + strictCollationAttribute(collation) + strictCollationMatchAttribute(matchType) + `>` + strictCollationXMLText(query, cdata) + `</C:text-match></C:prop-filter>`
	return dav.AddressbookQueryBody(filter)
}

func strictRunCollationCardProbe(ctx context.Context, t *harness.T, addressbook, version string, probeIndex int, probe strictCollationProbe) error {
	marker := strictCollationMarker("ab", probeIndex)
	paths := make([]string, 0, len(probe.values))
	values := make([]string, 0, len(probe.values))
	for valueIndex, value := range probe.values {
		fn := strictCollationProbeValue(probe, marker, value)
		random := t.Fixtures.RNG().Uint64()
		uid := fmt.Sprintf("strict-collation-card-%02d-%02d-%x@caldavtest.local", probeIndex, valueIndex, random)
		if version == "4.0" {
			uid = fmt.Sprintf("urn:caldavtest:collation:%02d-%02d-%x", probeIndex, valueIndex, random)
		}
		path := fixtures.JoinPath(addressbook, fmt.Sprintf("probe-%02d-%02d.vcf", probeIndex, valueIndex))
		contentType := strictExtensionVCard3MediaType
		if version == "4.0" {
			contentType = strictExtensionVCard4MediaType
		}
		if _, err := strictExtensionPutAccept(ctx, t, path, contentType, "text/vcard; version="+version, strictCollationCardBody(version, uid, fn), "CardDAV collation fixture "+probe.name); err != nil {
			return err
		}
		paths = append(paths, path)
		values = append(values, fn)
	}
	if !probe.wantMatch {
		for i, path := range paths {
			body := strictCollationCardQuery(strictCollationUnicode, "equals", values[i], false)
			if _, err := strictCollationReport(ctx, t, addressbook, body, []string{path}, "CardDAV collation "+probe.name+" exact-unicode control"); err != nil {
				return err
			}
		}
	}
	query := strictCollationProbeQuery(probe, marker)
	body := strictCollationCardQuery(probe.collation, probe.matchType, query, probe.cdata)
	want := []string{}
	if probe.wantMatch {
		want = paths
	}
	_, err := strictCollationReport(ctx, t, addressbook, body, want, "CardDAV collation "+probe.name)
	return err
}

func strictRunCollationCardDAV(ctx context.Context, t *harness.T) error {
	addressbook := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "strict-collations-carddav"), "/")
	resp, err := t.Fixtures.Request(ctx, "MKCOL", addressbook, dav.MkcolAddressbookBody("strict-collations-carddav"), nil)
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
		return fmt.Errorf("address book collation fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("address book collation MKCOL returned HTTP %d", resp.Status)
	}
	t.Fixtures.Track(addressbook)
	versions, err := strictNonstandardAddressDataVersions(ctx, t, addressbook)
	if err != nil {
		return err
	}
	version := versions[0]
	collations, err := strictCollationSet(ctx, t, addressbook, carddavNamespace, "CardDAV collations")
	if err != nil {
		return err
	}
	strictCollationRequire(t, "CardDAV collations", collations, strictCollationASCII, strictCollationUnicode)
	includeOctet := collations[strictCollationOctet]
	if !includeOctet {
		t.Notef("optional CardDAV i;octet vectors skipped: collation is not advertised")
	}
	for i, probe := range strictCollationCardProbes(includeOctet) {
		if err := strictRunCollationCardProbe(ctx, t, addressbook, version, i, probe); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictCollationCardDAV(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-collations-carddav",
		Cases: []harness.Case{
			{
				ID: "19d.32b-carddav-mandatory-collations", Group: "strict-collations-carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunCollationCardDAV,
			},
		},
	})
}
