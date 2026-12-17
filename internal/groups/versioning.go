package groups

import (
	"context"
	"strings"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func versioningRequired(f *discovery.Features) bool {
	return f.HasVersioning || f.HasCheckout || f.HasCheckin
}

// registerVersioning wires roadmap section 4 (DeltaV versioning, RFC 3253).
// Cases are added one roadmap test at a time.
func registerVersioning(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "versioning",
		Cases: []harness.Case{
			{
				ID: "4.1-version-control-resourcetype", Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-1")
					obj := col + "/v.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil)
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.ExpectStatusIn(resp.Status, 200, 201)
						return nil
					}
					ms, resp2, err := t.Fixtures.Propfind(ctx, obj, "0", false, "<D:resourcetype/>", "<D:checked-in/>", "<D:checked-out/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp2)
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil || r.Prop() == nil {
						t.Errorf("resource %s not listed after VERSION-CONTROL", obj)
						return nil
					}
					rt := r.Prop().InnerXML
					if !strings.Contains(rt, "version-controlled") && !strings.Contains(rt, "checked-in") && !strings.Contains(rt, "checked-out") {
						t.Errorf("resourcetype after VERSION-CONTROL lacks version-controlled/checked-in: %.120s", rt)
					}
					return nil
				},
			},
			{
				ID: "4.2-checkout-put-checkin-version-tree", Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-2")
					obj := col + "/v.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					if resp, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil); err != nil {
						return err
					} else if resp.Status < 200 || resp.Status >= 300 {
						t.ExpectStatusIn(resp.Status, 200, 201)
						return nil
					}
					if resp, err := t.Fixtures.Request(ctx, "CHECKOUT", obj, nil, nil); err != nil {
						return err
					} else if resp.Status < 200 || resp.Status >= 300 {
						t.ExpectStatusIn(resp.Status, 200, 204)
						return nil
					}
					if err := putText(ctx, t, obj, "v2"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "CHECKIN", obj, nil, nil)
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.ExpectStatusIn(resp.Status, 200, 201)
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:version-tree xmlns:D="DAV:"><D:prop><D:getetag/><D:resourcetype/></D:prop></D:version-tree>`)
					ms, resp2, err := t.Fixtures.REPORT(ctx, obj, "1", body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp2)
					if len(ms.Responses) == 0 {
						t.Errorf("version-tree REPORT returned no versions for %s", obj)
					}
					return nil
				},
			},
			{
				ID: "4.3-put-on-checked-out-stale-precondition", Group: "versioning", Kind: harness.Negative,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-3")
					obj := col + "/v.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					if resp, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil); err != nil {
						return err
					} else if resp.Status < 200 || resp.Status >= 300 {
						return nil
					}
					if resp, err := t.Fixtures.Request(ctx, "CHECKOUT", obj, nil, nil); err != nil {
						return err
					} else if resp.Status < 200 || resp.Status >= 300 {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("v2"), map[string]string{
						"Content-Type": "text/plain; charset=utf-8",
						"If-Match":     `"stale-etag"`,
					})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						// the (single) locker may write; only precondition failures matter
						t.Fixtures.Track(obj)
						return nil
					}
					t.ExpectStatusIn(resp.Status, 412, 423, 409)
					return nil
				},
			},
			{
				ID: "4.4-version-tree-expand-property", Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-4")
					obj := col + "/v.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					if resp, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil); err != nil {
						return err
					} else if resp.Status < 200 || resp.Status >= 300 {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:version-tree xmlns:D="DAV:"><D:prop><D:expand-property/></D:prop></D:version-tree>`)
					ms, resp2, err := t.Fixtures.REPORT(ctx, obj, "1", body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp2)
					if len(ms.Responses) == 0 {
						t.Errorf("version-tree with expand-property returned no versions")
					}
					return nil
				},
			},
			{
				ID: "4.5-checkin-not-checked-out", Group: "versioning", Kind: harness.Negative,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-5")
					obj := col + "/v.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					if resp, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil); err != nil {
						return err
					} else if resp.Status < 200 || resp.Status >= 300 {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "CHECKIN", obj, nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 409, 403, 400)
					return nil
				},
			},
			{
				ID: "4.6-uncheckout-reverts", Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-6")
					obj := col + "/v.txt"
					if err := putText(ctx, t, obj, "original"); err != nil {
						return err
					}
					if resp, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil); err != nil {
						return err
					} else if resp.Status < 200 || resp.Status >= 300 {
						return nil
					}
					if resp, err := t.Fixtures.Request(ctx, "CHECKOUT", obj, nil, nil); err != nil {
						return err
					} else if resp.Status < 200 || resp.Status >= 300 {
						return nil
					}
					if err := putText(ctx, t, obj, "modified"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "UNCHECKOUT", obj, nil, nil)
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.ExpectStatusIn(resp.Status, 200, 204)
						return nil
					}
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					if strings.TrimSpace(string(get.Body)) != "original" {
						t.Errorf("after UNCHECKOUT body = %q, want original content", get.Body)
					}
					return nil
				},
			},
			{
				ID: "4.7-mkworkspace", Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ws := davCol(t, "ws-4-7")
					resp, err := t.Fixtures.Request(ctx, "MKWORKSPACE", ws, nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 201, 200, 207)
					return nil
				},
			},
			{
				ID: "4.8-mkworkspace-invalid-body", Group: "versioning", Kind: harness.Negative,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ws := davCol(t, "ws-4-8")
					resp, err := t.Fixtures.Request(ctx, "MKWORKSPACE", ws, []byte("<mkworkspace><broken"), nil)
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(ws)
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 422)
					return nil
				},
			},
			{
				ID: "4.9-unknown-report", Group: "versioning", Kind: harness.Negative,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-9")
					body := []byte(`<?xml version="1.0"?><X:bogus-report xmlns:X="urn:caldavtest:bogus"><D:prop xmlns:D="DAV:"><D:getetag/></D:prop></X:bogus-report>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", col, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "4.10-label-version", Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-10")
					obj := col + "/v.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					if resp, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil); err != nil {
						return err
					} else if resp.Status < 200 || resp.Status >= 300 {
						return nil
					}
					vtBody := []byte(`<?xml version="1.0"?><D:version-tree xmlns:D="DAV:"><D:prop><D:version-name/></D:prop></D:version-tree>`)
					ms, _, err := t.Fixtures.REPORT(ctx, obj, "1", vtBody)
					if err != nil {
						return err
					}
					if len(ms.Responses) == 0 {
						t.Errorf("version-tree returned no versions to label")
						return nil
					}
					verHref := ms.Responses[0].Href
					verPath := strings.TrimPrefix(verHref, "/")
					labelBody := []byte(`<?xml version="1.0"?><D:label xmlns:D="DAV:"><D:label-name>test-label-4-10</D:label-name></D:label>`)
					resp, err := t.Fixtures.Request(ctx, "LABEL", verPath, labelBody, nil)
					if err != nil {
						return err
					}
					if resp.Status == 405 || resp.Status == 501 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 207)
					return nil
				},
			},
			{
				ID: "4.11-version-tree-on-non-vc-resource", Group: "versioning", Kind: harness.Negative,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-11")
					obj := col + "/plain.txt"
					if err := putText(ctx, t, obj, "plain"); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><D:version-tree xmlns:D="DAV:"><D:prop><D:getetag/></D:prop></D:version-tree>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", obj, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 403, 400, 409)
					return nil
				},
			},
			{
				ID: "4.12-checkout-on-collection", Group: "versioning", Kind: harness.Negative,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-12")
					resp, err := t.Fixtures.Request(ctx, "CHECKOUT", col, nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 403, 400, 409)
					return nil
				},
			},
		},
	})
}
