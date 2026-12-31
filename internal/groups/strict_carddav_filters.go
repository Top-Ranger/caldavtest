package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictCardFilterProperty struct {
	Name       string
	Group      string
	Parameters [][2]string
	Value      string
}

type strictCardFilterCard struct {
	Name       string
	FN         string
	Properties []strictCardFilterProperty
}

type strictCardFilterProbe struct {
	name   string
	filter string
	want   []string
}

func strictCardFilterCards() []strictCardFilterCard {
	return []strictCardFilterCard{
		{
			Name: "alpha", FN: "Alpha Example",
			Properties: []strictCardFilterProperty{
				{Name: "EMAIL", Parameters: [][2]string{{"TYPE", "HOME"}}, Value: "shared@example.com"},
				{Name: "EMAIL", Parameters: [][2]string{{"TYPE", "WORK"}}, Value: "alpha@work.example"},
				{Name: "TEL", Parameters: [][2]string{{"TYPE", "WORK"}}, Value: "+111"},
				{Name: "TEL", Group: "X-ABC", Parameters: [][2]string{{"TYPE", "WORK"}}, Value: "+999"},
				{Name: "NICKNAME", Value: "Al"},
			},
		},
		{
			Name: "beta", FN: "Beta Example",
			Properties: []strictCardFilterProperty{
				{Name: "EMAIL", Parameters: [][2]string{{"TYPE", "HOME,INTERNET"}}, Value: "beta@example.com"},
				{Name: "EMAIL", Value: "beta@other.example"},
				{Name: "TEL", Parameters: [][2]string{{"TYPE", "HOME"}}, Value: "+222"},
				{Name: "NICKNAME", Value: "Be"},
			},
		},
		{
			Name: "gamma", FN: "Gamma Example",
			Properties: []strictCardFilterProperty{
				{Name: "EMAIL", Parameters: [][2]string{{"TYPE", "WORK"}}, Value: "gamma@work.example"},
				{Name: "EMAIL", Parameters: [][2]string{{"TYPE", "WORK"}}, Value: "gamma@second.example"},
				{Name: "TEL", Value: "+333"},
				{Name: "TEL", Group: "X-ABC", Parameters: [][2]string{{"TYPE", "HOME"}}, Value: "+888"},
			},
		},
		{
			Name: "delta", FN: "Delta",
			Properties: []strictCardFilterProperty{
				{Name: "TEL", Parameters: [][2]string{{"TYPE", "WORK"}}, Value: "+444"},
				{Name: "TEL", Group: "X-ABC-1", Parameters: [][2]string{{"TYPE", "WORK"}}, Value: "+777"},
				{Name: "NICKNAME", Value: "De"},
			},
		},
		{
			Name: "epsilon", FN: "Epsilon Example",
			Properties: []strictCardFilterProperty{
				{Name: "EMAIL", Parameters: [][2]string{{"TYPE", "WORK"}}, Value: "shared@example.com"},
				{Name: "TEL", Group: "X-ABC-2", Parameters: [][2]string{{"TYPE", "WORK"}}, Value: "+555"},
				{Name: "NICKNAME", Value: "Ee"},
			},
		},
	}
}

func strictCardFilterPropertyLine(property strictCardFilterProperty, version string) string {
	name := property.Name
	if property.Group != "" {
		name = property.Group + "." + name
	}
	var line strings.Builder
	line.WriteString(name)
	for _, parameter := range property.Parameters {
		line.WriteString(";" + parameter[0] + "=" + parameter[1])
	}
	value := property.Value
	if version == "4.0" && property.Name == "TEL" && !strings.HasPrefix(strings.ToLower(value), "tel:") {
		value = "tel:" + value
	}
	line.WriteString(":" + value)
	return line.String()
}

func strictCardFilterCardBody(version, uid string, card strictCardFilterCard) []byte {
	lines := []string{"BEGIN:VCARD", "VERSION:" + version, "UID:" + uid, "FN:" + card.FN, "N:Example;Card;;;"}
	for _, property := range card.Properties {
		lines = append(lines, strictCardFilterPropertyLine(property, version))
	}
	lines = append(lines, "END:VCARD")
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictCardFilterProbes() []strictCardFilterProbe {
	return []strictCardFilterProbe{
		{name: "match-equals", filter: `<C:filter><C:prop-filter name="FN"><C:text-match match-type="equals">Alpha Example</C:text-match></C:prop-filter></C:filter>`, want: []string{"alpha"}},
		{name: "match-contains", filter: `<C:filter><C:prop-filter name="FN"><C:text-match match-type="contains">Example</C:text-match></C:prop-filter></C:filter>`, want: []string{"alpha", "beta", "gamma", "epsilon"}},
		{name: "match-starts-with", filter: `<C:filter><C:prop-filter name="FN"><C:text-match match-type="starts-with">Alpha</C:text-match></C:prop-filter></C:filter>`, want: []string{"alpha"}},
		{name: "match-ends-with", filter: `<C:filter><C:prop-filter name="FN"><C:text-match match-type="ends-with">Example</C:text-match></C:prop-filter></C:filter>`, want: []string{"alpha", "beta", "gamma", "epsilon"}},
		{name: "default-match-type", filter: `<C:filter><C:prop-filter name="FN"><C:text-match>Example</C:text-match></C:prop-filter></C:filter>`, want: []string{"alpha", "beta", "gamma", "epsilon"}},
		{name: "negate-contains", filter: `<C:filter><C:prop-filter name="FN"><C:text-match match-type="contains" negate-condition="yes">Example</C:text-match></C:prop-filter></C:filter>`, want: []string{"delta"}},
		{name: "negate-equals", filter: `<C:filter><C:prop-filter name="FN"><C:text-match match-type="equals" negate-condition="yes">Alpha Example</C:text-match></C:prop-filter></C:filter>`, want: []string{"beta", "gamma", "delta", "epsilon"}},
		{name: "explicit-negate-no", filter: `<C:filter><C:prop-filter name="FN"><C:text-match match-type="contains" negate-condition="no">Example</C:text-match></C:prop-filter></C:filter>`, want: []string{"alpha", "beta", "gamma", "epsilon"}},
		{name: "default-top-anyof", filter: `<C:filter><C:prop-filter name="FN"><C:text-match match-type="equals">Alpha Example</C:text-match></C:prop-filter><C:prop-filter name="NICKNAME"><C:text-match match-type="equals">Be</C:text-match></C:prop-filter></C:filter>`, want: []string{"alpha", "beta"}},
		{name: "explicit-top-anyof", filter: `<C:filter test="anyof"><C:prop-filter name="FN"><C:text-match match-type="equals">Alpha Example</C:text-match></C:prop-filter><C:prop-filter name="NICKNAME"><C:text-match match-type="equals">Be</C:text-match></C:prop-filter></C:filter>`, want: []string{"alpha", "beta"}},
		{name: "top-allof", filter: `<C:filter test="allof"><C:prop-filter name="FN"><C:text-match match-type="contains">Example</C:text-match></C:prop-filter><C:prop-filter name="EMAIL"/></C:filter>`, want: []string{"alpha", "beta", "gamma", "epsilon"}},
		{name: "top-allof-missing-nickname", filter: `<C:filter test="allof"><C:prop-filter name="FN"><C:text-match match-type="contains">Example</C:text-match></C:prop-filter><C:prop-filter name="NICKNAME"><C:is-not-defined/></C:prop-filter></C:filter>`, want: []string{"gamma"}},
		{name: "top-allof-impossible", filter: `<C:filter test="allof"><C:prop-filter name="FN"><C:text-match match-type="equals">Alpha Example</C:text-match></C:prop-filter><C:prop-filter name="FN"><C:text-match match-type="equals">Beta Example</C:text-match></C:prop-filter></C:filter>`},
		{name: "empty-prop-filter", filter: `<C:filter><C:prop-filter name="EMAIL"/></C:filter>`, want: []string{"alpha", "beta", "gamma", "epsilon"}},
		{name: "property-is-not-defined", filter: `<C:filter><C:prop-filter name="EMAIL"><C:is-not-defined/></C:prop-filter></C:filter>`, want: []string{"delta"}},
		{name: "group-any", filter: `<C:filter><C:prop-filter name="TEL"/></C:filter>`, want: []string{"alpha", "beta", "gamma", "delta", "epsilon"}},
		{name: "group-exact", filter: `<C:filter><C:prop-filter name="X-ABC.TEL"/></C:filter>`, want: []string{"alpha", "gamma"}},
		{name: "group-exact-absent", filter: `<C:filter><C:prop-filter name="X-ABC.TEL"><C:is-not-defined/></C:prop-filter></C:filter>`, want: []string{"beta", "delta", "epsilon"}},
		{name: "param-empty", filter: `<C:filter><C:prop-filter name="EMAIL"><C:param-filter name="TYPE"/></C:prop-filter></C:filter>`, want: []string{"alpha", "beta", "gamma", "epsilon"}},
		{name: "param-absent-requires-parent", filter: `<C:filter><C:prop-filter name="EMAIL"><C:param-filter name="TYPE"><C:is-not-defined/></C:param-filter></C:prop-filter></C:filter>`, want: []string{"beta"}},
		{name: "nickname-exists", filter: `<C:filter><C:prop-filter name="NICKNAME"/></C:filter>`, want: []string{"alpha", "beta", "delta", "epsilon"}},
		{name: "nickname-absent", filter: `<C:filter><C:prop-filter name="NICKNAME"><C:is-not-defined/></C:prop-filter></C:filter>`, want: []string{"gamma"}},
		{name: "param-text-work", filter: `<C:filter><C:prop-filter name="EMAIL"><C:param-filter name="TYPE"><C:text-match match-type="contains">WORK</C:text-match></C:param-filter></C:prop-filter></C:filter>`, want: []string{"alpha", "gamma", "epsilon"}},
		{name: "param-multi-value", filter: `<C:filter><C:prop-filter name="EMAIL"><C:param-filter name="TYPE"><C:text-match match-type="contains">INTERNET</C:text-match></C:param-filter></C:prop-filter></C:filter>`, want: []string{"beta"}},
		{name: "param-negated", filter: `<C:filter><C:prop-filter name="EMAIL"><C:param-filter name="TYPE"><C:text-match match-type="contains" negate-condition="yes">WORK</C:text-match></C:param-filter></C:prop-filter></C:filter>`, want: []string{"alpha", "beta"}},
		{name: "prop-default-anyof", filter: `<C:filter><C:prop-filter name="EMAIL"><C:text-match match-type="equals">shared@example.com</C:text-match><C:param-filter name="TYPE"><C:text-match match-type="contains">WORK</C:text-match></C:param-filter></C:prop-filter></C:filter>`, want: []string{"alpha", "gamma", "epsilon"}},
		{name: "prop-explicit-anyof", filter: `<C:filter><C:prop-filter name="EMAIL" test="anyof"><C:text-match match-type="equals">shared@example.com</C:text-match><C:param-filter name="TYPE"><C:text-match match-type="contains">WORK</C:text-match></C:param-filter></C:prop-filter></C:filter>`, want: []string{"alpha", "gamma", "epsilon"}},
		{name: "prop-allof-same-property", filter: `<C:filter><C:prop-filter name="EMAIL" test="allof"><C:text-match match-type="equals">shared@example.com</C:text-match><C:param-filter name="TYPE"><C:text-match match-type="contains">WORK</C:text-match></C:param-filter></C:prop-filter></C:filter>`, want: []string{"epsilon"}},
		{name: "missing-text", filter: `<C:filter><C:prop-filter name="NICKNAME"><C:text-match match-type="equals">Nobody</C:text-match></C:prop-filter></C:filter>`},
	}
}

func strictCardFilterQuery(filter string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/><C:address-data/></D:prop>` + filter + `</C:addressbook-query>`)
}

func strictRunCardFilters(ctx context.Context, t *harness.T) error {
	addressbook, err := strictCardReportCreateAddressbook(ctx, t, "strict-carddav-filters")
	if err != nil {
		return err
	}
	version, err := strictCardReportVersion(ctx, t, addressbook)
	if err != nil {
		return err
	}
	paths := map[string]string{}
	for _, card := range strictCardFilterCards() {
		random := t.Fixtures.RNG().Uint64()
		uid := fmt.Sprintf("strict-card-filter-%s-%x@caldavtest.local", card.Name, random)
		if version == "4.0" {
			uid = fmt.Sprintf("urn:caldavtest:card-filter:%s-%x", card.Name, random)
		}
		path := fixtures.JoinPath(addressbook, card.Name+".vcf")
		contentType := strictExtensionVCard3MediaType
		if version == "4.0" {
			contentType = strictExtensionVCard4MediaType
		}
		if _, err := strictExtensionPutAccept(ctx, t, path, contentType, "text/vcard; version="+version, strictCardFilterCardBody(version, uid, card), "CardDAV filter fixture "+card.Name); err != nil {
			return err
		}
		paths[card.Name] = path
	}
	for _, probe := range strictCardFilterProbes() {
		want := make([]string, 0, len(probe.want))
		for _, name := range probe.want {
			path, present := paths[name]
			if !present {
				return fmt.Errorf("filter probe %s references unknown fixture %s", probe.name, name)
			}
			want = append(want, path)
		}
		if _, err := strictCollationReport(ctx, t, addressbook, strictCardFilterQuery(probe.filter), want, "CardDAV filter "+probe.name); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictCardFilters(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-filters",
		Cases: []harness.Case{
			{
				ID: "19e.6-carddav-filter-semantics", Group: "strict-carddav-filters", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunCardFilters,
			},
		},
	})
}
