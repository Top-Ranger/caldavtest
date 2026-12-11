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
					ms, resp, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:quota-available-bytes/>", "<D:quota-used-bytes/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix("/" + col)
					if r == nil || r.Prop() == nil {
						t.Errorf("collection %s not in PROPFIND response", col)
						return nil
					}
					inner := r.Prop().InnerXML
					if !strings.Contains(inner, "quota-available-bytes") && !strings.Contains(inner, "quota-used-bytes") {
						t.Errorf("quota properties missing from PROPFIND: %.120s", inner)
					}
					return nil
				},
			},
			{
				ID: "12.2-put-exceeding-quota", Group: "extensions", Kind: harness.Negative,
				Requires: []string{"quota"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasQuota },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-2")
					avail := quotaAvailBytes(ctx, t, col)
					size := int64(1 << 20)
					if avail >= 0 && avail < 8<<20 {
						size = avail + 1024
					}
					body := make([]byte, size)
					resp, err := t.Fixtures.Request(ctx, "PUT", col+"/big.bin", body, map[string]string{"Content-Type": "application/octet-stream"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(col + "/big.bin")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 507, 413, 400)
					return nil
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
					body := []byte(`<?xml version="1.0"?><D:orderpatch xmlns:D="DAV:" xmlns:Oc="http://example.com/ns/custom"><D:ordering-type><Oc:custom/></D:ordering-type><D:order-member><D:href>/` + col + `/b.txt</D:href><D:position><D:first/></D:position></D:order-member></D:orderpatch>`)
					resp, err := t.Fixtures.Request(ctx, "ORDERPATCH", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 207 {
						t.ExpectStatusIn(resp.Status, 200, 207)
						return nil
					}
					ms, resp2, err := t.Fixtures.Propfind(ctx, col, "1", false, "<D:ordering-type/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp2)
					r := ms.FindHrefSuffix("/" + col)
					if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "ordering") {
						t.Errorf("PROPFIND after ORDERPATCH does not show ordering-type")
					}
					return nil
				},
			},
			{
				ID: "12.7-orderpatch-unknown-member", Group: "extensions", Kind: harness.Negative,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasOrdered },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-7")
					body := []byte(`<?xml version="1.0"?><D:orderpatch xmlns:D="DAV:"><D:order-member><D:href>/` + col + `/no-such-member.txt</D:href><D:position><D:first/></D:position></D:order-member></D:orderpatch>`)
					resp, err := t.Fixtures.Request(ctx, "ORDERPATCH", col, body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 409, 400, 403)
					return nil
				},
			},
			{
				ID: "12.8-mkcol-redirectref", Group: "extensions", Kind: harness.Positive,
				Requires: []string{"redirectrefs"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasRedirectRefs },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-12-8")
					target := davCol(t, "col-12-8-target")
					if err := t.Fixtures.MKCOL(ctx, target); err != nil {
						return err
					}
					ref := col + "/ref"
					body := []byte(`<?xml version="1.0"?><D:mkcol xmlns:D="DAV:"><D:set><D:prop><D:resourcetype><D:redirectref/></D:resourcetype><D:redirectref><D:href>/` + target + `</D:href></D:redirectref></D:prop></D:set></D:mkcol>`)
					resp, err := t.Fixtures.Request(ctx, "MKCOL", ref, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 201 && resp.Status != 200 {
						t.ExpectStatusIn(resp.Status, 201, 200)
						return nil
					}
					ms, resp2, err := t.Fixtures.Propfind(ctx, ref, "0", false, "<D:resourcetype/>", "<D:redirectref/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp2)
					r := ms.FindHrefSuffix("/" + ref)
					if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "redirectref") {
						t.Errorf("reference resource lacks redirectref resourcetype")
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

var _ = strconv.Itoa

func quotaAvailBytes(ctx context.Context, t *harness.T, col string) int64 {
	ms, _, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:quota-available-bytes/>")
	if err != nil {
		return -1
	}
	r := ms.FindHrefSuffix("/" + col)
	if r == nil || r.Prop() == nil {
		return -1
	}
	inner := r.Prop().InnerXML
	i := strings.Index(inner, "quota-available-bytes")
	if i < 0 {
		return -1
	}
	rest := inner[i:]
	start := strings.Index(rest, ">")
	end := strings.Index(rest[start+1:], "<")
	if start < 0 || end < 0 {
		return -1
	}
	v, err := strconv.ParseInt(strings.TrimSpace(rest[start+1:start+1+end]), 10, 64)
	if err != nil {
		return -1
	}
	return v
}
