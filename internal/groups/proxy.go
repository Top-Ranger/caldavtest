package groups

import (
	"context"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func proxyRequired(f *discovery.Features) bool { return f.HasCalendarProxy && f.HasSecondUser }

// registerProxy wires roadmap section 7 (calendar proxy, RFC 6638 §3-4).
// Cases are added one roadmap test at a time.
func registerProxy(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "proxy",
		Cases: []harness.Case{
			{
				ID: "7.1-proxy-properties-on-principal", Group: "proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, p, "0", false,
						`<C:calendar-proxy-read xmlns:C="urn:ietf:params:xml:ns:caldav"/>`,
						`<C:calendar-proxy-write xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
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
					}
					return nil
				},
			},
		},
	})
}
