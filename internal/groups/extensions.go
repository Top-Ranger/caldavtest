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
		},
	})
}

var _ = strconv.Itoa
