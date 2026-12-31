package groups

import (
	"context"
	"strconv"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
	"caldavtest/internal/testdata"
)

func abRequired(f *discovery.Features) bool {
	return f.HasAddressbook && f.AddressbookHome != ""
}

func mkAB(ctx context.Context, t *harness.T, name string) string {
	path := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, name), "/")
	resp, err := t.Fixtures.Request(ctx, "MKCOL", path, dav.MkcolAddressbookBody(""), nil)
	if err != nil {
		panic(err)
	}
	if resp.Status != 201 {
		panic("MKCOL addressbook: status " + strconv.Itoa(resp.Status))
	}
	t.Fixtures.Track(path)
	return path
}

// registerCardDAV wires roadmap section 8 (CardDAV, RFC 6352). Cases are
// added one roadmap test at a time.
func registerCardDAV(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "carddav",
		Cases: []harness.Case{
			{
				ID: "8.1-propfind-home-lists-addressbooks", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-1")
					ms, _, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(t.Feats.AddressbookHome, "/"), "1", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					t.ExpectResourcetype(ms, "/"+ab, "addressbook")
					return nil
				},
			},
			{
				ID: "8.2-mkcol-addressbook-201", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					home := strings.TrimPrefix(t.Feats.AddressbookHome, "/")
					ab := home + "/" + t.Fixtures.Path("ab-8-2")
					resp, err := t.Fixtures.Request(ctx, "MKCOL", ab, dav.MkcolAddressbookBody(""), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 201)
					t.Fixtures.Track(ab)
					ms, _, err := t.Fixtures.Propfind(ctx, ab, "0", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					t.ExpectResourcetype(ms, "/"+ab, "addressbook")
					return nil
				},
			},
			{
				ID: "8.3-mkcol-addressbook-malformed-400", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					home := strings.TrimPrefix(t.Feats.AddressbookHome, "/")
					for i, body := range [][]byte{
						[]byte("not xml"),
						[]byte(`<?xml version="1.0"?><mkcol xmlns="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><C:addressbook/></set></mkcol>`),
					} {
						resp, err := t.Fixtures.Request(ctx, "MKCOL", home+"/"+t.Fixtures.Path("bad-8-3-"+strconv.Itoa(i)), body, nil)
						if err != nil {
							return err
						}
						if resp.Status != 400 {
							t.Errorf("variant %d: status: got %d, want 400", i, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "8.4-mkcol-addressbook-existing-405", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-4")
					resp, err := t.Fixtures.Request(ctx, "MKCOL", ab, dav.MkcolAddressbookBody(""), nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 405, 403)
					return nil
				},
			},
			{
				ID: "8.5-supported-address-data", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-5")
					ms, _, err := t.Fixtures.Propfind(ctx, ab, "0", false,
						`<C:supported-address-data xmlns:C="urn:ietf:params:xml:ns:carddav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + ab)
					if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "text/vcard") {
						t.Errorf("supported-address-data does not list text/vcard")
					}
					return nil
				},
			},
			{
				ID: "8.6-put-text-plain-415", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-6")
					resp, err := t.Fixtures.Request(ctx, "PUT", ab+"/x.txt", []byte("plain"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 415, 403, 400)
					return nil
				},
			},
			{
				ID: "8.7-put-valid-vcard-201", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-7")
					obj := ab + "/card.vcf"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, testdata.MustGet("vcard/valid/vcard30-alice.vcf"), map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=3.0"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					t.Fixtures.Track(obj)
					return nil
				},
			},
			{
				ID: "8.8-put-malformed-vcard", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-8")
					files := testdata.List("vcard/invalid")
					if len(files) == 0 {
						t.Errorf("no invalid vcard fixtures")
						return nil
					}
					for i, f := range files {
						resp, err := t.Fixtures.Request(ctx, "PUT", ab+"/bad-"+strconv.Itoa(i)+".vcf", testdata.MustGet(f), map[string]string{"Content-Type": "text/vcard; charset=utf-8"})
						if err != nil {
							return err
						}
						if resp.Status != 400 && resp.Status != 403 && resp.Status != 415 {
							t.Errorf("fixture %s: status %d, want 400/403/415", f, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "8.9-put-unsupported-vcard-version-415", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-9")
					body := strings.ReplaceAll(string(testdata.MustGet("vcard/valid/vcard30-alice.vcf")), "VERSION:3.0", "VERSION:2.1")
					resp, err := t.Fixtures.Request(ctx, "PUT", ab+"/old.vcf", []byte(body), map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=2.1"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(ab + "/old.vcf")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 415, 400, 403)
					return nil
				},
			},
			{
				ID: "8.10-get-vcard-exact-bytes", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-10")
					obj := ab + "/card.vcf"
					payload := testdata.MustGet("vcard/valid/vcard30-alice.vcf")
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", payload); err != nil {
						return err
					}
					get, err := getVCard(ctx, t, obj, "3.0")
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					if !ical.EqualUnordered(get.Body, payload) {
						t.Errorf("GET body differs from PUT payload (content-line comparison)")
					}
					t.ExpectBodyContainsFolded(get.Body, "FN:Alice Example")
					return nil
				},
			},
			{
				ID: "8.11-propfind-address-data", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-11")
					obj := ab + "/card.vcf"
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					ms, _, err := t.Fixtures.Propfind(ctx, obj, "0", false,
						`<C:address-data xmlns:C="urn:ietf:params:xml:ns:carddav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil {
						t.Errorf("no response for %s", obj)
						return nil
					}
					// address-data is defined for REPORT (RFC 6352 §10.4); a 404 for
					// it in PROPFIND is conformant.
					if !propstatOK(r, "address-data") {
						return nil
					}
					if r.Prop() == nil || !strings.Contains(normalizeWS(r.Prop().InnerXML), "FN:Alice Example") {
						t.Errorf("address-data property missing FN")
					}
					return nil
				},
			},
			{
				ID: "8.11a-addressbook-description", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					home := strings.TrimPrefix(t.Feats.AddressbookHome, "/")
					ab := home + "/" + t.Fixtures.Path("ab-8-11a")
					resp, err := t.Fixtures.Request(ctx, "MKCOL", ab, dav.MkcolAddressbookBody("my test addressbook"), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 201)
					t.Fixtures.Track(ab)
					ms, _, err := t.Fixtures.Propfind(ctx, ab, "0", false,
						`<C:addressbook-description xmlns:C="urn:ietf:params:xml:ns:carddav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + ab)
					if r == nil || r.Prop() == nil || !strings.Contains(normalizeWS(r.Prop().InnerXML), "my test addressbook") {
						t.Errorf("addressbook-description not readable back")
					}
					return nil
				},
			},
			{
				ID: "8.11b-put-oversized-vcard", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-11b")
					ms, _, err := t.Fixtures.Propfind(ctx, ab, "0", false, "<D:max-resource-size/>")
					if err != nil {
						return err
					}
					size := int64(8 << 20)
					r := ms.FindHrefSuffix("/" + ab)
					if r != nil && r.Prop() != nil && r.Prop().MaxResourceSize > 0 && r.Prop().MaxResourceSize < size {
						size = r.Prop().MaxResourceSize + 1
					}
					card := make([]byte, size)
					prefix := "BEGIN:VCARD\r\nVERSION:3.0\r\nFN:Big\r\nN:Big;;;;\r\nUID:big@caldavtest.local\r\nNOTE:"
					suffix := "\r\nEND:VCARD\r\n"
					copy(card, []byte(prefix))
					for i := len(prefix); i < int(size)-len(suffix); i++ {
						card[i] = 'x'
					}
					copy(card[int(size)-len(suffix):], []byte(suffix))
					resp, err := t.Fixtures.Request(ctx, "PUT", ab+"/big.vcf", card, map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=3.0"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(ab + "/big.vcf")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 413, 403, 507)
					return nil
				},
			},
			{
				ID: "8.11c-photo-binary-roundtrip", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-11c")
					obj := ab + "/photo.vcf"
					photoB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
					lines := []string{
						"BEGIN:VCARD",
						"VERSION:3.0",
						"UID:photo-1@caldavtest.local",
						"FN:Photo User",
						"N:User;Photo;;;",
						"PHOTO;ENCODING=b;TYPE=PNG:" + photoB64,
						"END:VCARD",
					}
					var payload []byte
					for _, l := range lines {
						payload = append(payload, []byte(l+"\r\n")...)
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, payload, map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=3.0"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					t.Fixtures.Track(obj)
					get, err := getVCard(ctx, t, obj, "3.0")
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					if !ical.EqualUnordered(get.Body, payload) {
						t.Errorf("PHOTO vCard did not round-trip (content-line comparison)")
					}
					t.ExpectBodyContainsFolded(get.Body, photoB64)
					return nil
				},
			},
			{
				ID: "8.12-addressbook-query-prop-filter", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-12")
					obj := ab + "/alice.vcf"
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					filters := []string{
						`<C:prop-filter name="FN"><C:text-match>Alice</C:text-match></C:prop-filter>`,
						`<C:prop-filter name="EMAIL"><C:text-match>@</C:text-match></C:prop-filter>`,
						`<C:prop-filter name="EMAIL"><C:param-filter name="TYPE"><C:text-match>work</C:text-match></C:param-filter></C:prop-filter>`,
					}
					for i, f := range filters {
						ms, _, err := t.Fixtures.REPORT(ctx, ab, "1", dav.AddressbookQueryBody(f))
						if err != nil {
							return err
						}
						if ms.FindHrefSuffix("/"+obj) == nil {
							t.Errorf("filter variant %d did not match alice.vcf", i)
						}
					}
					ms, _, err := t.Fixtures.REPORT(ctx, ab, "1", dav.AddressbookQueryBody(`<C:prop-filter name="FN"><C:text-match>ZZZ-No-Match</C:text-match></C:prop-filter>`))
					if err != nil {
						return err
					}
					if ms.FindHrefSuffix("/"+obj) != nil {
						t.Errorf("non-matching text-match returned alice.vcf")
					}
					return nil
				},
			},
			{
				ID: "8.13-prop-filter-unknown-400", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-13")
					body := dav.AddressbookQueryBody(`<C:prop-filter name="X-NOSUCH"><C:text-match>x</C:text-match></C:prop-filter>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", ab, body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 207)
					return nil
				},
			},
			{
				ID: "8.14-malformed-test-attr-400", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-14")
					for i, f := range []string{
						`<C:prop-filter name="FN" test="bogus"><C:text-match>x</C:text-match></C:prop-filter>`,
						`<C:prop-filter name="FN" test="anyof"></C:prop-filter>`,
					} {
						resp, err := t.Fixtures.Request(ctx, "REPORT", ab, dav.AddressbookQueryBody(f), nil)
						if err != nil {
							return err
						}
						if resp.Status != 400 && resp.Status != 207 {
							t.Errorf("variant %d: status %d, want 400 (or 207 if lenient)", i, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "8.15-addressbook-multiget", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-15")
					hrefs := []string{}
					for i, fn := range []string{"Alice", "Bob"} {
						obj := ab + "/" + strconv.Itoa(i) + ".vcf"
						card := strings.ReplaceAll(string(testdata.MustGet("vcard/valid/vcard30-alice.vcf")), "Alice Example", fn)
						card = strings.ReplaceAll(card, "card-1@caldavtest.local", "card-8-15-"+strconv.Itoa(i)+"@caldavtest.local")
						if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", []byte(card)); err != nil {
							return err
						}
						hrefs = append(hrefs, "/"+obj)
					}
					ms, _, err := t.Fixtures.REPORT(ctx, ab, "1", dav.MultigetBody("address-data", hrefs))
					if err != nil {
						return err
					}
					for _, h := range hrefs {
						t.ExpectHref(ms, h)
					}
					return nil
				},
			},
			{
				ID: "8.16-multiget-non-addressbook-href", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-16")
					plain := davCol(t, "plain-8-16")
					if err := t.Fixtures.MKCOL(ctx, plain); err != nil {
						return err
					}
					if err := putText(ctx, t, plain+"/f.txt", "not a card"); err != nil {
						return err
					}
					ms, resp, err := t.Fixtures.REPORT(ctx, ab, "1", dav.MultigetBody("address-data", []string{"/" + plain + "/f.txt"}))
					if err != nil {
						if resp != nil && (resp.Status == 403 || resp.Status == 404) {
							return nil
						}
						return err
					}
					r := ms.FindHrefSuffix("/" + plain + "/f.txt")
					hasErr := false
					if r != nil {
						for _, ps := range r.Propstats {
							if strings.Contains(ps.Status, "404") || strings.Contains(ps.Status, "403") {
								hasErr = true
							}
						}
						if strings.Contains(r.Status, "404") || strings.Contains(r.Status, "403") {
							hasErr = true
						}
					}
					if !hasErr {
						t.Errorf("multiget of non-addressbook href: no 404/403 status")
					}
					return nil
				},
			},
			{
				ID: "8.17-query-limit-exceeded", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-17")
					for i := 0; i < 3; i++ {
						card := strings.ReplaceAll(string(testdata.MustGet("vcard/valid/vcard30-alice.vcf")), "card-1@caldavtest.local", "card-8-17-"+strconv.Itoa(i)+"@caldavtest.local")
						if err := t.Fixtures.PUT(ctx, ab+"/"+strconv.Itoa(i)+".vcf", "text/vcard; charset=utf-8; version=3.0", []byte(card)); err != nil {
							return err
						}
					}
					body := []byte(`<?xml version="1.0"?><C:addressbook-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><D:prop><D:getetag/></D:prop><C:filter test="anyof"><C:prop-filter name="FN"><C:text-match>Example</C:text-match></C:prop-filter></C:filter><C:limit><C:nresults>1</C:nresults></C:limit></C:addressbook-query>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", ab, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					ms := t.ExpectMultistatus(resp)
					if ms == nil {
						return nil
					}
					seen := map[string]bool{}
					members := 0
					truncated := false
					requestResponse := ms.FindHrefSuffix("/" + ab)
					for i := range ms.Responses {
						r := &ms.Responses[i]
						code, statusErr := dav.StatusCode(r.Status)
						if statusErr == nil && code == 507 {
							if requestResponse != r {
								t.Errorf("addressbook-query truncation 507 is on %q instead of the request-URI", r.Href)
								continue
							}
							if truncated {
								t.Errorf("addressbook-query returned multiple request-URI 507 responses")
							}
							truncated = true
							root, xmlErr := strictParseXML(resp.Body)
							if xmlErr == nil && strictXMLDescendant(root, davNamespace, "number-of-matches-within-limits") == nil {
								t.Notef("SHOULD: truncation response omitted DAV:number-of-matches-within-limits")
							}
							continue
						}
						if r.Status != "" {
							t.Errorf("addressbook-query member %q has unexpected response-level status %q", r.Href, r.Status)
							continue
						}
						href := strictHrefPath(r.Href)
						if href == "" || seen[href] {
							t.Errorf("addressbook-query returned a duplicate or empty member href %q", r.Href)
							continue
						}
						if r.Prop() == nil {
							t.Errorf("addressbook-query member %q has no successful propstat", r.Href)
						}
						seen[href] = true
						members++
					}
					if members == 3 {
						if truncated {
							t.Errorf("addressbook-query marked a complete result set as truncated")
						}
						t.Notef("server disregarded nresults=1 and returned the complete result set")
					} else {
						if !truncated {
							t.Errorf("addressbook-query returned %d of 3 matches without a request-URI 507", members)
						}
						if truncated && members > 1 {
							t.Errorf("addressbook-query returned %d partial member responses for nresults=1", members)
						}
					}
					if members > 3 {
						t.Errorf("addressbook-query returned %d members for a 3-card fixture", members)
					}
					if truncated && members == 0 {
						t.Notef("SHOULD: truncation response omitted partial results")
					}
					return nil
				},
			},
			{
				ID: "8.18-unknown-report-400", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-18")
					body := []byte(`<?xml version="1.0"?><X:bogus xmlns:X="urn:caldavtest:bogus"/>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", ab, body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "8.19-query-filter-subset", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-19")
					alice := ab + "/alice.vcf"
					bob := ab + "/bob.vcf"
					if err := t.Fixtures.PUT(ctx, alice, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					bobCard := strings.ReplaceAll(string(testdata.MustGet("vcard/valid/vcard30-alice.vcf")), "Alice Example", "Bob Example")
					bobCard = strings.ReplaceAll(bobCard, "card-1@caldavtest.local", "card-8-19-bob@caldavtest.local")
					if err := t.Fixtures.PUT(ctx, bob, "text/vcard; charset=utf-8; version=3.0", []byte(bobCard)); err != nil {
						return err
					}
					ms, _, err := t.Fixtures.REPORT(ctx, ab, "1", dav.AddressbookQueryBody(`<C:prop-filter name="FN"><C:text-match>Alice</C:text-match></C:prop-filter>`))
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+alice)
					if ms.FindHrefSuffix("/"+bob) != nil {
						t.Errorf("subset query returned non-matching bob.vcf")
					}
					return nil
				},
			},
			{
				ID: "8.20-put-get-conditional-put", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-20")
					obj := ab + "/card.vcf"
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					etag := get.Headers.Get("ETag")
					if etag == "" {
						t.Errorf("GET missing ETag")
						return nil
					}
					updated := strings.ReplaceAll(string(testdata.MustGet("vcard/valid/vcard30-alice.vcf")), "Alice Example", "Alice Updated")
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte(updated), map[string]string{
						"Content-Type": "text/vcard; charset=utf-8; version=3.0",
						"If-Match":     etag,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					resp2, err := t.Fixtures.Request(ctx, "PUT", obj, []byte(updated), map[string]string{
						"Content-Type": "text/vcard; charset=utf-8; version=3.0",
						"If-Match":     `"stale-etag"`,
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp2.Status, 412)
					return nil
				},
			},
			{
				ID: "8.21-delete-card-204", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-21")
					obj := ab + "/card.vcf"
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "DELETE", obj, nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					return nil
				},
			},
			{
				ID: "8.22-delete-missing-card-404", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-22")
					resp, err := t.Fixtures.Request(ctx, "DELETE", ab+"/no-such.vcf", nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 404)
					return nil
				},
			},
			{
				ID: "8.23-copy-move-between-addressbooks", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					src := mkAB(ctx, t, "ab-8-23-src")
					dst := mkAB(ctx, t, "ab-8-23-dst")
					obj := src + "/card.vcf"
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					dstObj := dst + "/card.vcf"
					resp, err := t.Fixtures.Request(ctx, "COPY", obj, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dstObj,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					t.Fixtures.Track(dstObj)
					get, err := t.Fixtures.GET(ctx, dstObj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					t.ExpectBodyContainsFolded(get.Body, "UID:card-1@caldavtest.local")
					return nil
				},
			},
			{
				ID: "8.24-move-card-into-calendar", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook", "calendar-access"},
				RequiresFunc: func(f *discovery.Features) bool {
					return abRequired(f) && calRequired(f)
				},
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-24")
					cal := mkCal(ctx, t, "cal-8-24", "VEVENT")
					obj := ab + "/card.vcf"
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "MOVE", obj, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + cal + "/card.vcf",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 403, 409, 400, 415)
					return nil
				},
			},
			{
				ID: "8.25-duplicate-uid", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-25")
					original := testdata.MustGet("vcard/valid/vcard30-alice.vcf")
					if err := t.Fixtures.PUT(ctx, ab+"/a.vcf", "text/vcard; charset=utf-8; version=3.0", original); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", ab+"/b.vcf", original, map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=3.0"})
					if err != nil {
						return err
					}
					strictExpectError(t, "duplicate vCard UID at another href", resp, 0, carddavNamespace, "no-uid-conflict")
					strictNoteConflictHref(t, "address-data no-uid-conflict", resp.Body, carddavNamespace, "no-uid-conflict")
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(ab + "/b.vcf")
					}
					get, err := t.Fixtures.GET(ctx, ab+"/b.vcf")
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					second := []byte(strings.ReplaceAll(string(original), "card-1@caldavtest.local", "card-2@caldavtest.local"))
					multi := append(append([]byte{}, original...), second...)
					resp, err = t.Fixtures.Request(ctx, "PUT", ab+"/multi.vcf", multi, map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=3.0"})
					if err != nil {
						return err
					}
					strictExpectError(t, "multiple vCards in one resource", resp, 0, carddavNamespace, "valid-address-data")
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(ab + "/multi.vcf")
					}
					get, err = t.Fixtures.GET(ctx, ab+"/multi.vcf")
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					resp, err = t.Fixtures.Request(ctx, "PUT", ab+"/a.vcf", second, map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=3.0"})
					if err != nil {
						return err
					}
					strictExpectError(t, "overwrite changing vCard UID", resp, 0, carddavNamespace, "no-uid-conflict")
					strictNoteConflictHref(t, "address-data no-uid-conflict on overwrite", resp.Body, carddavNamespace, "no-uid-conflict")
					get, err = t.Fixtures.GET(ctx, ab+"/a.vcf")
					if err != nil {
						return err
					}
					strictExpectStatus(t, "original vCard after UID-changing overwrite", get, 200)
					if !ical.EqualUnordered(get.Body, original) {
						t.Errorf("UID-changing overwrite replaced the original vCard")
					}
					return nil
				},
			},
			{
				ID: "8.26-query-on-plain-collection", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					plain := davCol(t, "plain-8-26")
					if err := t.Fixtures.MKCOL(ctx, plain); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "REPORT", plain, dav.AddressbookQueryBody(`<C:prop-filter name="FN"><C:text-match>Example</C:text-match></C:prop-filter>`), nil)
					if err != nil {
						return err
					}
					expectReportOnOrdinaryCollection(ctx, t, plain, resp, "addressbook-query")
					return nil
				},
			},
			{
				ID: "8.27-multiget-empty-hrefs-400", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-27")
					resp, err := t.Fixtures.Request(ctx, "REPORT", ab, dav.MultigetBody("address-data", nil), nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 207)
					return nil
				},
			},
			{
				ID: "8.28-param-filter-parameterless", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-28")
					obj := ab + "/alice.vcf"
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					body := dav.AddressbookQueryBody(`<C:prop-filter name="FN"><C:param-filter name="TYPE"><C:text-match>work</C:text-match></C:param-filter></C:prop-filter>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", ab, body, nil)
					if err != nil {
						return err
					}
					if resp.Status == 400 {
						return nil
					}
					if resp.Status == 207 {
						ms, perr := dav.ParseMultistatus(resp.Body)
						if perr != nil {
							t.Errorf("parse: %v", perr)
							return nil
						}
						if ms.FindHrefSuffix("/"+obj) != nil {
							t.Errorf("param-filter on parameterless FN matched a card (want empty or 400)")
						}
						return nil
					}
					t.Errorf("status %d, want 400 or 207-empty", resp.Status)
					return nil
				},
			},
			{
				ID: "8.29-version-mismatch", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-29")
					body := strings.ReplaceAll(string(testdata.MustGet("vcard/valid/vcard30-alice.vcf")), "VERSION:3.0", "VERSION:4.0")
					resp, err := t.Fixtures.Request(ctx, "PUT", ab+"/mismatch.vcf", []byte(body), map[string]string{"Content-Type": "text/vcard; charset=utf-8; version=3.0"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(ab + "/mismatch.vcf")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 415, 400, 403)
					return nil
				},
			},
			{
				ID: "8.30-supported-collation-set", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-30")
					ms, _, err := t.Fixtures.Propfind(ctx, ab, "0", false,
						`<C:supported-collation-set xmlns:C="urn:ietf:params:xml:ns:carddav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + ab)
					if r == nil || r.Prop() == nil {
						t.Errorf("no prop for /%s", ab)
						return nil
					}
					if !strings.Contains(r.Prop().InnerXML, "collation") {
						t.Errorf("supported-collation-set lists no collation: %.120s", r.Prop().InnerXML)
					}
					return nil
				},
			},
			{
				ID: "8.31-text-match-advertised-collation", Group: "carddav", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-31")
					ms0, _, err := t.Fixtures.Propfind(ctx, ab, "0", false,
						`<C:supported-collation-set xmlns:C="urn:ietf:params:xml:ns:carddav"/>`)
					if err != nil {
						return err
					}
					r0 := ms0.FindHrefSuffix("/" + ab)
					if r0 == nil || r0.Prop() == nil || !strings.Contains(r0.Prop().InnerXML, "i;ascii-casemap") {
						// RFC 6352 §8.3 requires i;ascii-casemap; absent means skip
						return nil
					}
					obj := ab + "/alice.vcf"
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version=3.0", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					body := dav.AddressbookQueryBody(`<C:prop-filter name="FN"><C:text-match collation="i;ascii-casemap">alice example</C:text-match></C:prop-filter>`)
					ms, _, err := t.Fixtures.REPORT(ctx, ab, "1", body)
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					return nil
				},
			},
			{
				ID: "8.32-text-match-unsupported-collation", Group: "carddav", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-8-32")
					collation := "i;unadvertised-bogus"
					if !strictValidCollationIdentifier(collation) {
						t.Errorf("client fixture uses a wildcard collation identifier")
						return nil
					}
					body := dav.AddressbookQueryBody(`<C:prop-filter name="FN"><C:text-match collation="` + collation + `">x</C:text-match></C:prop-filter>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", ab, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					strictExpectError(t, "addressbook-query with unsupported collation", resp, 0, carddavNamespace, "supported-collation")
					return nil
				},
			},
		},
	})
}
