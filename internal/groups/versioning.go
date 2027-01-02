package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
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
					checkoutResp, err := t.Fixtures.Request(ctx, "CHECKOUT", obj, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "CHECKOUT before CHECKIN", checkoutResp, 200, 204)
					strictExpectNoCache(t, "CHECKOUT before CHECKIN", checkoutResp)
					if err := putText(ctx, t, obj, "v2"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "CHECKIN", obj, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "CHECKIN checked-out resource", resp, 200, 201)
					strictExpectNoCache(t, "CHECKIN checked-out resource", resp)
					if strings.TrimSpace(resp.Headers.Get("Location")) == "" {
						t.Errorf("CHECKIN omitted the new version URL in Location")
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
				ID: "4.3-put-on-checked-in-precondition", Group: "versioning", Kind: harness.Negative,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-4-3")
					obj := col + "/v.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					vc, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "VERSION-CONTROL before checked-in PUT", vc, 200, 201)
					ms, _, err := t.Fixtures.Propfind(ctx, obj, "0", false, "<D:checked-in/>", "<D:checked-out/>", "<D:auto-version/>")
					if err != nil {
						return err
					}
					r := strictResponse(t, ms, obj, "checked-in PUT preconditions")
					strictExpectPropstat(t, "checked-in state", r, davNamespace, "checked-in", 200)
					strictExpectPropstat(t, "auto-version property", r, davNamespace, "auto-version", 200)
					auto := strictPropstat(r, davNamespace, "auto-version", 200)
					if auto != nil && (strings.Contains(auto.Prop.InnerXML, "checkout-checkin") || strings.Contains(auto.Prop.InnerXML, "checkout-unlocked-checkin") || strings.Contains(auto.Prop.InnerXML, "checkout")) && !strings.Contains(auto.Prop.InnerXML, "locked-checkout") {
						t.Notef("advertised DAV:auto-version permits this unlocked PUT; wrong-state rejection is not applicable")
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("must-not-write"), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
					if err != nil {
						return err
					}
					strictExpectErrorIn(t, "PUT on checked-in resource without auto-version", resp, davNamespace, "cannot-modify-version-controlled-content", 403, 409)
					strictExpectGETBody(ctx, t, obj, "v1", "checked-in PUT rollback")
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
					vc, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "VERSION-CONTROL before expand-property", vc, 200, 201)
					body := []byte(`<?xml version="1.0"?><D:expand-property xmlns:D="DAV:"><D:property name="checked-in"><D:property name="version-name"/></D:property></D:expand-property>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", obj, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					strictExpectExpandedProperty(t, "expand-property REPORT", resp.Body, "checked-in", "version-name")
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
					vc, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "VERSION-CONTROL before premature CHECKIN", vc, 200, 201)
					resp, err := t.Fixtures.Request(ctx, "CHECKIN", obj, nil, nil)
					if err != nil {
						return err
					}
					strictExpectErrorIn(t, "CHECKIN on checked-in resource", resp, davNamespace, "must-be-checked-out", 403, 409)
					strictExpectGETBody(ctx, t, obj, "v1", "premature CHECKIN rollback")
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
					if !strictSetDeadProperty(ctx, t, obj, "color", "blue") {
						return nil
					}
					vc, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", obj, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "VERSION-CONTROL before UNCHECKOUT", vc, 200, 201)
					initialCheckedIn, _, _, err := versionResourceState(ctx, t, obj)
					if err != nil {
						return err
					}
					initialVersions, err := versionTreeHrefs(ctx, t, obj)
					if err != nil {
						return err
					}
					checkoutResp, err := t.Fixtures.Request(ctx, "CHECKOUT", obj, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "CHECKOUT before UNCHECKOUT", checkoutResp, 200, 204)
					strictExpectNoCache(t, "CHECKOUT before UNCHECKOUT", checkoutResp)
					if err := putText(ctx, t, obj, "modified"); err != nil {
						return err
					}
					if !strictSetDeadProperty(ctx, t, obj, "color", "red") {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "UNCHECKOUT", obj, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "UNCHECKOUT checked-out resource", resp, 200, 204)
					strictExpectNoCache(t, "UNCHECKOUT checked-out resource", resp)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					if strings.TrimSpace(string(get.Body)) != "original" {
						t.Errorf("after UNCHECKOUT body = %q, want original content", get.Body)
					}
					checkedIn, checkedOut, color, err := versionResourceState(ctx, t, obj)
					if err != nil {
						return err
					}
					if !strictSameHref(checkedIn, initialCheckedIn) {
						t.Errorf("UNCHECKOUT changed checked-in from %q to %q", initialCheckedIn, checkedIn)
					}
					if checkedOut {
						t.Errorf("UNCHECKOUT left DAV:checked-out present")
					}
					if color != "blue" {
						t.Errorf("UNCHECKOUT dead property = %q, want original blue", color)
					}
					finalVersions, err := versionTreeHrefs(ctx, t, obj)
					if err != nil {
						return err
					}
					if !strictHrefSetEqual(initialVersions, finalVersions) {
						t.Errorf("UNCHECKOUT changed the version tree: before %v, after %v", initialVersions, finalVersions)
					}
					return nil
				},
			},
			{
				ID: "4.7-mkworkspace", Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control"}, RequiresFunc: versioningRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ws := davGenericCol(t, "ws-4-7")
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
					ws := davGenericCol(t, "ws-4-8")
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
					col := mkGenericDavCol(ctx, t, "col-4-9")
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
					opt, err := t.Fixtures.Options(ctx, col)
					if err != nil {
						return err
					}
					if !hasToken(davTokens(opt.Headers), "version-control") {
						return fmt.Errorf("collection does not advertise version-control: %w", fixtures.ErrUnsupported)
					}
					vc, err := t.Fixtures.Request(ctx, "VERSION-CONTROL", col, nil, nil)
					if err != nil {
						return err
					}
					if vc.Status < 200 || vc.Status >= 300 {
						t.Notef("version-controlled collections are not supported; VERSION-CONTROL returned HTTP %d", vc.Status)
						return nil
					}
					strictExpectStatus(t, "VERSION-CONTROL collection", vc, 200, 201)
					first, err := t.Fixtures.Request(ctx, "CHECKOUT", col, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "CHECKOUT version-controlled collection", first, 200, 204)
					strictExpectNoCache(t, "CHECKOUT collection", first)
					second, err := t.Fixtures.Request(ctx, "CHECKOUT", col, nil, nil)
					if err != nil {
						return err
					}
					strictExpectErrorIn(t, "repeated CHECKOUT collection", second, davNamespace, "must-be-checked-in", 403, 409)
					return nil
				},
			},
			{
				ID: strictVersionLifecycleCaseID, Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control", "checkout-in-place", "version-history"}, RequiresFunc: versioningRequired,
				Run: strictVersionLifecycleRunCase,
			},
			{
				ID: strictVersionWrongStateCaseID, Group: "versioning", Kind: harness.Negative,
				Requires: []string{"version-control", "checkout-in-place", "version-history"}, RequiresFunc: versioningRequired,
				Run: strictWrongStateRunCase,
			},
			{
				ID: strictVersionGraphCaseID, Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control", "checkout-in-place", "version-history"}, RequiresFunc: versioningRequired,
				Run: strictVersionGraphRunCase,
			},
			{
				ID: strictWorkingCaseID, Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control", "working-resource", "version-history"}, RequiresFunc: versioningRequired,
				Run: strictWorkingRunCase,
			},
			{
				ID: strictAutoVersionCaseID, Group: "versioning", Kind: harness.Positive,
				Requires: []string{"version-control", "version-history"}, RequiresFunc: versioningRequired,
				Run: strictAutoVersionRunCase,
			},
			{
				ID: strictForkRollbackCaseID, Group: "versioning", Kind: harness.Negative,
				Requires: []string{"version-control", "checkout-in-place", "version-history"}, RequiresFunc: versioningRequired,
				Run: strictForkRollbackRunCase,
			},
		},
	})
}

func versionResourceState(ctx context.Context, t *harness.T, obj string) (string, bool, string, error) {
	_, resp, err := t.Fixtures.Propfind(ctx, obj, "0", false, "<D:checked-in/>", "<D:checked-out/>", `<X:color xmlns:X="urn:caldavtest:test"/>`)
	if err != nil {
		return "", false, "", err
	}
	if resp.Status != 207 {
		return "", false, "", fmt.Errorf("version state PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", false, "", err
	}
	response := strictXMLResponse(root, obj)
	checkedInNode := strictXMLProperty(response, davNamespace, "checked-in", 200)
	checkedInHrefs := strictXMLHrefs(checkedInNode)
	if len(checkedInHrefs) != 1 || checkedInHrefs[0] == "" {
		return "", false, "", fmt.Errorf("checked-in does not contain exactly one nonempty href")
	}
	checkedOut := strictXMLProperty(response, davNamespace, "checked-out", 200)
	checkedOutMissing := strictXMLProperty(response, davNamespace, "checked-out", 404)
	if checkedOut != nil && checkedOutMissing != nil || checkedOut == nil && checkedOutMissing == nil {
		return "", false, "", fmt.Errorf("checked-out has an invalid propstat shape")
	}
	colorNode := strictXMLProperty(response, testNamespace, "color", 200)
	colorMissing := strictXMLProperty(response, testNamespace, "color", 404)
	if colorNode != nil && colorMissing != nil {
		return "", false, "", fmt.Errorf("dead color property has both 200 and 404 propstats")
	}
	color := ""
	if colorNode != nil {
		color = strictXMLText(colorNode)
	}
	return checkedInHrefs[0], checkedOut != nil, color, nil
}

func versionTreeHrefs(ctx context.Context, t *harness.T, obj string) ([]string, error) {
	body := []byte(`<?xml version="1.0"?><D:version-tree xmlns:D="DAV:"><D:prop><D:version-name/></D:prop></D:version-tree>`)
	resp, err := t.Fixtures.Request(ctx, "REPORT", obj, body, map[string]string{"Depth": "0"})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("version-tree REPORT returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var hrefs []string
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		canonical := strictHrefPath(href)
		if canonical == "" {
			return nil, fmt.Errorf("version-tree response contains an empty href")
		}
		if seen[canonical] {
			return nil, fmt.Errorf("version-tree response contains duplicate href %s", href)
		}
		seen[canonical] = true
		hrefs = append(hrefs, href)
	}
	if len(hrefs) == 0 {
		return nil, fmt.Errorf("version-tree REPORT returned no versions")
	}
	return hrefs, nil
}
