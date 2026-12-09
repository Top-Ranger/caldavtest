package groups

import (
	"context"
	"strings"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func schedulingRequired(f *discovery.Features) bool {
	return f.ScheduleInboxURL != "" || f.ScheduleOutboxURL != ""
}

// registerScheduling wires roadmap section 6 (CalDAV scheduling, RFC 6638).
// Cases are added one roadmap test at a time. Multi-user delivery tests are
// out of scope for a single-credential run.
func registerScheduling(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "scheduling",
		Cases: []harness.Case{
			{
				ID: "6.1-inbox-outbox-resourcetype", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					for _, p := range []string{t.Feats.ScheduleInboxURL, t.Feats.ScheduleOutboxURL} {
						if p == "" {
							continue
						}
						ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false, "<D:resourcetype/>")
						if err != nil {
							return err
						}
						t.ExpectMultistatus(resp)
						r := ms.FindHrefSuffix(p)
						if r == nil {
							r = ms.FindHrefSuffix("/" + strings.TrimPrefix(p, "/"))
						}
						if r == nil || r.Prop() == nil {
							t.Errorf("schedule box %s not in PROPFIND response", p)
							continue
						}
						rt := r.Prop().InnerXML
						if !strings.Contains(rt, "schedule-inbox") && !strings.Contains(rt, "schedule-outbox") {
							t.Errorf("schedule box %s resourcetype lacks schedule-inbox/outbox: %.120s", p, rt)
						}
					}
					return nil
				},
			},
			{
				ID: "6.2-schedule-agent-property", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.ScheduleInboxURL
					if p == "" {
						p = t.Feats.ScheduleOutboxURL
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false, `<C:schedule-agent xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix(p)
					if r == nil {
						r = ms.FindHrefSuffix("/" + strings.TrimPrefix(p, "/"))
					}
					if r == nil || r.Prop() == nil {
						return nil
					}
					v := strings.ToLower(r.Prop().InnerXML)
					if !strings.Contains(v, "server") && !strings.Contains(v, "client") && !strings.Contains(v, "none") {
						t.Errorf("schedule-agent value not server/client/none: %.120s", r.Prop().InnerXML)
					}
					return nil
				},
			},
		},
	})
}
