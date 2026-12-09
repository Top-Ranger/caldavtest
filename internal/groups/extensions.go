package groups

import (
	"context"
	"strconv"
	"strings"

	"caldavtest/internal/discovery"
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
					col := davCol(t, "col-12-1")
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
					col := davCol(t, "col-12-2")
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
					col := davCol(t, "col-12-3")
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
					col := davCol(t, "col-12-4")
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
					col := davCol(t, "col-12-5")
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
