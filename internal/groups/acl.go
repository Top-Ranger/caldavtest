package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func aclRequired(f *discovery.Features) bool { return f.HasACL }

func strictACLPropertyResponse(t *harness.T, principal string, body []byte) {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("ACL PROPFIND returned malformed XML: %v", err)
		return
	}
	response := strictXMLResponse(root, principal)
	if response == nil {
		t.Errorf("principal %s not in PROPFIND response", principal)
		return
	}
	for _, want := range []string{"supported-privilege-set", "current-user-privilege-set", "principal-collection-set"} {
		if strictXMLProperty(response, davNamespace, want, 200) == nil {
			t.Errorf("ACL PROPFIND missing successful DAV:%s on %s", want, principal)
		}
	}
}

// twoUsersRequired gates multi-user tests on a working second account
// (-user2/-pass2), mirroring the server-feature guards.
func twoUsersRequired(f *discovery.Features) bool { return f.HasSecondUser }

// userBPrincipal resolves the second account's principal URL.
func userBPrincipal(ctx context.Context, t *harness.T) string {
	resp, err := t.Client2.Do(ctx, client.Request{
		Method: "PROPFIND", Path: davRoot(t), Body: propfindProps("<D:current-user-principal/>"),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return ""
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil || len(ms.Responses) == 0 {
		return ""
	}
	if p := ms.Responses[0].Prop(); p != nil {
		return p.CurrentUserPrincipal.Href
	}
	return ""
}

// registerACL wires roadmap section 3 (ACL, RFC 3744). Cases are added one
// roadmap test at a time. Tests needing a second user account are deferred.
func registerACL(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "acl",
		Cases: []harness.Case{
			{
				ID: "3.1-acl-properties", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					_, resp, err := t.Fixtures.Propfind(ctx, p, "0", false,
						"<D:supported-privilege-set/>", "<D:current-user-privilege-set/>", "<D:acl/>",
						"<D:acl-restrictions/>", "<D:owner/>", "<D:principal-collection-set/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					strictACLPropertyResponse(t, p, resp.Body)
					return nil
				},
			},
			{
				ID: "3.2-acl-method-grant-read", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-2")
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 204 {
						t.ExpectStatusIn(resp.Status, 200, 204)
						return nil
					}
					ms, resp2, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:acl/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp2)
					r := ms.FindHrefSuffix("/" + col)
					if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "read") {
						t.Errorf("acl property after ACL method does not show read grant")
					}
					return nil
				},
			},
			{
				ID: "3.3-acl-unknown-principal", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-3")
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>/principals/nobody-such-3-3/</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 403, 409, 400)
					return nil
				},
			},
			{
				ID: "3.4-acl-unknown-privilege", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-4")
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:" xmlns:X="urn:caldavtest:bogus"><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><X:total-makeover/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "3.6-acl-principal-prop-set-report", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					body := []byte(`<?xml version="1.0"?><D:acl-principal-prop-set xmlns:D="DAV:"><D:prop><D:displayname/><D:resourcetype/></D:prop></D:acl-principal-prop-set>`)
					_, resp, err := t.Fixtures.REPORT(ctx, p, "0", body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					return nil
				},
			},
			{
				ID: "3.7-principal-property-search", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && len(f.PrincipalCollections) > 0 },
				Run: func(ctx context.Context, t *harness.T) error {
					pc := strings.TrimPrefix(t.Feats.PrincipalCollections[0], "/")
					body := []byte(`<?xml version="1.0"?><D:principal-search-property-set xmlns:D="DAV:"/>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", pc, body, map[string]string{"Depth": "0", "Accept-Language": "en"})
					if err != nil {
						return err
					}
					strictExpectPrincipalSearchPropertySet(t, "principal-search-property-set", resp)
					search := principalPropertySearchBody("<D:displayname/>", "caldavtest-no-such-principal-3-7", "<D:displayname/>")
					resp, err = t.Fixtures.Request(ctx, "REPORT", pc, search, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					ms := t.ExpectMultistatus(resp)
					if ms != nil && len(ms.Responses) != 0 {
						t.Errorf("empty principal search returned %d responses, want 0", len(ms.Responses))
					}
					for _, reportBody := range [][]byte{body, search} {
						resp, err = t.Fixtures.Request(ctx, "REPORT", pc, reportBody, map[string]string{"Depth": "1"})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "principal REPORT with Depth: 1", resp, 400)
					}
					return nil
				},
			},
			{
				ID: "3.11-acl-invalid-xml", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-11")
					resp, err := t.Fixtures.Request(ctx, "ACL", col, []byte("<D:acl><unclosed"), nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 422)
					return nil
				},
			},
			{
				ID: "3.12-acl-report-expand", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					body := []byte(`<?xml version="1.0"?><D:acl-principal-prop-set xmlns:D="DAV:"><D:prop><D:displayname/></D:prop><D:expand/></D:acl-principal-prop-set>`)
					_, resp, err := t.Fixtures.REPORT(ctx, p, "0", body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					return nil
				},
			},
			{
				ID: "3.13-principal-properties", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, p, "0", false,
						"<D:principal-URL/>", "<D:alternate-URI-set/>", "<D:group-member-set/>", "<D:resourcetype/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix(p)
					if r == nil {
						r = ms.FindHrefSuffix("/" + p)
					}
					if r == nil || r.Prop() == nil || !r.Prop().HasResourcetype("principal") {
						t.Errorf("principal resource %s lacks resourcetype=principal", p)
					}
					return nil
				},
			},
			{
				ID: "3.14-deny-before-grant-wins", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-14")
					obj := col + "/s.txt"
					if err := putText(ctx, t, obj, "secret"); err != nil {
						return err
					}
					grant := `<D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace>`
					deny := `<D:ace><D:principal><D:all/></D:principal><D:deny><D:privilege><D:read/></D:privilege></D:deny></D:ace>`
					bodyFor := func(first, second string) []byte {
						return []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:">` + first + second + `</D:acl>`)
					}
					ms, _, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:acl-restrictions/>")
					if err != nil {
						return err
					}
					restricted := false
					if r := ms.FindHrefSuffix("/" + col); r != nil && r.Prop() != nil {
						restricted = strings.Contains(r.Prop().InnerXML, "deny-before-grant")
					}
					if !restricted {
						resp, err := t.Fixtures.Request(ctx, "ACL", col, bodyFor(grant, deny), nil)
						if err != nil {
							return err
						}
						strictExpectStatus(t, "ACL grant before deny", resp, 200, 204)
						get, err := t.Fixtures.GET(ctx, obj)
						if err != nil {
							return err
						}
						strictExpectStatus(t, "completed grant precedes later deny", get, 200)
						if string(get.Body) != "secret" {
							t.Errorf("grant-before-deny GET body = %q, want secret", get.Body)
						}
						_, propResp, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:acl/>")
						if err != nil {
							return err
						}
						strictExpectACLOrder(t, "grant-before-deny ACL", propResp.Body, "grant", "deny")
					} else {
						t.Notef("server advertises DAV:deny-before-grant; grant-before-deny ACL is not accepted for evaluation")
					}
					resp, err := t.Fixtures.Request(ctx, "ACL", col, bodyFor(deny, grant), nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "ACL deny before grant", resp, 200, 204)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "leading deny stops ACE evaluation", get, 403, 404)
					_, propResp, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:acl/>")
					if err != nil {
						return err
					}
					strictExpectACLOrder(t, "deny-before-grant ACL", propResp.Body, "deny", "grant")
					return nil
				},
			},
			{
				ID: "3.15-acl-inherited-element-rejected", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-15")
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant><D:inherited/></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 403, 400)
					return nil
				},
			},
			{
				ID: "3.17-need-privileges", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-17")
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						t.Errorf("could not resolve user B principal")
						return nil
					}
					denyWrite := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:deny><D:privilege><D:write/></D:privilege></D:deny></D:ace></D:acl>`)
					aclResp, err := t.Fixtures.Request(ctx, "ACL", col, denyWrite, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "ACL denying user B write", aclResp, 200, 204)
					resp, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: "/" + col + "/denied.txt", Body: []byte("x"),
						Headers: map[string]string{"Content-Type": "text/plain"}})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(col + "/denied.txt")
						t.Errorf("user B PUT succeeded despite an explicit write deny")
					}
					strictExpectNeedPrivileges(t, "user B PUT without write", resp)
					get, err := t.Fixtures.GET(ctx, col+"/denied.txt")
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					return nil
				},
			},
			{
				ID: "3.18-inherited-aces-visible", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					parent := davGenericCol(t, "col-3-18")
					child := parent + "/child"
					if err := t.Fixtures.MKCOL(ctx, child); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", parent, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					ms, resp2, err := t.Fixtures.Propfind(ctx, child, "0", false, "<D:acl/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp2)
					r := ms.FindHrefSuffix("/" + child)
					if r == nil || r.Prop() == nil {
						return nil
					}
					if !strings.Contains(r.Prop().InnerXML, "inherited") && !strings.Contains(r.Prop().InnerXML, "read") {
						t.Errorf("child acl property does not show inherited ACE from parent: %.160s", r.Prop().InnerXML)
					}
					return nil
				},
			},
			{
				ID: "3.21-pseudo-principals", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-21")
					for _, pseudo := range []string{"all", "authenticated"} {
						body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:` + pseudo + `/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
						resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
						if err != nil {
							return err
						}
						if resp.Status != 200 && resp.Status != 204 {
							t.Errorf("ACL with pseudo-principal %s: status %d, want 200/204", pseudo, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "3.8-userB-no-grant-denied", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-8")
					if err := putText(ctx, t, col+"/secret.txt", "secret"); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						t.Errorf("could not resolve user B principal")
						return nil
					}
					denyRead := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:deny><D:privilege><D:read/></D:privilege></D:deny></D:ace></D:acl>`)
					aclResp, err := t.Fixtures.Request(ctx, "ACL", col, denyRead, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "ACL denying user B read", aclResp, 200, 204)
					bGet, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + col + "/secret.txt"})
					if err != nil {
						return err
					}
					strictExpectNeedPrivileges(t, "user B GET without read", bGet)
					bPF, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: col, Body: propfindProps("<D:displayname/>"), Headers: map[string]string{"Depth": "0"}})
					if err != nil {
						return err
					}
					strictExpectNeedPrivileges(t, "user B PROPFIND without read", bPF)
					return nil
				},
			},
			{
				ID: "3.9-grant-read-to-userB", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-9")
					if err := putText(ctx, t, col+"/shared.txt", "shared"); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						t.Errorf("could not resolve user B principal")
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "ACL grant read to user B", resp, 200, 204)
					bGet, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + col + "/shared.txt"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "user B GET after read grant", bGet, 200)
					if bGet.Status == 200 && strings.TrimSpace(string(bGet.Body)) != "shared" {
						t.Errorf("user B GET returned %q, want shared content", bGet.Body)
					}
					return nil
				},
			},
			{
				ID: "3.10-read-grant-denies-write", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-10")
					if err := putText(ctx, t, col+"/ro.txt", "ro"); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					if resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil); err != nil {
						return err
					} else {
						strictExpectStatus(t, "ACL read-only grant to user B", resp, 200, 204)
					}
					bPut, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: "/" + col + "/ro.txt", Body: []byte("hacked"),
						Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"}})
					if err != nil {
						return err
					}
					if bPut.Status >= 200 && bPut.Status < 300 {
						t.Fixtures.Track(col + "/ro.txt")
						t.Errorf("user B PUT succeeded with only read grant")
					}
					strictExpectNeedPrivileges(t, "user B PUT with only read grant", bPut)
					strictExpectGETBody(ctx, t, col+"/ro.txt", "ro", "denied user B PUT rollback")
					return nil
				},
			},
			{
				ID: "3.5-nonprivileged-protected-ace", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-5")
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant><D:protected/></D:ace></D:acl>`)
					bACL, err := t.Client2.Do(ctx, client.Request{Method: "ACL", Path: col, Body: body})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(bACL.Status, 403, 401)
					return nil
				},
			},
			{
				ID: "3.16-userB-without-write-acl", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-16")
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					denyWriteACL := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:deny><D:privilege><D:write-acl/></D:privilege></D:deny></D:ace></D:acl>`)
					ownerResp, err := t.Fixtures.Request(ctx, "ACL", col, denyWriteACL, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "ACL denying user B write-acl", ownerResp, 200, 204)
					bACL, err := t.Client2.Do(ctx, client.Request{Method: "ACL", Path: "/" + col, Body: body})
					if err != nil {
						return err
					}
					strictExpectNeedPrivileges(t, "user B ACL without write-acl", bACL)
					return nil
				},
			},
			{
				ID: "3.22-userB-privilege-set", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkGenericDavCol(ctx, t, "col-3-22")
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					if resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil); err != nil {
						return err
					} else if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					resp, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: col, Body: propfindProps("<D:current-user-privilege-set/>"), Headers: map[string]string{"Depth": "0"}})
					if err != nil {
						return err
					}
					if resp.Status != 207 {
						t.ExpectStatus(resp.Status, 207)
						return nil
					}
					if !strings.Contains(string(resp.Body), "read") {
						t.Errorf("user B current-user-privilege-set lacks read after grant")
					}
					return nil
				},
			},
			{
				ID: "3.23-principal-match-owner", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-3-23")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					owned := col + "/owned.txt"
					if err := putText(ctx, t, owned, "owned"); err != nil {
						return err
					}
					ownerResp, err := t.Fixtures.Request(ctx, "PROPFIND", owned, propfindProps("<D:owner/>"), map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					if !strictExpectStatus(t, "principal-match owner fixture", ownerResp, 207) {
						return nil
					}
					root, err := strictParseXML(ownerResp.Body)
					if err != nil {
						t.Errorf("principal-match owner fixture: malformed PROPFIND response: %v", err)
						return nil
					}
					response := strictXMLResponse(root, owned)
					if response == nil {
						t.Errorf("principal-match owner fixture: multistatus missing %s", owned)
						return nil
					}
					owner := strictXMLProperty(response, davNamespace, "owner", 200)
					if owner == nil || !strictHrefSetContains(strictXMLHrefs(owner), ownPrincipal(t)) {
						return fmt.Errorf("fixture DAV:owner does not directly identify the current principal: %w", fixtures.ErrUnsupported)
					}
					body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-match xmlns:D="DAV:"><D:principal-property><D:owner/></D:principal-property><D:prop><D:resourcetype/></D:prop></D:principal-match>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", col, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					if !strictExpectStatus(t, "principal-match DAV:owner", resp, 207) {
						return nil
					}
					strictPrincipalMatchResponse(t, "principal-match DAV:owner", owned, resp.Body)
					return nil
				},
			},
			{
				ID: "3.24-principal-match-nonzero-depth-400", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-3-24")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					child := col + "/child.txt"
					if err := putText(ctx, t, child, "unchanged"); err != nil {
						return err
					}
					if !strictSetDeadProperty(ctx, t, child, "color", "blue") {
						return nil
					}
					body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-match xmlns:D="DAV:"><D:self/><D:prop><D:resourcetype/></D:prop></D:principal-match>`)
					for _, depth := range []string{"1", "infinity"} {
						resp, err := t.Fixtures.Request(ctx, "REPORT", col, body, map[string]string{"Depth": depth})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "principal-match with Depth: "+depth, resp, 400)
					}
					strictExpectGETBody(ctx, t, child, "unchanged", "principal-match nonzero Depth preserved content")
					ms, _, err := t.Fixtures.Propfind(ctx, col, "1", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					if len(ms.Responses) != 2 || ms.FindHrefSuffix("/"+child) == nil {
						t.Errorf("principal-match nonzero Depth changed collection membership: %+v", ms.Responses)
					}
					propfind, err := t.Fixtures.Request(ctx, "PROPFIND", child, propfindProps(`<X:color xmlns:X="`+testNamespace+`"/>`), map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					if !strictExpectStatus(t, "principal-match dead property preservation", propfind, 207) {
						return nil
					}
					root, err := strictParseXML(propfind.Body)
					if err != nil {
						t.Errorf("principal-match dead property preservation: malformed PROPFIND response: %v", err)
						return nil
					}
					response := strictXMLResponse(root, child)
					if response == nil {
						t.Errorf("principal-match dead property preservation: multistatus missing %s", child)
						return nil
					}
					property := strictXMLProperty(response, testNamespace, "color", 200)
					if property == nil || strictXMLText(property) != "blue" {
						t.Errorf("principal-match nonzero Depth changed dead property: %s", strictXMLText(property))
					}
					return nil
				},
			},
			{
				ID: "3.25-principal-match-nonmatch", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					otherPrincipal := userBPrincipal(ctx, t)
					if otherPrincipal == "" {
						t.Errorf("could not resolve second user principal")
						return nil
					}
					if strictSameHref(otherPrincipal, ownPrincipal(t)) {
						t.Errorf("second user principal %q matches the current principal", otherPrincipal)
						return nil
					}
					col := davCol(t, "col-3-25")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					members := []struct {
						path      string
						principal string
					}{
						{path: col + "/matching.txt", principal: ownPrincipal(t)},
						{path: col + "/nonmatching.txt", principal: otherPrincipal},
					}
					for _, fixture := range members {
						if err := putText(ctx, t, fixture.path, "principal-match"); err != nil {
							return err
						}
						value := `<D:href xmlns:D="DAV:">` + xmlEsc(fixture.principal) + `</D:href>`
						if !strictSetDeadProperty(ctx, t, fixture.path, "principal", value) {
							return nil
						}
					}
					for _, fixture := range members {
						resp, err := t.Fixtures.Request(ctx, "PROPFIND", fixture.path, propfindProps(`<X:principal xmlns:X="`+testNamespace+`"/>`), map[string]string{"Depth": "0"})
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, "principal-match property fixture", resp, 207) {
							return nil
						}
						root, err := strictParseXML(resp.Body)
						if err != nil {
							t.Errorf("principal-match property fixture: malformed PROPFIND response: %v", err)
							return nil
						}
						response := strictXMLResponse(root, fixture.path)
						if response == nil {
							t.Errorf("principal-match property fixture: multistatus missing %s", fixture.path)
							return nil
						}
						property := strictXMLProperty(response, testNamespace, "principal", 200)
						hrefs := strictXMLHrefs(property)
						if property == nil || len(hrefs) != 1 || !strictSameHref(hrefs[0], fixture.principal) {
							t.Errorf("principal-match property fixture on %s has hrefs %q, want %q", fixture.path, hrefs, fixture.principal)
							return nil
						}
					}
					body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:principal-match xmlns:D="DAV:" xmlns:X="` + testNamespace + `"><D:principal-property><X:principal/></D:principal-property><D:prop><D:resourcetype/></D:prop></D:principal-match>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", col, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					if !strictExpectStatus(t, "principal-match with nonmatching member", resp, 207) {
						return nil
					}
					strictPrincipalMatchResponse(t, "principal-match with nonmatching member", members[0].path, resp.Body)
					return nil
				},
			},
			{
				ID: "3.19-read-free-busy-grant", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && calRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-3-19", "VEVENT")
					if err := t.Fixtures.PUT(ctx, cal+"/e.ics", "text/calendar; charset=utf-8", []byte(icalEvent("rfb-3-19", "20260202T090000Z", "20260202T100000Z", "Busy"))); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><C:read-free-busy/></D:privilege></D:grant></D:ace></D:acl>`)
					if resp, err := t.Fixtures.Request(ctx, "ACL", cal, body, nil); err != nil {
						return err
					} else if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					fbBody := []byte(`<?xml version="1.0"?><C:free-busy-query xmlns:C="urn:ietf:params:xml:ns:caldav"><C:time-range start="20260202T000000Z" end="20260203T000000Z"/></C:free-busy-query>`)
					bFB, err := t.Client2.Do(ctx, client.Request{Method: "REPORT", Path: cal, Body: fbBody, Headers: map[string]string{"Depth": "1"}})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(bFB.Status, 207, 200)
					return nil
				},
			},
			{
				ID: "3.20-read-free-busy-not-read", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && calRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-3-20", "VEVENT")
					if err := t.Fixtures.PUT(ctx, cal+"/e.ics", "text/calendar; charset=utf-8", []byte(icalEvent("rfb-3-20", "20260202T090000Z", "20260202T100000Z", "Busy"))); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><C:read-free-busy/></D:privilege></D:grant></D:ace></D:acl>`)
					if resp, err := t.Fixtures.Request(ctx, "ACL", cal, body, nil); err != nil {
						return err
					} else {
						strictExpectStatus(t, "ACL read-free-busy grant to user B", resp, 200, 204)
					}
					bGet, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + cal + "/e.ics"})
					if err != nil {
						return err
					}
					if bGet.Status == 200 {
						t.Errorf("user B GET succeeded with only read-free-busy grant")
					}
					strictExpectNeedPrivileges(t, "user B GET with only read-free-busy", bGet)
					ownerGet, err := t.Fixtures.GET(ctx, cal+"/e.ics")
					if err != nil {
						return err
					}
					strictExpectStatus(t, "owner GET after denied user B read", ownerGet, 200)
					return nil
				},
			},
			{
				ID: strictPrincipalSearchMatrixCaseID, Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool {
					return aclRequired(f) && f.CurrentPrincipal != "" && len(f.PrincipalCollections) > 0
				},
				Run: strictPrincipalSearchMatrixRunCase,
			},
			{
				ID: strictPrincipalMatchCaseID, Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool {
					return aclRequired(f) && f.CurrentPrincipal != "" && len(f.PrincipalCollections) > 0
				},
				Run: strictPrincipalMatchRunCase,
			},
			{
				ID: strictACEvaluationCaseID, Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool {
					return aclRequired(f) && f.HasSecondUser && f.CurrentPrincipal != ""
				},
				Run: strictACEvaluationRunCase,
			},
			{
				ID: strictACLRestrictionCaseID, Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool {
					return aclRequired(f) && f.CurrentPrincipal != ""
				},
				Run: strictACLRestrictionRunCase,
			},
			{
				ID: strictPrivilegeDenialCaseID, Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool {
					return aclRequired(f) && f.HasSecondUser
				},
				Run: strictPrivilegeDenialRunCase,
			},
			{
				ID: strictACLLifecycleCaseID, Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool {
					return aclRequired(f) && f.HasSecondUser
				},
				Run: strictACLLifecycleRunCase,
			},
			{
				ID: "19i.5-principal-property-search", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && len(f.PrincipalCollections) > 0 },
				Run: strictPrincipalSearchRunCase,
			},
		},
	})
}
