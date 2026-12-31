package groups

import (
	"context"
	"encoding/xml"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const ppsSkipDetail = "SKIP (specification not pinned): no normative Apple PPS document and revision"

func ppsRequired(*discovery.Features) bool { return false }

// ppsPCRequired additionally requires a discovered principal collection to
// run the RFC 3744 REPORTs against.
func ppsPCRequired(f *discovery.Features) bool {
	return ppsRequired(f) && len(f.PrincipalCollections) > 0
}

func xmlEsc(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// principalPropertySearchBody builds a DAV:principal-property-search REPORT
// (RFC 3744 §3.3): searchProp is the searched property element, match the
// D:match literal, retProps the D:prop of returned properties.
func principalPropertySearchBody(searchProp, match, retProps string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<D:principal-property-search xmlns:D="DAV:">` +
		`<D:property-search><D:prop>` + searchProp + `</D:prop>` +
		`<D:match>` + xmlEsc(match) + `</D:match></D:property-search>` +
		`<D:prop>` + retProps + `</D:prop></D:principal-property-search>`)
}

// ownEmailAddress PROPFINDs the own principal for CS:email-address-set and
// returns the first mailto: href (Apple extension, section 13a).
func ownEmailAddress(ctx context.Context, t *harness.T) (string, error) {
	p := ownPrincipal(t)
	_, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false,
		`<CS:email-address-set xmlns:CS="`+csNS+`"/>`)
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", err
	}
	property := strictXMLProperty(strictXMLResponse(root, p), calendarserverNS, "email-address-set", 200)
	for _, href := range strictXMLHrefs(property) {
		if strings.HasPrefix(strings.ToLower(href), "mailto:") {
			return href, nil
		}
	}
	return "", nil
}

// registerPPS wires roadmap section 13a (Apple principal property search,
// CS:email-address-set + DAV:principal-property-search on top of RFC 3744).
// Cases are added one roadmap test at a time.
func registerPPS(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "principal-property-search",
		Cases: []harness.Case{
			{
				ID: "13a.1-email-address-set", Group: "principal-property-search", Kind: harness.Positive,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsRequired, SkipDetail: ppsSkipDetail,
				Run: func(ctx context.Context, t *harness.T) error {
					mail, err := ownEmailAddress(ctx, t)
					if err != nil {
						return err
					}
					if mail == "" {
						t.Errorf("principal does not expose CS:email-address-set with a mailto: href")
					}
					return nil
				},
			},
			{
				ID: "13a.2-pps-email-address-set", Group: "principal-property-search", Kind: harness.Positive,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired, SkipDetail: ppsSkipDetail,
				Run: func(ctx context.Context, t *harness.T) error {
					mail, err := ownEmailAddress(ctx, t)
					if err != nil {
						return err
					}
					if mail == "" && len(t.Feats.CalendarUserAddresses) > 0 {
						mail = t.Feats.CalendarUserAddresses[0]
					}
					if mail == "" {
						t.Errorf("no own email address known to search for")
						return nil
					}
					pc := strings.TrimPrefix(t.Feats.PrincipalCollections[0], "/")
					body := principalPropertySearchBody(
						`<CS:email-address-set xmlns:CS="`+csNS+`"/>`,
						mail,
						`<D:displayname/><D:resourcetype/>`)
					ms, resp, err := t.Fixtures.REPORT(ctx, pc, "0", body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms != nil && ms.FindHrefSuffix(ownPrincipal(t)) == nil {
						t.Errorf("principal-property-search for %s did not return own principal %s", mail, ownPrincipal(t))
					}
					return nil
				},
			},
			{
				ID: "13a.3-pps-displayname", Group: "principal-property-search", Kind: harness.Positive,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired, SkipDetail: ppsSkipDetail,
				Run: func(ctx context.Context, t *harness.T) error {
					p := strings.TrimPrefix(ownPrincipal(t), "/")
					ms, _, err := t.Fixtures.Propfind(ctx, p, "0", false, "<D:displayname/>")
					if err != nil {
						return err
					}
					name := ""
					for i := range ms.Responses {
						if pr := ms.Responses[i].Prop(); pr != nil && pr.Displayname != "" {
							name = pr.Displayname
						}
					}
					if name == "" {
						// ensure a known displayname to search for
						name = "caldavtest-13a-3"
						resp, err := t.Fixtures.Request(ctx, "PROPPATCH", p, dav.PropPatchSetBody("<D:displayname>"+xmlEsc(name)+"</D:displayname>"), nil)
						if err != nil {
							return err
						}
						if resp.Status != 207 && (resp.Status < 200 || resp.Status >= 300) {
							t.Errorf("PROPPATCH displayname: status %d, want 207/2xx", resp.Status)
							return nil
						}
					}
					pc := strings.TrimPrefix(t.Feats.PrincipalCollections[0], "/")
					body := principalPropertySearchBody(`<D:displayname/>`, name, `<D:displayname/><D:resourcetype/>`)
					ms2, resp, err := t.Fixtures.REPORT(ctx, pc, "0", body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms2 != nil && ms2.FindHrefSuffix(ownPrincipal(t)) == nil {
						t.Errorf("principal-property-search for displayname %q did not return own principal %s", name, ownPrincipal(t))
					}
					return nil
				},
			},
			{
				ID: "13a.4-pps-malformed-400", Group: "principal-property-search", Kind: harness.Negative,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired, SkipDetail: ppsSkipDetail,
				Run: func(ctx context.Context, t *harness.T) error {
					// no valid property-search/where clause: must be rejected
					pc := strings.TrimPrefix(t.Feats.PrincipalCollections[0], "/")
					for _, body := range [][]byte{
						[]byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-property-search xmlns:D="DAV:"><D:prop><D:displayname/></D:prop></D:principal-property-search>`),
						[]byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-property-search xmlns:D="DAV:"><D:property-search><D:match>no-prop</D:match></D:property-search></D:principal-property-search>`),
						[]byte("not xml at all"),
					} {
						resp, err := t.Fixtures.Request(ctx, "REPORT", pc, body, map[string]string{"Depth": "0"})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "malformed principal-property-search", resp, 400)
					}
					valid := principalPropertySearchBody("<D:displayname/>", "nobody", "<D:displayname/>")
					resp, err := t.Fixtures.Request(ctx, "REPORT", pc, valid, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "principal-property-search with Depth: 1", resp, 400)
					return nil
				},
			},
			{
				ID: "13a.5-pps-unknown-email-empty", Group: "principal-property-search", Kind: harness.Negative,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired, SkipDetail: ppsSkipDetail,
				Run: func(ctx context.Context, t *harness.T) error {
					// an unknown email is not an error: 207 with an empty result set
					pc := strings.TrimPrefix(t.Feats.PrincipalCollections[0], "/")
					body := principalPropertySearchBody(
						`<CS:email-address-set xmlns:CS="`+csNS+`"/>`,
						"mailto:nobody-13a-5@example.invalid",
						`<D:displayname/><D:resourcetype/>`)
					ms, resp, err := t.Fixtures.REPORT(ctx, pc, "0", body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms != nil && len(ms.Responses) != 0 {
						t.Errorf("search for unknown email returned %d responses, want 0", len(ms.Responses))
					}
					unsupported := principalPropertySearchBody(`<X:unsupported xmlns:X="urn:caldavtest:unsupported"/>`, "anything", "<D:displayname/>")
					ms, resp, err = t.Fixtures.REPORT(ctx, pc, "0", unsupported)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms != nil && len(ms.Responses) != 0 {
						t.Errorf("unsupported search property returned %d responses, want 0", len(ms.Responses))
					}
					return nil
				},
			},
			{
				ID: "13a.6-principal-search-property-set", Group: "principal-property-search", Kind: harness.Positive,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired, SkipDetail: ppsSkipDetail,
				Run: func(ctx context.Context, t *harness.T) error {
					// RFC 3744 §3.4: lists the searchable properties of the
					// principal collection (200 with the property-set XML,
					// or a 207 multistatus on some servers).
					pc := strings.TrimPrefix(t.Feats.PrincipalCollections[0], "/")
					body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-search-property-set xmlns:D="DAV:"/>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", pc, body, map[string]string{"Depth": "0", "Accept-Language": "en"})
					if err != nil {
						return err
					}
					strictExpectPrincipalSearchPropertySet(t, "Apple principal-search-property-set", resp)
					resp, err = t.Fixtures.Request(ctx, "REPORT", pc, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "principal-search-property-set with Depth: 1", resp, 400)
					return nil
				},
			},
		},
	})
}
