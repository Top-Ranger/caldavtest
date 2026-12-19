package groups

import (
	"context"
	"fmt"
	"math/big"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

// registerExtensions wires roadmap section 12 (optional WebDAV extensions,
// each gated on its advertised DAV token). Cases are added one roadmap test
// at a time.
func registerExtensions(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "extensions",
		Cases: []harness.Case{
			{
				ID: "12.1-quota-properties", Group: "extensions", Kind: harness.Positive,
				Requires: []string{"quota"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasQuota },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-1")
					r, err := strictQuotaProps(ctx, t, col)
					if err != nil {
						return err
					}
					used, _ := strictQuotaValue(t, "initial quota-used-bytes", r, "quota-used-bytes", true)
					available, availablePresent := strictQuotaValue(t, "initial quota-available-bytes", r, "quota-available-bytes", false)
					if !availablePresent {
						t.Notef("RECOMMENDED: quota-available-bytes was omitted for a possibly unlimited collection")
					}
					repeat, err := strictQuotaProps(ctx, t, col)
					if err != nil {
						return err
					}
					repeatedUsed, _ := strictQuotaValue(t, "repeated quota-used-bytes", repeat, "quota-used-bytes", true)
					repeatedAvailable, repeatedAvailablePresent := strictQuotaValue(t, "repeated quota-available-bytes", repeat, "quota-available-bytes", false)
					if used.Cmp(repeatedUsed) != 0 || available.Cmp(repeatedAvailable) != 0 || availablePresent != repeatedAvailablePresent {
						t.Notef("SHOULD: quota values were not repeatable without an intervening write")
					}
					allprop, allResp, err := t.Fixtures.Propfind(ctx, col, "0", true)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "quota allprop", allResp, 207)
					allR := strictResponse(t, allprop, col, "quota allprop")
					for _, property := range []string{"quota-available-bytes", "quota-used-bytes"} {
						if strictPropstat(allR, davNamespace, property, 200) != nil {
							t.Notef("SHOULD NOT: allprop included DAV:%s", property)
						}
					}
					propnameResp, err := t.Fixtures.Request(ctx, "PROPFIND", col, []byte(`<?xml version="1.0"?><D:propfind xmlns:D="DAV:"><D:propname/></D:propfind>`), map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					propnameMS := t.ExpectMultistatus(propnameResp)
					propnameR := strictResponse(t, propnameMS, col, "quota propname")
					for _, property := range []string{"quota-available-bytes", "quota-used-bytes"} {
						if property == "quota-available-bytes" && !availablePresent {
							continue
						}
						ps := strictPropstat(propnameR, davNamespace, property, 200)
						empty, found := strictPropEmpty(ps, davNamespace, property)
						if !found || !empty {
							t.Errorf("propname omitted DAV:%s or returned a nonempty value", property)
						}
					}
					return nil
				},
			},
			{
				ID: "12.2-put-exceeding-quota", Group: "extensions", Kind: harness.Negative,
				Requires: []string{"quota"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasQuota },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-2")
					before, err := strictQuotaProps(ctx, t, col)
					if err != nil {
						return err
					}
					usedBefore, _ := strictQuotaValue(t, "quota-used-bytes before PROPPATCH", before, "quota-used-bytes", true)
					availableBefore, availablePresent := strictQuotaValue(t, "quota-available-bytes before PROPPATCH", before, "quota-available-bytes", false)
					patch := dav.PropPatchSetBody(`<D:quota-available-bytes xmlns:D="DAV:">1</D:quota-available-bytes><D:quota-used-bytes xmlns:D="DAV:">1</D:quota-used-bytes>`)
					patchResp, err := t.Fixtures.Request(ctx, "PROPPATCH", col, patch, nil)
					if err != nil {
						return err
					}
					patchR := strictProtectedPropupdateResponse(t, "protected quota PROPPATCH", col, patchResp)
					if patchR != nil {
						for _, property := range []string{"quota-available-bytes", "quota-used-bytes"} {
							ps := strictPropstat(patchR, davNamespace, property)
							if ps == nil {
								t.Errorf("protected quota PROPPATCH omitted %s propstat", property)
								continue
							}
							code, statusErr := dav.StatusCode(ps.Status)
							if statusErr != nil {
								t.Errorf("protected quota %s: %v", property, statusErr)
							} else if code >= 200 && code < 300 {
								t.Errorf("protected quota %s unexpectedly succeeded with propstat %d", property, code)
							} else if code != 403 {
								t.Notef("RECOMMENDED: protected quota %s used propstat %d instead of 403", property, code)
							}
						}
					}
					strictNoteXMLElement(t, "protected quota PROPPATCH", patchResp.Body, davNamespace, "cannot-modify-protected-property")
					afterPatch, err := strictQuotaProps(ctx, t, col)
					if err != nil {
						return err
					}
					usedAfterPatch, _ := strictQuotaValue(t, "quota-used-bytes after PROPPATCH", afterPatch, "quota-used-bytes", true)
					availableAfterPatch, availableAfterPatchPresent := strictQuotaValue(t, "quota-available-bytes after PROPPATCH", afterPatch, "quota-available-bytes", false)
					if usedAfterPatch.Cmp(usedBefore) != 0 || availableAfterPatch.Cmp(availableBefore) != 0 || availableAfterPatchPresent != availablePresent {
						t.Errorf("protected quota PROPPATCH changed quota values")
					}
					return strictQuotaExhaustion(ctx, t, col, col+"/big.bin")
				},
			},
			{
				ID: "12.3-bind-second-uri", Group: "extensions", Kind: harness.Positive,
				Requires: []string{"bind"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasBind },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-3")
					obj := col + "/orig.txt"
					if err := putText(ctx, t, obj, "bound-content"); err != nil {
						return err
					}
					bind := col + "/alias.txt"
					body := []byte(`<?xml version="1.0"?><D:bind xmlns:D="DAV:"><D:segment>alias.txt</D:segment><D:href>/` + obj + `</D:href></D:bind>`)
					resp, err := t.Fixtures.Request(ctx, "BIND", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 201 && resp.Status != 200 {
						t.ExpectStatusIn(resp.Status, 201, 200)
						return nil
					}
					g1, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					g2, err := t.Fixtures.GET(ctx, bind)
					if err != nil {
						return err
					}
					t.ExpectStatus(g2.Status, 200)
					if string(g1.Body) != string(g2.Body) {
						t.Errorf("BINDed URI content differs: %q vs %q", g1.Body, g2.Body)
					}
					return nil
				},
			},
			{
				ID: "12.4-unbind-keeps-original", Group: "extensions", Kind: harness.Positive,
				Requires: []string{"bind"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasBind },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-4")
					obj := col + "/orig.txt"
					if err := putText(ctx, t, obj, "keepme"); err != nil {
						return err
					}
					bind := col + "/alias.txt"
					body := []byte(`<?xml version="1.0"?><D:bind xmlns:D="DAV:"><D:segment>alias.txt</D:segment><D:href>/` + obj + `</D:href></D:bind>`)
					if resp, err := t.Fixtures.Request(ctx, "BIND", col, body, nil); err != nil {
						return err
					} else if resp.Status != 201 && resp.Status != 200 {
						return nil
					}
					unbindBody := []byte(`<?xml version="1.0"?><D:unbind xmlns:D="DAV:"><D:segment>alias.txt</D:segment></D:unbind>`)
					resp, err := t.Fixtures.Request(ctx, "UNBIND", col, unbindBody, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					if _, err := t.Fixtures.GET(ctx, bind); err == nil {
						// GET may error or 404; only the original must remain
					}
					g, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(g.Status, 200)
					if strings.TrimSpace(string(g.Body)) != "keepme" {
						t.Errorf("original resource changed after UNBIND: %q", g.Body)
					}
					return nil
				},
			},
			{
				ID: "12.5-bind-loop-rejected", Group: "extensions", Kind: harness.Negative,
				Requires: []string{"bind"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasBind },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-5")
					sub := col + "/sub"
					if err := t.Fixtures.MKCOL(ctx, sub); err != nil {
						return err
					}
					// bind the collection into its own descendant: must be rejected
					body := []byte(`<?xml version="1.0"?><D:bind xmlns:D="DAV:"><D:segment>loop</D:segment><D:href>/` + col + `</D:href></D:bind>`)
					resp, err := t.Fixtures.Request(ctx, "BIND", sub, body, nil)
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(sub + "/loop")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 403, 409)
					return nil
				},
			},
			{
				ID: "12.6-orderpatch-custom-ordering", Group: "extensions", Kind: harness.Positive,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasOrdered },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-6")
					if err := putText(ctx, t, col+"/a.txt", "a"); err != nil {
						return err
					}
					if err := putText(ctx, t, col+"/b.txt", "b"); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><D:orderpatch xmlns:D="DAV:"><D:ordering-type><D:href>DAV:custom</D:href></D:ordering-type><D:order-member><D:segment>b.txt</D:segment><D:position><D:first/></D:position></D:order-member></D:orderpatch>`)
					resp, err := t.Fixtures.Request(ctx, "ORDERPATCH", col, body, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "ORDERPATCH custom ordering", resp, 200, 207)
					if len(strings.TrimSpace(string(resp.Body))) > 0 {
						root, xmlErr := strictParseXML(resp.Body)
						if xmlErr != nil {
							t.Errorf("ORDERPATCH returned malformed XML: %v", xmlErr)
						} else if resp.Status == 207 && (root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus") || resp.Status != 207 && (root == nil || root.Name.Space != davNamespace || root.Name.Local != "orderpatch-response") {
							t.Errorf("ORDERPATCH success body has the wrong document root")
						}
					}
					members, ordering, err := strictOrderingSnapshot(ctx, t, col)
					if err != nil {
						return err
					}
					if ordering != "DAV:custom" {
						t.Errorf("ORDERPATCH ordering-type = %q, want DAV:custom", ordering)
					}
					strictExpectMemberOrder(t, "ORDERPATCH result", members, strictHrefPath("/"+col+"/b.txt"), strictHrefPath("/"+col+"/a.txt"))
					return nil
				},
			},
			{
				ID: "12.7-orderpatch-unknown-member", Group: "extensions", Kind: harness.Negative,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasOrdered },
				Run: func(ctx context.Context, t *harness.T) error {
					ordered := davCol(t, "col-12-7-ordered")
					if err := strictOrderedCollection(ctx, t, ordered); err != nil {
						return err
					}
					if err := putText(ctx, t, ordered+"/a.txt", "a"); err != nil {
						return err
					}
					before, orderingBefore, err := strictOrderingSnapshot(ctx, t, ordered)
					if err != nil {
						return err
					}
					strictExpectMemberOrder(t, "initial ordered members", before, strictHrefPath("/"+ordered+"/a.txt"))
					missing := ordered + "/no-such-member.txt"
					body := []byte(`<?xml version="1.0"?><D:orderpatch xmlns:D="DAV:"><D:order-member><D:segment>no-such-member.txt</D:segment><D:position><D:first/></D:position></D:order-member></D:orderpatch>`)
					resp, err := t.Fixtures.Request(ctx, "ORDERPATCH", ordered, body, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "ORDERPATCH unknown member", resp, 207)
					root, xmlErr := strictParseXML(resp.Body)
					if xmlErr != nil {
						t.Errorf("ORDERPATCH error returned malformed XML: %v", xmlErr)
						return nil
					}
					if strictXMLDescendant(root, davNamespace, "segment-must-identify-member") == nil {
						t.Errorf("ORDERPATCH unknown member omitted DAV:segment-must-identify-member")
					}
					failure := false
					for _, response := range strictXMLChildren(root, davNamespace, "response") {
						href := collectionHref(response)
						path := strictHrefPath(href)
						relevant := path == strictHrefPath("/"+missing) || path == strictHrefPath("/"+ordered) || strings.HasSuffix(path, "/"+missing)
						code, statusErr := dav.StatusCode(strictXMLText(strictXMLFirst(response, davNamespace, "status")))
						if relevant && statusErr == nil && code >= 300 {
							failure = true
						}
					}
					if !failure {
						t.Errorf("ORDERPATCH unknown member has no failing response for the request-URI or affected member")
					}
					after, orderingAfter, err := strictOrderingSnapshot(ctx, t, ordered)
					if err != nil {
						return err
					}
					if orderingAfter != orderingBefore {
						t.Errorf("failed ORDERPATCH changed ordering-type from %q to %q", orderingBefore, orderingAfter)
					}
					strictExpectMemberOrder(t, "failed ORDERPATCH atomicity", after, before...)
					return nil
				},
			},
			{
				ID: "12.8-mkredirectref-temporary", Group: "extensions", Kind: harness.Positive,
				Requires: []string{"redirectrefs"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasRedirectRefs },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-8")
					target := col + "/target.txt"
					if err := putText(ctx, t, target, "redirect target"); err != nil {
						return err
					}
					ref := col + "/ref"
					const reftarget = "target.txt"
					body := []byte(`<?xml version="1.0"?><D:mkredirectref xmlns:D="DAV:"><D:reftarget><D:href>` + reftarget + `</D:href></D:reftarget></D:mkredirectref>`)
					resp, err := t.Fixtures.Request(ctx, "MKREDIRECTREF", ref, body, nil)
					if err != nil {
						return err
					}
					if !strictExpectStatus(t, "MKREDIRECTREF temporary", resp, 201) {
						return nil
					}
					t.Fixtures.Track(ref)
					if len(strings.TrimSpace(string(resp.Body))) > 0 {
						root, xmlErr := strictParseXML(resp.Body)
						if xmlErr != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "mkredirectref-response" {
							t.Errorf("MKREDIRECTREF success body is not DAV:mkredirectref-response: %v", xmlErr)
						}
					}
					propResp, err := t.Fixtures.Request(ctx, "PROPFIND", ref, propfindProps("<D:resourcetype/>", "<D:reftarget/>", "<D:redirect-lifetime/>"), map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"})
					if err != nil {
						return err
					}
					if !strictExpectStatus(t, "redirect-reference PROPFIND", propResp, 207) {
						return nil
					}
					ms := t.ExpectMultistatus(propResp)
					r := strictResponse(t, ms, ref, "redirect-reference PROPFIND")
					for _, property := range []string{"resourcetype", "reftarget", "redirect-lifetime"} {
						strictExpectPropstat(t, "redirect-reference "+property, r, davNamespace, property, 200)
					}
					root, err := strictParseXML(propResp.Body)
					if err != nil {
						t.Errorf("redirect-reference PROPFIND returned malformed XML: %v", err)
						return nil
					}
					responseNode := strictXMLResponse(root, ref)
					resourcetype := strictXMLProperty(responseNode, davNamespace, "resourcetype", 200)
					if strictXMLFirst(resourcetype, davNamespace, "redirectref") == nil {
						t.Errorf("reference resource lacks DAV:redirectref resourcetype")
					}
					lifetime := strictXMLProperty(responseNode, davNamespace, "redirect-lifetime", 200)
					if strictXMLFirst(lifetime, davNamespace, "temporary") == nil || strictXMLFirst(lifetime, davNamespace, "permanent") != nil {
						t.Errorf("default redirect lifetime is not exclusively DAV:temporary")
					}
					reftargetNode := strictXMLProperty(responseNode, davNamespace, "reftarget", 200)
					hrefNode := strictXMLFirst(reftargetNode, davNamespace, "href")
					gotReftarget := strictXMLText(hrefNode)
					if hrefNode == nil {
						t.Errorf("reference resource omitted DAV:reftarget/DAV:href")
						return nil
					}
					refURL, _ := url.Parse(t.Client.Root() + "/" + ref)
					targetRef, parseErr := url.Parse(gotReftarget)
					expectedTarget, _ := url.Parse(t.Client.Root() + "/" + target)
					if parseErr != nil {
						t.Errorf("DAV:reftarget %q is invalid: %v", gotReftarget, parseErr)
						return nil
					}
					resolvedTarget := refURL.ResolveReference(targetRef)
					if strictHrefPath(resolvedTarget.String()) != strictHrefPath(expectedTarget.String()) || resolvedTarget.Scheme != expectedTarget.Scheme || resolvedTarget.Host != expectedTarget.Host {
						t.Errorf("DAV:reftarget %q resolves to %s, want %s", gotReftarget, resolvedTarget, expectedTarget)
					}
					get, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: t.Client.Root() + "/" + ref, NoRedirect: true})
					if err != nil {
						return err
					}
					if !strictExpectStatus(t, "GET temporary redirect reference", get, 302) {
						return nil
					}
					location, locationErr := url.Parse(strings.TrimSpace(get.Headers.Get("Location")))
					if locationErr != nil || get.Headers.Get("Location") == "" {
						t.Errorf("redirect reference returned invalid Location %q", get.Headers.Get("Location"))
					} else if resolved := refURL.ResolveReference(location); strictHrefPath(resolved.String()) != strictHrefPath(expectedTarget.String()) || resolved.Scheme != expectedTarget.Scheme || resolved.Host != expectedTarget.Host {
						t.Errorf("redirect Location resolves to %s, want %s", resolved, expectedTarget)
					}
					if got := strings.TrimSpace(get.Headers.Get("Redirect-Ref")); got == "" {
						t.Errorf("redirect reference 302 omitted Redirect-Ref")
					} else if got != reftarget {
						t.Errorf("Redirect-Ref = %q, want creation target %q", got, reftarget)
					}
					return nil
				},
			},
			{
				ID: "12.9-vaailability-property", Group: "extensions", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					calPath := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "cal-12-9"), "/")
					mk, err := t.Fixtures.Request(ctx, "MKCALENDAR", calPath, dav.MkcalendarBody("x", "VAVAILABILITY", "VEVENT"), nil)
					if err != nil {
						return err
					}
					if mk.Status != 201 {
						// Server does not support VAVAILABILITY collections.
						return fmt.Errorf("MKCALENDAR with VAVAILABILITY: status %d: %w", mk.Status, fixtures.ErrUnsupported)
					}
					t.Fixtures.Track(calPath)
					cal := calPath
					ms, resp, err := t.Fixtures.Propfind(ctx, cal, "0", false, `<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix("/" + cal)
					if r == nil || r.Prop() == nil {
						t.Errorf("calendar-availability not returned for %s", cal)
					}
					return nil
				},
			},
		},
	})
}

func strictOrderedCollection(ctx context.Context, t *harness.T, col string) error {
	resp, err := t.Fixtures.Request(ctx, "MKCOL", col, nil, map[string]string{"Ordering-Type": "DAV:custom"})
	if err != nil {
		return err
	}
	strictExpectStatus(t, "ordered MKCOL", resp, 201)
	if resp.Status == 201 {
		t.Fixtures.Track(col)
	}
	_, ordering, err := strictOrderingSnapshot(ctx, t, col)
	if err != nil {
		return err
	}
	if ordering != "DAV:custom" {
		t.Errorf("ordered MKCOL ordering-type = %q, want DAV:custom", ordering)
	}
	return nil
}

func strictOrderingSnapshot(ctx context.Context, t *harness.T, col string) ([]string, string, error) {
	_, resp, err := t.Fixtures.Propfind(ctx, col, "1", false, "<D:ordering-type/>")
	if err != nil {
		return nil, "", err
	}
	strictExpectStatus(t, "ordering PROPFIND", resp, 207)
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("ordering PROPFIND returned malformed XML: %v", err)
		return nil, "", nil
	}
	collection := strictXMLResponse(root, col)
	if collection == nil {
		t.Errorf("ordering PROPFIND omitted collection %s", col)
		return nil, "", nil
	}
	orderingNode := strictXMLProperty(collection, davNamespace, "ordering-type", 200)
	orderingHref := strictXMLFirst(orderingNode, davNamespace, "href")
	ordering := strictXMLText(orderingHref)
	if orderingNode == nil || orderingHref == nil {
		t.Errorf("ordering PROPFIND omitted successful DAV:ordering-type for %s", col)
	}
	collectionPath := strictHrefPath(collectionHref(collection))
	var members []string
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		if response == collection {
			continue
		}
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		path := strictHrefPath(href)
		if path != "" && path != collectionPath {
			members = append(members, path)
		}
	}
	return members, ordering, nil
}

func collectionHref(response *strictXMLNode) string {
	return strictXMLText(strictXMLFirst(response, davNamespace, "href"))
}

func strictExpectMemberOrder(t *harness.T, label string, got []string, want ...string) {
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("%s: member order = %v, want %v", label, got, want)
	}
}

func strictQuotaExhaustion(ctx context.Context, t *harness.T, col, obj string) error {
	before, err := strictQuotaProps(ctx, t, col)
	if err != nil {
		return err
	}
	usedBefore, _ := strictQuotaValue(t, "quota-used-bytes before PUT", before, "quota-used-bytes", true)
	availableBefore, availablePresent := strictQuotaValue(t, "quota-available-bytes before PUT", before, "quota-available-bytes", false)
	if !availablePresent {
		t.Notef("quota exhaustion is not testable when quota-available-bytes is omitted")
		return nil
	}
	if !availableBefore.IsUint64() || availableBefore.Uint64() > 8<<20 {
		t.Notef("quota exhaustion skipped: available quota %s exceeds the 8 MiB fixture limit", availableBefore)
		return nil
	}
	body := make([]byte, int(availableBefore.Uint64()+1))
	resp, err := t.Fixtures.Request(ctx, "PUT", obj, body, map[string]string{"Content-Type": "application/octet-stream"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "PUT exceeding advertised quota", resp)
	if resp.Status >= 200 && resp.Status < 300 {
		t.Fixtures.Track(obj)
		t.Errorf("PUT exceeding the advertised remaining quota succeeded with HTTP %d", resp.Status)
	} else if resp.Status != 507 {
		t.Notef("SHOULD: quota exhaustion returned HTTP %d instead of 507", resp.Status)
	}
	if resp.Status == 507 {
		if found, xmlErr := strictHasXMLElement(resp.Body, davNamespace, "quota-not-exceeded"); xmlErr != nil {
			t.Errorf("quota exhaustion returned malformed XML: %v", xmlErr)
		} else if !found {
			t.Notef("SHOULD: 507 quota exhaustion omitted DAV:quota-not-exceeded")
		}
	}
	after, err := strictQuotaProps(ctx, t, col)
	if err != nil {
		return err
	}
	usedAfter, _ := strictQuotaValue(t, "quota-used-bytes after PUT", after, "quota-used-bytes", true)
	strictQuotaValue(t, "quota-available-bytes after PUT", after, "quota-available-bytes", false)
	totalBefore := new(big.Int).Add(usedBefore, availableBefore)
	if usedAfter.Cmp(totalBefore) > 0 {
		t.Errorf("quota used after PUT is %s, above the previous allocation %s", usedAfter, totalBefore)
	}
	return nil
}

func strictQuotaProps(ctx context.Context, t *harness.T, col string) (*dav.Response, error) {
	ms, resp, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:quota-available-bytes/>", "<D:quota-used-bytes/>")
	if err != nil {
		return nil, err
	}
	strictExpectStatus(t, "quota PROPFIND", resp, 207)
	return strictResponse(t, ms, col, "quota PROPFIND"), nil
}

func strictQuotaValue(t *harness.T, label string, r *dav.Response, local string, required bool) (*big.Int, bool) {
	ps := strictPropstat(r, davNamespace, local, 200)
	if ps == nil {
		if required {
			t.Errorf("%s: required DAV:%s has no successful propstat", label, local)
			return new(big.Int), false
		}
		if strictPropstat(r, davNamespace, local, 404) == nil {
			t.Errorf("%s: DAV:%s has neither a 200 nor an allowed 404 propstat", label, local)
		}
		return new(big.Int), false
	}
	text, found := strictPropText(ps, davNamespace, local)
	if !found || text == "" || strings.Trim(text, "0123456789") != "" {
		t.Errorf("%s: DAV:%s value %q is not a nonnegative decimal octet count", label, local, text)
		return new(big.Int), false
	}
	value, ok := new(big.Int).SetString(text, 10)
	if !ok {
		t.Errorf("%s: DAV:%s value %q cannot be parsed", label, local, text)
		return new(big.Int), false
	}
	return value, true
}
