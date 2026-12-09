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
					col := davCol(t, "col-4-1")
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
		},
	})
}
