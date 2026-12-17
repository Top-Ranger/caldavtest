package groups

import (
	"context"
	"encoding/xml"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

// ppsRequired gates roadmap section 13a (Apple principal property search)
// on the "calendarserver-principal-property-search" DAV token.
func ppsRequired(f *discovery.Features) bool {
	return f.DAVTokens["calendarserver-principal-property-search"]
}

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
	ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false,
		`<CS:email-address-set xmlns:CS="`+csNS+`"/>`)
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	for i := range ms.Responses {
		for _, ps := range ms.Responses[i].Propstats {
			if strings.Contains(ps.Status, "200") && strings.Contains(ps.Prop.InnerXML, "email-address-set") {
				for _, h := range hrefsIn(ps.Prop.InnerXML) {
					if strings.HasPrefix(h, "mailto:") {
						return h, nil
					}
				}
			}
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
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsRequired,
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
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired,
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
					own := strings.TrimSuffix(ownPrincipal(t), "/")
					found := false
					for i := range ms.Responses {
						if strings.TrimSuffix(strings.ReplaceAll(ms.Responses[i].Href, "//", "/"), "/") == own {
							found = true
						}
					}
					if !found {
						t.Errorf("principal-property-search for %s did not return own principal %s", mail, own)
					}
					return nil
				},
			},
			{
				ID: "13a.3-pps-displayname", Group: "principal-property-search", Kind: harness.Positive,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired,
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
					own := strings.TrimSuffix(ownPrincipal(t), "/")
					found := false
					for i := range ms2.Responses {
						if strings.TrimSuffix(strings.ReplaceAll(ms2.Responses[i].Href, "//", "/"), "/") == own {
							found = true
						}
					}
					if !found {
						t.Errorf("principal-property-search for displayname %q did not return own principal %s", name, own)
					}
					return nil
				},
			},
			{
				ID: "13a.4-pps-malformed-400", Group: "principal-property-search", Kind: harness.Negative,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// no valid property-search/where clause: must be rejected
					pc := strings.TrimPrefix(t.Feats.PrincipalCollections[0], "/")
					for i, body := range [][]byte{
						[]byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-property-search xmlns:D="DAV:"><D:prop><D:displayname/></D:prop></D:principal-property-search>`),
						[]byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-property-search xmlns:D="DAV:"><D:property-search><D:match>no-prop</D:match></D:property-search></D:principal-property-search>`),
						[]byte("not xml at all"),
					} {
						resp, err := t.Fixtures.Request(ctx, "REPORT", pc, body, map[string]string{"Depth": "0"})
						if err != nil {
							return err
						}
						if resp.Status != 400 && resp.Status != 422 {
							t.Errorf("variant %d: status %d, want 400/422", i, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "13a.5-pps-unknown-email-empty", Group: "principal-property-search", Kind: harness.Negative,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired,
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
					return nil
				},
			},
			{
				ID: "13a.6-principal-search-property-set", Group: "principal-property-search", Kind: harness.Positive,
				Requires: []string{"calendarserver-principal-property-search"}, RequiresFunc: ppsPCRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// RFC 3744 §3.4: lists the searchable properties of the
					// principal collection (200 with the property-set XML,
					// or a 207 multistatus on some servers).
					pc := strings.TrimPrefix(t.Feats.PrincipalCollections[0], "/")
					body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-search-property-set xmlns:D="DAV:"/>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", pc, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 207 {
						t.Errorf("status: got %d, want 200/207", resp.Status)
						return nil
					}
					folded := normalizeWS(string(resp.Body))
					if !strings.Contains(folded, "principal-search-property") {
						t.Errorf("response lacks principal-search-property-set/property element: %.120s", resp.Body)
					}
					if !strings.Contains(folded, "prop") {
						t.Errorf("principal-search-property-set lists no searchable property: %.120s", resp.Body)
					}
					return nil
				},
			},
		},
	})
}
