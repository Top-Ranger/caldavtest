package groups

import (
	"context"
	"fmt"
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

func lockFixture(ctx context.Context, t *harness.T, name string, shared bool) (obj, token string, err error) {
	col := davCol(t, "col-"+name)
	if err := t.Fixtures.MKCOL(ctx, col); err != nil {
		return "", "", err
	}
	obj = col + "/f.txt"
	if err := putText(ctx, t, obj, "locked"); err != nil {
		return "", "", err
	}
	body := dav.LockBody("caldavtest", 300)
	if shared {
		body = dav.LockBodyShared("caldavtest", 300)
	}
	resp, err := t.Fixtures.Request(ctx, "LOCK", obj, body, nil)
	if err != nil {
		return "", "", err
	}
	if resp.Status != 200 && resp.Status != 201 {
		return "", "", errLockFailed(resp.Status)
	}
	token = lockToken(resp.Body)
	if token == "" {
		return "", "", errNoToken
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
					t.ExpectStatusIn(resp.Status, 200, 201)
					t.ExpectBodyContains(resp.Body, "locktoken")
					t.ExpectBodyContains(resp.Body, "lockdiscovery")
					if lockToken(resp.Body) == "" {
						t.Errorf("no opaquelocktoken in LOCK response")
					}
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
					t.ExpectStatus(resp.Status, 204)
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
					for i, hdr := range []map[string]string{
						{"Lock-Token": "<opaquelocktoken:00000000-0000-0000-0000-000000000000>"},
						nil,
						{"Lock-Token": "garbage-not-a-token"},
					} {
						resp, err := t.Fixtures.Request(ctx, "UNLOCK", obj, nil, hdr)
						if err != nil {
							return err
						}
						if resp.Status != 403 && resp.Status != 409 && resp.Status != 423 && resp.Status != 400 {
							t.Errorf("UNLOCK variant %d: status: got %d, want 403/409/423/400", i, resp.Status)
						}
					}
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
					t.ExpectStatusIn(resp.Status, 200, 201)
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
					t.ExpectStatusIn(resp.Status, 200, 201)
					// RFC 4918: the server may grant a different (e.g. capped)
					// timeout than requested; only require a timeout to be present.
					body := normalizeWS(string(resp.Body))
					if !strings.Contains(body, "Second-") && !strings.Contains(body, "Infinite") {
						t.Errorf("lockdiscovery contains no timeout: %.120s", body)
					}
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
					t.ExpectStatusIn(resp.Status, 412, 403)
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
					t.ExpectStatus(resp.Status, 200)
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
					resp, err := t.Fixtures.Request(ctx, "LOCK", col, dav.LockBody("caldavtest", 300), map[string]string{
						"Depth": "infinity",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201)
					put, err := t.Fixtures.Request(ctx, "PUT", col+"/f.txt", []byte("x"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					t.ExpectStatus(put.Status, 423)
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
					t.ExpectStatusIn(resp.Status, 200, 201)
					put, err := t.Fixtures.Request(ctx, "PUT", col+"/f.txt", []byte("x"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(put.Status, 200, 201, 204)
					return nil
				},
			},
			{
				ID: "2.15-lock-depth1-400", Group: "locking", Kind: harness.Negative,
				RequiresFunc: lockRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-2-15")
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
					t.ExpectStatusIn(resp.Status, 400, 409, 403)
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
					if resp.Status != 200 && resp.Status != 400 {
						t.Errorf("refresh with Timeout: Infinite: status %d, want 200 or 400 (recorded)", resp.Status)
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
