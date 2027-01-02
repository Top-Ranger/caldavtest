package groups

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/testdata"
)

type strictReportName struct {
	space string
	local string
}

var strictCalDAVReports = []strictReportName{
	{space: caldavNamespace, local: "calendar-query"},
	{space: caldavNamespace, local: "calendar-multiget"},
	{space: caldavNamespace, local: "free-busy-query"},
}

var strictCalDAVObjectReports = []strictReportName{
	{space: caldavNamespace, local: "calendar-query"},
	{space: caldavNamespace, local: "calendar-multiget"},
}

var strictCardDAVReports = []strictReportName{
	{space: carddavNamespace, local: "addressbook-query"},
	{space: carddavNamespace, local: "addressbook-multiget"},
}

var strictExpandPropertyReport = []strictReportName{
	{space: davNamespace, local: "expand-property"},
}

func strictCardDAVReportsRequired(f *discovery.Features) bool {
	return abRequired(f) && f.CurrentPrincipal != ""
}

func strictReportPath(href string) string {
	trimmed := strings.TrimSpace(href)
	path := strictHrefPath(trimmed)
	if strings.HasSuffix(trimmed, "/") && !strings.HasSuffix(path, "/") {
		path += "/"
	}
	return path
}

func strictReportPropfind(ctx context.Context, t *harness.T, path string, allprop bool, props ...string) (*strictXMLNode, error) {
	path = strictReportPath(path)
	resp, err := t.Fixtures.Request(ctx, "PROPFIND", strings.TrimPrefix(path, "/"), dav.PropfindBody(allprop, props...), map[string]string{"Depth": "0"})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("PROPFIND %s returned HTTP %d", path, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, err
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		return nil, fmt.Errorf("PROPFIND %s omitted the target response", path)
	}
	return response, nil
}

func strictExpectSupportedReports(ctx context.Context, t *harness.T, label, path string, required []strictReportName) error {
	response, err := strictReportPropfind(ctx, t, path, false, "<D:supported-report-set/>")
	if err != nil {
		return err
	}
	reports := strictXMLProperty(response, davNamespace, "supported-report-set", 200)
	if reports == nil {
		t.Errorf("%s: missing successful DAV:supported-report-set", label)
		return nil
	}
	for _, report := range required {
		if strictXMLDescendant(reports, report.space, report.local) == nil {
			t.Errorf("%s: supported-report-set lacks {%s}%s", label, report.space, report.local)
		}
	}
	return nil
}

func strictOptionalReportSupported(ctx context.Context, t *harness.T, label, path string, report strictReportName) (bool, error) {
	response, err := strictReportPropfind(ctx, t, path, false, "<D:supported-report-set/>")
	if err != nil {
		return false, err
	}
	reports := strictXMLProperty(response, davNamespace, "supported-report-set", 200)
	if reports == nil {
		t.Errorf("%s: missing successful DAV:supported-report-set", label)
		return false, nil
	}
	if strictXMLDescendant(reports, report.space, report.local) == nil {
		t.Notef("SHOULD: %s: supported-report-set lacks {%s}%s; report execution skipped", label, report.space, report.local)
		return false, nil
	}
	return true, nil
}

func strictSetReportLinks(ctx context.Context, t *harness.T, path string, hrefs []string) (bool, error) {
	var property strings.Builder
	property.WriteString(`<X:report-link xmlns:X="urn:caldavtest:test" xmlns:D="DAV:">`)
	for _, href := range hrefs {
		property.WriteString(`<D:href>` + xmlEsc(href) + `</D:href>`)
	}
	property.WriteString(`</X:report-link>`)
	resp, err := t.Fixtures.Request(ctx, "PROPPATCH", strings.TrimPrefix(strictReportPath(path), "/"), dav.PropPatchSetBody(property.String()), nil)
	if err != nil {
		return false, err
	}
	if resp.Status != 207 {
		if resp.Status >= 400 && resp.Status < 500 {
			return false, fmt.Errorf("dead-property report-link fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		return false, fmt.Errorf("dead-property report-link PROPPATCH returned HTTP %d", resp.Status)
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return false, err
	}
	response := strictResponse(t, ms, path, "report-link PROPPATCH")
	if strictPropstat(response, testNamespace, "report-link", 200) == nil {
		return false, nil
	}
	return true, nil
}

func strictVerifyReportExpansion(ctx context.Context, t *harness.T, label, path string, expected []string) error {
	body := []byte(`<?xml version="1.0"?><D:expand-property xmlns:D="DAV:"><D:property name="report-link" namespace="` + xmlEsc(testNamespace) + `"><D:property name="resourcetype"/></D:property></D:expand-property>`)
	resp, err := t.Fixtures.Request(ctx, "REPORT", strings.TrimPrefix(strictReportPath(path), "/"), body, map[string]string{"Depth": "0"})
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label, resp, 207) {
		return nil
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed expand-property response: %v", label, err)
		return nil
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		t.Errorf("%s: multistatus missing %s", label, path)
		return nil
	}
	property := strictXMLProperty(response, testNamespace, "report-link", 200)
	if property == nil {
		t.Errorf("%s: missing successful expanded report-link property", label)
		return nil
	}
	if hrefs := strictXMLChildren(property, davNamespace, "href"); len(hrefs) != 0 {
		t.Errorf("%s: %d hrefs were not replaced by expanded responses", label, len(hrefs))
	}
	expanded := strictXMLChildren(property, davNamespace, "response")
	if len(expanded) != len(expected) {
		t.Errorf("%s: got %d expanded responses, want %d", label, len(expanded), len(expected))
	}
	actual := make([]string, 0, len(expanded))
	for _, nested := range expanded {
		href := strictXMLText(strictXMLFirst(nested, davNamespace, "href"))
		actual = append(actual, href)
		if strings.TrimSpace(href) == "" {
			t.Errorf("%s: expanded response has an empty href", label)
		}
		if strictXMLProperty(nested, davNamespace, "resourcetype", 200) == nil {
			t.Errorf("%s: expanded response %s lacks successful DAV:resourcetype", label, href)
		}
	}
	if !strictHrefSetEqual(actual, expected) {
		t.Errorf("%s: expanded hrefs = %v, want %v", label, actual, expected)
	}
	return nil
}

func strictValidPrincipalAddress(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	u, err := url.Parse(value)
	if err != nil {
		return false
	}
	if u.IsAbs() {
		return u.Scheme != "" && (u.Host != "" || u.Opaque != "")
	}
	return strings.HasPrefix(value, "/")
}

func strictReportPropertyPresent(response *strictXMLNode, space, local string) bool {
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		if strictXMLFirst(prop, space, local) != nil {
			return true
		}
	}
	return false
}

func strictCheckPrincipalAddress(ctx context.Context, t *harness.T) error {
	principal := t.Feats.CurrentPrincipal
	response, err := strictReportPropfind(ctx, t, principal, false, `<C:principal-address xmlns:C="urn:ietf:params:xml:ns:carddav"/>`)
	if err != nil {
		return err
	}
	property := strictXMLProperty(response, carddavNamespace, "principal-address", 200)
	if property == nil {
		if !strictReportPropertyPresent(response, carddavNamespace, "principal-address") || strictXMLProperty(response, carddavNamespace, "principal-address", 404) != nil {
			t.Notef("principal-address: not provided; optional property validation was skipped (RFC 6352 §7.1.2)")
		} else {
			t.Errorf("principal-address: present without a successful value on %s", principal)
		}
	} else {
		hrefs := strictXMLChildren(property, davNamespace, "href")
		if len(hrefs) != 1 {
			t.Errorf("principal-address: got %d hrefs, want exactly one", len(hrefs))
		} else if href := strictXMLText(hrefs[0]); !strictValidPrincipalAddress(href) {
			t.Errorf("principal-address: invalid resource URI %q", href)
		}
	}
	allprop, err := strictReportPropfind(ctx, t, principal, true)
	if err != nil {
		return err
	}
	if strictXMLProperty(allprop, carddavNamespace, "principal-address", 200) != nil {
		t.Notef("SHOULD NOT: principal-address was returned by DAV:allprop")
	}
	return nil
}

func registerStrictReports(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-reports",
		Cases: []harness.Case{
			{
				ID: "19d.1-caldav-report-discovery", Group: "strict-reports", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					collection := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-caldav-reports"), "/")
					if err := t.Fixtures.MKCALENDAR(ctx, collection, "strict-caldav-reports", "VEVENT"); err != nil {
						return err
					}
					object := collection + "/event.ics"
					if err := t.Fixtures.PUT(ctx, object, "text/calendar; charset=utf-8", icalEvent("strict-caldav-reports@caldavtest.local", "20260202T090000Z", "20260202T100000Z", "Report discovery")); err != nil {
						return err
					}
					for _, target := range []struct {
						path    string
						links   []string
						reports []strictReportName
					}{
						{path: collection, links: []string{"/" + collection, "/" + object}, reports: strictCalDAVReports},
						{path: object, links: []string{"/" + collection}, reports: strictCalDAVObjectReports},
					} {
						label := "CalDAV reports on " + target.path
						if err := strictExpectSupportedReports(ctx, t, label, target.path, target.reports); err != nil {
							return err
						}
						set, err := strictSetReportLinks(ctx, t, target.path, target.links)
						if err != nil {
							if errors.Is(err, fixtures.ErrUnsupported) {
								t.Notef("%s: dead properties are refused; expand-property report verification skipped", label)
								continue
							}
							return err
						}
						if !set {
							t.Notef("%s: dead property report-link was refused; expand-property report verification skipped", label)
							continue
						}
						supported, err := strictOptionalReportSupported(ctx, t, label+" expand-property", target.path, strictExpandPropertyReport[0])
						if err != nil {
							return err
						}
						if !supported {
							continue
						}
						if err := strictVerifyReportExpansion(ctx, t, label+" expand-property", target.path, target.links); err != nil {
							return err
						}
					}
					return nil
				},
			},
			{
				ID: "19e.1-carddav-report-discovery", Group: "strict-reports", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: strictCardDAVReportsRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					collection := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "strict-carddav-reports"), "/")
					resp, err := t.Fixtures.Request(ctx, "MKCOL", collection, dav.MkcolAddressbookBody("strict-carddav-reports"), nil)
					if err != nil {
						return err
					}
					if resp.Status == 403 || resp.Status == 405 || resp.Status == 501 {
						return fmt.Errorf("address book report fixture returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
					}
					if resp.Status != 201 {
						return fmt.Errorf("address book report MKCOL returned HTTP %d", resp.Status)
					}
					t.Fixtures.Track(collection)
					object := collection + "/card.vcf"
					if err := t.Fixtures.PUT(ctx, object, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					for _, target := range []struct {
						path  string
						links []string
					}{
						{path: collection, links: []string{"/" + collection, "/" + object}},
						{path: object, links: []string{"/" + collection}},
					} {
						label := "CardDAV reports on " + target.path
						if err := strictExpectSupportedReports(ctx, t, label, target.path, strictCardDAVReports); err != nil {
							return err
						}
						set, err := strictSetReportLinks(ctx, t, target.path, target.links)
						if err != nil {
							if errors.Is(err, fixtures.ErrUnsupported) {
								t.Notef("%s: dead properties are refused; expand-property report verification skipped", label)
								continue
							}
							return err
						}
						if !set {
							t.Notef("%s: dead property report-link was refused; expand-property report verification skipped", label)
							continue
						}
						supported, err := strictOptionalReportSupported(ctx, t, label+" expand-property", target.path, strictExpandPropertyReport[0])
						if err != nil {
							return err
						}
						if !supported {
							continue
						}
						if err := strictVerifyReportExpansion(ctx, t, label+" expand-property", target.path, target.links); err != nil {
							return err
						}
					}
					return strictCheckPrincipalAddress(ctx, t)
				},
			},
		},
	})
}
