package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/harness"
)

type strictCardUnsupportedProbe struct {
	name       string
	query      []byte
	element    string
	filterName string
	optional   bool
	collation  bool
}

func strictCardUnsupportedCollation(t *harness.T, advertised map[string]bool) string {
	candidates := []string{"i;caldavtest-unsupported", "i;caldavtest-unsupported-2"}
	for _, candidate := range candidates {
		if !advertised[candidate] && strictCollationIdentifierSyntaxValid(candidate) {
			return candidate
		}
	}
	for {
		candidate := fmt.Sprintf("i;caldavtest-unsupported-%x", t.Fixtures.RNG().Uint64())
		if !advertised[candidate] && strictCollationIdentifierSyntaxValid(candidate) {
			return candidate
		}
	}
}

func strictCardUnsupportedProbes(collation string) []strictCardUnsupportedProbe {
	return []strictCardUnsupportedProbe{
		{
			name: "nonstandard-property", element: "prop-filter", filterName: "X-CALDAVTEST-FILTER", optional: true,
			query: strictCardNegativeQuery(`<C:filter><C:prop-filter name="X-CALDAVTEST-FILTER"><C:text-match match-type="equals">needle</C:text-match></C:prop-filter></C:filter>`, ""),
		},
		{
			name: "nonstandard-parameter", element: "param-filter", filterName: "X-CALDAVTEST-PARAM", optional: true,
			query: strictCardNegativeQuery(`<C:filter><C:prop-filter name="EMAIL"><C:param-filter name="X-CALDAVTEST-PARAM"><C:text-match match-type="equals">needle</C:text-match></C:param-filter></C:prop-filter></C:filter>`, ""),
		},
		{
			name: "unsupported-collation", collation: true,
			query: strictCardNegativeQuery(`<C:filter><C:prop-filter name="FN"><C:text-match match-type="contains" collation="`+collation+`">Limit</C:text-match></C:prop-filter></C:filter>`, ""),
		},
		{
			name: "wildcard-collation", collation: true,
			query: strictCardNegativeQuery(`<C:filter><C:prop-filter name="FN"><C:text-match match-type="contains" collation="i;*">Limit</C:text-match></C:prop-filter></C:filter>`, ""),
		},
	}
}

func strictCardNoteUnsupportedFilter(t *harness.T, label string, precondition *strictXMLNode, element, name string) {
	if precondition == nil {
		return
	}
	if len(precondition.Children) == 0 {
		t.Notef("SHOULD: %s omitted the unsupported %s element", label, element)
		return
	}
	for _, child := range precondition.Children {
		if child.Name.Space == carddavNamespace && child.Name.Local == element && strings.EqualFold(strictXMLAttr(child, "", "name"), name) {
			return
		}
	}
	t.Notef("SHOULD: %s did not identify unsupported %s %s", label, element, name)
}

func strictRunCardUnsupportedProbe(ctx context.Context, t *harness.T, fixture *strictCardNegativeFixture, probe strictCardUnsupportedProbe) error {
	resp, err := strictCardNegativeReport(ctx, t, fixture, probe.query)
	if err != nil {
		return err
	}
	label := "CardDAV unsupported " + probe.name
	if probe.optional && resp.Status == 207 {
		strictCardMultigetValidate(t, label+" supported optional profile", resp, []strictCardMultigetExpectation{{Path: fixture.Extension.Path, FN: fixture.Extension.FN, Success: true}})
		t.Notef("%s: server supports the optional filter; rejection variant not applicable", label)
		return nil
	}
	if resp.Status >= 200 && resp.Status < 300 {
		t.Errorf("%s: status %d, want non-2xx with supported precondition or an exact supported optional result", label, resp.Status)
		strictCardNegativeNoResults(t, label, resp.Body)
		return nil
	}
	strictNoteStatus(t, label, resp)
	if probe.collation {
		strictExpectPrecondition(t, label, resp.Body, carddavNamespace, "supported-collation")
	} else {
		precondition := strictExpectPrecondition(t, label, resp.Body, carddavNamespace, "supported-filter")
		strictCardNoteUnsupportedFilter(t, label, precondition, probe.element, probe.filterName)
	}
	strictCardNegativeNoResults(t, label, resp.Body)
	return nil
}

func strictRunCardUnsupportedFilters(ctx context.Context, t *harness.T) error {
	fixture, err := strictCardNegativeCreateFixture(ctx, t, "strict-carddav-unsupported-filters")
	if err != nil {
		return err
	}
	if _, err := strictCollationReport(ctx, t, fixture.Addressbook, strictCardNegativeQuery(strictCardNegativeBaseFilter(), ""), strictCardNegativePaths(fixture.Matching), "CardDAV unsupported-filter standard control"); err != nil {
		return err
	}
	advertised, err := strictCollationSet(ctx, t, fixture.Addressbook, carddavNamespace, "CardDAV unsupported collations")
	if err != nil {
		return err
	}
	collation := strictCardUnsupportedCollation(t, advertised)
	for _, probe := range strictCardUnsupportedProbes(collation) {
		if err := strictRunCardUnsupportedProbe(ctx, t, fixture, probe); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictCardUnsupportedFilters(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-carddav-unsupported-filters",
		Cases: []harness.Case{
			{
				ID: "19e.7b-carddav-unsupported-filters", Group: "strict-carddav-unsupported-filters", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: strictRunCardUnsupportedFilters,
			},
		},
	})
}
