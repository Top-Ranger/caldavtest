package groups

import (
	"context"
	"strings"

	"caldavtest/internal/harness"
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
		},
	})
}
