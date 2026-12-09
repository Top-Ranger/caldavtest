package groups

import (
	"context"
	"strings"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func aclRequired(f *discovery.Features) bool { return f.HasACL }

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
					ms, resp, err := t.Fixtures.Propfind(ctx, p, "0", false,
						"<D:supported-privilege-set/>", "<D:current-user-privilege-set/>", "<D:acl/>",
						"<D:acl-restrictions/>", "<D:owner/>", "<D:principal-collection-set/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix(p)
					if r == nil {
						r = ms.FindHrefSuffix("/" + p)
					}
					if r == nil || r.Prop() == nil {
						t.Errorf("principal %s not in PROPFIND response", p)
						return nil
					}
					inner := r.Prop().InnerXML
					for _, want := range []string{"supported-privilege-set", "current-user-privilege-set", "principal-collection-set"} {
						if !strings.Contains(inner, want) {
							t.Errorf("ACL PROPFIND missing %s: %.160s", want, inner)
						}
					}
					return nil
				},
			},
		},
	})
}
