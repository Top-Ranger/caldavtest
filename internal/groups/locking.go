package groups

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func normalizeWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func lockRequired(f *discovery.Features) bool { return f.Allow["LOCK"] }

func strictSharedLockCapability(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:supportedlock/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return err
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return fmt.Errorf("%s returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want 207", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed multistatus XML: %v", label, err)
		return err
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		t.Errorf("%s returned %d responses, want exactly one", label, len(responses))
		return fmt.Errorf("%s returned %d responses", label, len(responses))
	}
	hrefs := strictXMLChildren(responses[0], davNamespace, "href")
	if len(hrefs) != 1 {
		t.Errorf("%s target requires one DAV:href", label)
		return fmt.Errorf("%s target requires one DAV:href", label)
	}
	resolved, err := strictPrincipalSearchResolveResponse(t.Client, response, strictXMLText(hrefs[0]))
	if err != nil {
		t.Errorf("%s has an invalid target href: %v", label, err)
		return err
	}
	if strictPrincipalMatchPath(resolved) != strictPrincipalMatchPath(path) {
		t.Errorf("%s target href %q does not match %q", label, resolved, path)
		return fmt.Errorf("%s target href does not match", label)
	}
	supported := strictXMLProperty(responses[0], davNamespace, "supportedlock", 200)
	if supported == nil {
		t.Errorf("%s omitted successful DAV:supportedlock", label)
		return fmt.Errorf("%s omitted DAV:supportedlock", label)
	}
	if strictClass2SupportedScopes(supported)["shared"] {
		return nil
	}
	t.Notef("%s: shared write lock capability is not advertised; shared LOCK profiles skipped", label)
	return fmt.Errorf("shared write lock capability is not advertised: %w", fixtures.ErrUnsupported)
}

func lockFixture(ctx context.Context, t *harness.T, name string, shared bool) (obj, token string, err error) {
	col := davCol(t, "col-"+name)
	if err := t.Fixtures.MKCOL(ctx, col); err != nil {
		return "", "", err
	}
	obj = col + "/f.txt"
	if err := putText(ctx, t, obj, "locked"); err != nil {
		return "", "", err
	}
	if shared {
		if err := strictSharedLockCapability(ctx, t, obj, "shared LOCK fixture capability"); err != nil {
			return "", "", err
		}
	}
	body := dav.LockBody("caldavtest", 300)
	if shared {
		body = dav.LockBodyShared("caldavtest", 300)
	}
	resp, err := t.Fixtures.Request(ctx, "LOCK", obj, body, nil)
	if err != nil {
		return "", "", err
	}
	scope := "exclusive"
	if shared {
		scope = "shared"
	}
	token, ok := strictCheckLock(t, "LOCK fixture", resp, scope, "caldavtest", "", "infinity", true)
	if !ok {
		return "", "", errLockFailed(resp.Status)
	}
	return obj, token, nil
}

type lockErr string

func (e lockErr) Error() string { return string(e) }

func errLockFailed(status int) error { return lockErr("LOCK status " + itoa(status)) }

var errNoToken = lockErr("no lock token in LOCK response")

func itoa(n int) string {
	return strconv.Itoa(n)
}

// registerLocking wires roadmap section 2 (locking, RFC 4918 §6.3-6.6).
// Cases are added one roadmap test at a time.
func registerLocking(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "locking",
		Cases: []harness.Case{
			{
				ID: "2.1-lock-exclusive", Group: "locking", Kind: harness.Positive,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-2-1")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "lock me"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("caldavtest", 120), nil)
					if err != nil {
						return err
					}
					strictCheckLock(t, "exclusive LOCK creation", resp, "exclusive", "caldavtest", "", "infinity", true)
					return nil
				},
			},
			{
				ID: "2.2-unlock-correct-token", Group: "locking", Kind: harness.Positive,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, token, err := lockFixture(ctx, t, "2-2", false)
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "UNLOCK", obj, nil, map[string]string{
						"Lock-Token": "<" + token + ">",
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "UNLOCK correct token", resp, 204)
					put, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("after unlock"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "write after UNLOCK", put, 200, 204)
					strictExpectGETBody(ctx, t, obj, "after unlock", "UNLOCK removed the identified lock")
					return nil
				},
			},
			{
				ID: "2.3-unlock-wrong-token", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, _, err := lockFixture(ctx, t, "2-3", false)
					if err != nil {
						return err
					}
					for _, probe := range []struct {
						name         string
						header       map[string]string
						status       int
						precondition bool
					}{
						{name: "wrong token", header: map[string]string{"Lock-Token": "<opaquelocktoken:00000000-0000-0000-0000-000000000000>"}, status: 409, precondition: true},
						{name: "missing token", status: 400},
						{name: "malformed token", header: map[string]string{"Lock-Token": "garbage-not-a-token"}, status: 400},
					} {
						resp, err := t.Fixtures.Request(ctx, "UNLOCK", obj, nil, probe.header)
						if err != nil {
							return err
						}
						strictExpectStatus(t, "UNLOCK "+probe.name, resp, probe.status)
						if probe.precondition {
							strictNotePrecondition(t, "UNLOCK "+probe.name, resp.Body, davNamespace, "lock-token-matches-request-uri")
						}
					}
					put, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("must stay locked"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "original lock survives failed UNLOCK requests", put, 423)
					strictExpectGETBody(ctx, t, obj, "locked", "failed UNLOCK content preservation")
					return nil
				},
			},
			{
				ID: "2.4-second-exclusive-lock-423", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, _, err := lockFixture(ctx, t, "2-4", false)
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("other-owner", 60), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 423)
					return nil
				},
			},
			{
				ID: "2.5-shared-with-shared", Group: "locking", Kind: harness.Positive,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, _, err := lockFixture(ctx, t, "2-5", true)
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBodyShared("other-owner", 60), nil)
					if err != nil {
						return err
					}
					strictCheckLock(t, "second shared LOCK", resp, "shared", "other-owner", "", "infinity", true)
					return nil
				},
			},
			{
				ID: "2.6-exclusive-over-shared-423", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, _, err := lockFixture(ctx, t, "2-6", true)
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("other-owner", 60), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 423)
					return nil
				},
			},
			{
				ID: "2.7-put-with-lock-token", Group: "locking", Kind: harness.Positive,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, token, err := lockFixture(ctx, t, "2-7", false)
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("via lock"), map[string]string{
						"Content-Type": "text/plain",
						"If":           "(<" + token + ">)",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					return nil
				},
			},
			{
				ID: "2.8-put-without-token-locked-423", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, _, err := lockFixture(ctx, t, "2-8", false)
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("no token"), map[string]string{
						"Content-Type": "text/plain",
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 423)
					return nil
				},
			},
			{
				ID: "2.9-lock-malformed-body-400", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-2-9")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					for i, body := range [][]byte{
						[]byte("not xml"),
						[]byte(`<?xml version="1.0"?><lockinfo xmlns="DAV:"><locktype><write/></locktype></lockinfo>`),
						[]byte(`<?xml version="1.0"?><lockinfo xmlns="DAV:"><lockscope><exclusive/></lockscope></lockinfo>`),
					} {
						resp, err := t.Fixtures.Request(ctx, "LOCK", obj, body, nil)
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
				ID: "2.10-lock-timeout-reflected", Group: "locking", Kind: harness.Positive,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-2-10")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("caldavtest", 60), map[string]string{
						"Timeout": "Second-60",
					})
					if err != nil {
						return err
					}
					token, _ := strictCheckLock(t, "LOCK timeout creation", resp, "exclusive", "caldavtest", "", "infinity", true)
					strictLockTimeout(t, "LOCK timeout creation", resp, token)
					return nil
				},
			},
			{
				ID: "2.11-lock-refresh-invalid-token-412", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, _, err := lockFixture(ctx, t, "2-11", false)
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", obj, nil, map[string]string{
						"If":           "(<opaquelocktoken:00000000-0000-0000-0000-000000000000>)",
						"Timeout":      "Second-120",
						"Content-Type": "application/xml",
					})
					if err != nil {
						return err
					}
					strictExpectError(t, "LOCK refresh with invalid token", resp, 412, davNamespace, "lock-token-matches-request-uri")
					return nil
				},
			},
			{
				ID: "2.12-lock-refresh-extends", Group: "locking", Kind: harness.Positive,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, token, err := lockFixture(ctx, t, "2-12", false)
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", obj, nil, map[string]string{
						"If":           "(<" + token + ">)",
						"Timeout":      "Second-600",
						"Content-Type": "application/xml",
					})
					if err != nil {
						return err
					}
					strictCheckLock(t, "LOCK refresh", resp, "exclusive", "caldavtest", token, "infinity", false)
					body := normalizeWS(string(resp.Body))
					if !strings.Contains(body, "Second-") && !strings.Contains(body, "Infinite") {
						t.Errorf("refreshed lockdiscovery contains no timeout: %.120s", body)
					}
					return nil
				},
			},
			{
				ID: "2.13-lock-collection-infinity-locks-members", Group: "locking", Kind: harness.Positive,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-2-13")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					if err := putText(ctx, t, col+"/f.txt", "data"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", col, dav.LockBody("caldavtest", 300), nil)
					if err != nil {
						return err
					}
					token, ok := strictCheckLock(t, "collection default-depth LOCK", resp, "exclusive", "caldavtest", "", "infinity", true)
					if !ok {
						return nil
					}
					put, err := t.Fixtures.Request(ctx, "PUT", col+"/f.txt", []byte("x"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "existing member of default-infinity lock", put, 423)
					newMember := col + "/new.txt"
					put, err = t.Fixtures.Request(ctx, "PUT", newMember, []byte("new"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "new member of default-infinity lock", put, 423)
					put, err = t.Fixtures.Request(ctx, "PUT", newMember, []byte("new"), map[string]string{"Content-Type": "text/plain", "If": "(<" + token + ">)"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "token-submitted new member of infinity lock", put, 200, 201, 204)
					t.Fixtures.Track(newMember)
					return nil
				},
			},
			{
				ID: "2.14-lock-depth0-children-unlocked", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-2-14")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					if err := putText(ctx, t, col+"/f.txt", "data"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", col, dav.LockBody("caldavtest", 300), map[string]string{
						"Depth": "0",
					})
					if err != nil {
						return err
					}
					token, ok := strictCheckLock(t, "collection depth-0 LOCK", resp, "exclusive", "caldavtest", "", "0", true)
					if !ok {
						return nil
					}
					put, err := t.Fixtures.Request(ctx, "PUT", col+"/f.txt", []byte("x"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "depth-0 lock leaves member content writable", put, 200, 204)
					newMember := col + "/new.txt"
					put, err = t.Fixtures.Request(ctx, "PUT", newMember, []byte("new"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "depth-0 lock protects collection membership", put, 423)
					put, err = t.Fixtures.Request(ctx, "PUT", newMember, []byte("new"), map[string]string{"Content-Type": "text/plain", "If": "(<" + token + ">)"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "depth-0 token-submitted membership change", put, 200, 201, 204)
					t.Fixtures.Track(newMember)
					return nil
				},
			},
			{
				ID: "2.15-lock-depth1-400", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-2-15")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", col, dav.LockBody("caldavtest", 60), map[string]string{
						"Depth": "1",
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 400)
					return nil
				},
			},
			{
				ID: "2.16-unlock-never-locked", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-2-16")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "UNLOCK", obj, nil, map[string]string{
						"Lock-Token": "<opaquelocktoken:11111111-2222-3333-4444-555555555555>",
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "UNLOCK resource that was never locked", resp, 409)
					strictNotePrecondition(t, "UNLOCK resource that was never locked", resp.Body, davNamespace, "lock-token-matches-request-uri")
					return nil
				},
			},
			{
				ID: "2.17-lock-refresh-infinite", Group: "locking", Kind: harness.Positive,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					obj, token, err := lockFixture(ctx, t, "2-17", false)
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", obj, nil, map[string]string{
						"If":           "(<" + token + ">)",
						"Timeout":      "Infinite",
						"Content-Type": "application/xml",
					})
					if err != nil {
						return err
					}
					strictCheckLock(t, "LOCK refresh with Timeout: Infinite", resp, "exclusive", "caldavtest", token, "infinity", false)
					strictLockTimeout(t, "LOCK refresh with Timeout: Infinite", resp, token)
					return nil
				},
			},
			{
				ID: "2.18-lock-conflicting-descendant-423", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-2-18")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					childCol := col + "/child"
					if err := t.Fixtures.MKCOL(ctx, childCol); err != nil {
						return err
					}
					locked := childCol + "/locked.txt"
					if err := putText(ctx, t, locked, "locked-original"); err != nil {
						return err
					}
					sibling := col + "/sibling.txt"
					if err := putText(ctx, t, sibling, "sibling-original"); err != nil {
						return err
					}
					childResp, err := t.Fixtures.Request(ctx, "LOCK", locked, dav.LockBody("child-owner", 300), map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					childToken, ok := strictCheckLock(t, "descendant LOCK fixture", childResp, "exclusive", "child-owner", "", "0", true)
					if !ok {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "LOCK", col, dav.LockBody("parent-owner", 300), map[string]string{"Depth": "infinity"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "depth-infinity LOCK with conflicting descendant", resp, 423)
					strictNotePrecondition(t, "depth-infinity LOCK with conflicting descendant", resp.Body, davNamespace, "no-conflicting-lock")
					strictExpectGETBody(ctx, t, locked, "locked-original", "failed parent LOCK preserved descendant content")
					strictExpectGETBody(ctx, t, sibling, "sibling-original", "failed parent LOCK preserved sibling content")
					put, err := t.Fixtures.Request(ctx, "PUT", locked, []byte("must-not-change"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "original descendant lock survives failed parent LOCK", put, 423)
					strictExpectGETBody(ctx, t, locked, "locked-original", "descendant lock rejection preserved content")
					for _, path := range []string{col, childCol, locked, sibling} {
						propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, propfindProps("<D:lockdiscovery/>"), map[string]string{"Depth": "0"})
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, "lockdiscovery after failed parent LOCK on "+path, propfind, 207) {
							continue
						}
						label := "lockdiscovery after failed parent LOCK on " + path
						if path == locked {
							strictExpectActivelock(t, label, path, propfind.Body, childToken, "exclusive", "child-owner", "0", locked)
							continue
						}
						tokens, ok := strictLockTokens(t, label, path, propfind.Body)
						if ok && len(tokens) != 0 {
							t.Errorf("%s has partial lock tokens %q after failed parent LOCK", path, tokens)
						}
					}
					newMember := col + "/after-failed-lock.txt"
					put, err = t.Fixtures.Request(ctx, "PUT", newMember, []byte("unlocked"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					if strictExpectStatus(t, "new member after failed parent LOCK", put, 200, 201, 204) {
						t.Fixtures.Track(newMember)
					}
					return nil
				},
			},
		},
	})
}

// mkcolRefused turns a policy refusal of a plain MKCOL (403/501) into an
// ErrUnsupported so the case is skipped rather than reported as a failure.
func mkcolRefused(status int) error {
	if status == 403 || status == 501 {
		return fmt.Errorf("server refuses plain MKCOL (status %d): %w", status, fixtures.ErrUnsupported)
	}
	return nil
}
