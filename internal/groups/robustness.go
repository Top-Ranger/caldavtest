package groups

import (
	"context"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
	"caldavtest/internal/testdata"
)

// registerRobustness wires roadmap section 11 (cross-feature / robustness).
// Cases are added one roadmap test at a time.
func registerRobustness(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "robustness",
		Cases: []harness.Case{
			{
				ID: "11.1-xxe-external-entity", Group: "robustness", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-11-1")
					xxe := `<?xml version="1.0" encoding="UTF-8"?>` + "\r\n" +
						`<!DOCTYPE D:propfind [<!ENTITY xxe SYSTEM "file:///etc/passwd">]>` + "\r\n" +
						`<D:propfind xmlns:D="DAV:"><D:prop><D:displayname>&xxe;</D:displayname></D:prop></D:propfind>`
					resp, err := t.Fixtures.Request(ctx, "PROPFIND", col, []byte(xxe), map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					if resp.Status != 207 && resp.Status != 400 && resp.Status != 403 {
						t.ExpectStatusIn(resp.Status, 207, 400, 403)
					}
					if strings.Contains(string(resp.Body), "root:") || strings.Contains(string(resp.Body), "/bin/sh") {
						t.Errorf("XXE leaked file contents in response body")
					}
					return nil
				},
			},
			{
				ID: "11.2-billion-laughs-entity-expansion", Group: "robustness", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-11-2")
					var sb strings.Builder
					sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\r\n")
					sb.WriteString("<!DOCTYPE D:propfind [\r\n")
					sb.WriteString(`<!ENTITY lol "lol">` + "\r\n")
					for i := 2; i <= 9; i++ {
						prev := strings.Repeat("&lol"+string(rune('0'+i-1))+";", 10)
						sb.WriteString(`<!ENTITY lol` + string(rune('0'+i)) + ` "` + prev + `">` + "\r\n")
					}
					sb.WriteString("]>\r\n")
					sb.WriteString(`<D:propfind xmlns:D="DAV:"><D:prop><D:displayname>&lol9;</D:displayname></D:prop></D:propfind>`)
					resp, err := t.Fixtures.Request(ctx, "PROPFIND", col, []byte(sb.String()), map[string]string{"Depth": "0"})
					if err != nil {
						t.Errorf("billion-laughs request did not complete safely: %v", err)
						return nil
					}
					if resp.Status != 207 && resp.Status != 400 && resp.Status != 403 {
						t.ExpectStatusIn(resp.Status, 207, 400, 403)
					}
					if strings.Contains(string(resp.Body), strings.Repeat("lol", 1000)) {
						t.Errorf("billion-laughs entity expansion reflected in response body")
					}
					return nil
				},
			},
			{
				ID: "11.3-oversized-request-and-bogus-depth", Group: "robustness", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-11-3")
					hugeBody := []byte(`<?xml version="1.0"?><D:propfind xmlns:D="DAV:"><D:allprop/>` +
						strings.Repeat(`<D:prop><D:x/></D:prop>`, 300000) + `</D:propfind>`)
					resp, err := t.Fixtures.Request(ctx, "PROPFIND", col, hugeBody, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						// server accepted and processed the huge body
					} else {
						t.ExpectStatusIn(resp.Status, 400, 413, 414)
					}
					resp2, err := t.Fixtures.Request(ctx, "PROPFIND", col, propfindProps("<D:displayname/>"),
						map[string]string{"Depth": "9" + strings.Repeat("9", 4096)})
					if err != nil {
						return err
					}
					if resp2.Status >= 200 && resp2.Status < 300 {
						// server tolerated the bogus Depth value
					} else {
						t.ExpectStatusIn(resp2.Status, 400, 413, 414)
					}
					return nil
				},
			},
			{
				ID: "11.5-path-traversal", Group: "robustness", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-11-5")
					for _, p := range []string{
						col + "/../../../../etc/passwd",
						col + "/%2e%2e/%2e%2e/%2e%2e/etc/passwd",
						col + "/..%2f..%2f..%2fetc/passwd",
					} {
						resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: p})
						if err != nil {
							continue
						}
						if resp.Status >= 200 && resp.Status < 300 {
							if strings.Contains(string(resp.Body), "root:") {
								t.Errorf("path traversal %q leaked /etc/passwd", p)
							}
							continue
						}
						t.ExpectStatusIn(resp.Status, 400, 403, 404)
					}
					return nil
				},
			},
			{
				ID: "11.7-unsupported-charset", Group: "robustness", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-11-7", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/x.ics", testdata.MustGet("ical/valid/event.ics"),
						map[string]string{"Content-Type": "text/calendar; charset=x-bogus-charset"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/x.ics")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 415, 400, 403)
					return nil
				},
			},
		},
	})
}
