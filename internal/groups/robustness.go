package groups

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
	"caldavtest/internal/testdata"
)

// rawStatusLine sends a hand-crafted HTTP request over TCP/TLS and returns
// the response status line. Used for probes net/http refuses to emit.
func rawStatusLine(t *harness.T, raw []byte) (string, error) {
	u, err := url.Parse(t.Client.Base())
	if err != nil {
		return "", err
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		if u.Scheme == "https" {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	conn, err := net.DialTimeout("tcp", host, 10*time.Second)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	if u.Scheme == "https" {
		tc := tls.Client(conn, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
		if err := tc.Handshake(); err != nil {
			return "", err
		}
		conn = tc
	}
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := conn.Write(raw); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// registerRobustness wires roadmap section 11 (cross-feature / robustness).
// Cases are added one roadmap test at a time.
func registerRobustness(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "robustness",
		Cases: []harness.Case{
			{
				ID: "11.1-xxe-external-entity", Group: "robustness", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-11-1")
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
					col := mkDavCol(ctx, t, "col-11-2")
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
					col := mkDavCol(ctx, t, "col-11-3")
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
			{
				ID: "11.9-conflicting-content-length-and-chunked", Group: "robustness", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-11-9")
					u, _ := url.Parse(t.Client.Base())
					user, pass := t.Client.Credentials()
					auth := base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
					// Authenticated, so a 401 cannot mask how the framing conflict is handled.
					raw := fmt.Sprintf("PUT /%s/x.txt HTTP/1.1\r\nHost: %s\r\nAuthorization: Basic %s\r\nContent-Length: 5\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\nhello", col, u.Host, auth)
					line, err := rawStatusLine(t, []byte(raw))
					if err != nil {
						// connection closed/reset without a valid response is safe handling
						return nil
					}
					code, err := parseStatusCode(line)
					if err != nil {
						t.Errorf("%v", err)
						return nil
					}
					// RFC 9112 6.3: a server MAY reject with 400 (or close the
					// connection) a request carrying both Content-Length and
					// Transfer-Encoding, OR process it per Transfer-Encoding;
					// the latter surfaces as an ordinary 4xx/5xx from routing.
					if code == 400 || code == 501 || (code >= 200 && code < 500) {
						return nil
					}
					t.Errorf("conflicting framing: status %d, want 400/501 or normal processing", code)
					return nil
				},
			},
			{
				ID: "11.4-unicode-roundtrip", Group: "robustness", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					name := "Café ☕ Ünïcodé 🎉"
					path := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "cal-11-4"), "/")
					if err := t.Fixtures.MKCALENDAR(ctx, path, name, "VEVENT"); err != nil {
						return err
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, path, "0", false, "<D:displayname/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if r := ms.FindHrefSuffix("/" + path); r == nil || r.Prop() == nil {
						t.Errorf("calendar collection not listed in PROPFIND")
					} else {
						t.ExpectBodyContainsFolded([]byte(r.Prop().InnerXML), name)
					}
					obj := path + "/uni.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(icalEvent("uni-11-4", "20260202T090000Z", "20260202T100000Z", "Sync 🎉 café"))); err != nil {
						return err
					}
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					t.ExpectBodyContainsFolded(get.Body, "SUMMARY:Sync 🎉 café")
					return nil
				},
			},
			{
				ID: "11.8-head-on-calendar-object", Group: "robustness", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-11-8", "VEVENT")
					obj := cal + "/h.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					resp, err := t.Client.Do(ctx, client.Request{Method: "HEAD", Path: obj})
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 204 {
						t.ExpectStatusIn(resp.Status, 200, 204)
					}
					t.ExpectHeaderPresent(resp.Headers, "Content-Length")
					if len(resp.Body) != 0 {
						t.Errorf("HEAD returned %d body bytes, want 0", len(resp.Body))
					}
					return nil
				},
			},
			{
				ID: "11.12-propfind-depth1-mixed-content", Group: "robustness", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-11-12", "VEVENT")
					obj := cal + "/m.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, cal, "1", false, "<D:displayname/>", "<D:getetag/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms.FindHrefSuffix("/"+obj) == nil {
						t.Errorf("PROPFIND Depth:1 on %s did not list object %s", cal, obj)
					}
					return nil
				},
			},
			{
				ID: "11.6-concurrent-if-match-put", Group: "robustness", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-11-6", "VEVENT")
					obj := cal + "/race.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					etag := get.Headers.Get("ETag")
					if etag == "" {
						t.Errorf("GET missing ETag, cannot test If-Match")
						return nil
					}
					const n = 8
					statuses := make(chan int, n)
					var wg sync.WaitGroup
					for i := 0; i < n; i++ {
						wg.Add(1)
						go func(i int) {
							defer wg.Done()
							body := []byte(strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "Valid event", fmt.Sprintf("Racer %d", i)))
							resp, err := t.Client.Do(ctx, client.Request{
								Method: "PUT", Path: obj, Body: body,
								Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8", "If-Match": etag},
							})
							if err != nil {
								statuses <- -1
								return
							}
							statuses <- resp.Status
						}(i)
					}
					wg.Wait()
					close(statuses)
					ok, precondition := 0, 0
					for s := range statuses {
						if s >= 200 && s < 300 {
							ok++
						} else if s == 412 {
							precondition++
						}
					}
					if ok != 1 {
						t.Errorf("concurrent If-Match PUTs: %d succeeded, want exactly 1 (412s: %d)", ok, precondition)
					}
					return nil
				},
			},
			{
				ID: "11.10-well-known-uris", Group: "robustness", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					resolved := false
					for _, wk := range []string{"/.well-known/caldav", "/.well-known/carddav"} {
						resp, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: t.Client.Root() + wk, NoRedirect: true,
							Body:    propfindProps("<D:current-user-principal/>"),
							Headers: map[string]string{"Depth": "0"}})
						if err != nil {
							continue
						}
						switch {
						case resp.Status == 301 || resp.Status == 302 || resp.Status == 303 || resp.Status == 307 || resp.Status == 308:
							t.ExpectHeaderPresent(resp.Headers, "Location")
							resolved = true
						case resp.Status == 200 || resp.Status == 207:
							resolved = true
						case resp.Status == 404:
							// well-known not implemented for this service
						default:
							t.Errorf("%s: unexpected status %d", wk, resp.Status)
						}
					}
					if !resolved {
						t.Errorf("neither /.well-known/caldav nor /.well-known/carddav resolved (301/302/207)")
					}
					return nil
				},
			},
			{
				ID: "11.11-crlf-property-injection", Group: "robustness", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-11-11")
					inj := "inj\r\nX-Injected: yes"
					body := []byte(`<?xml version="1.0"?><D:propertyupdate xmlns:D="DAV:"><D:set><D:prop><D:displayname>` + inj + `</D:displayname></D:prop></D:set></D:propertyupdate>`)
					resp, err := t.Fixtures.Request(ctx, "PROPPATCH", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status == 400 || resp.Status == 403 {
						return nil
					}
					if resp.Status != 207 {
						t.ExpectStatusIn(resp.Status, 207, 400, 403)
						return nil
					}
					_, resp2, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:displayname/>")
					if err != nil {
						return err
					}
					if strings.Contains(string(resp2.Body), "\r\nX-Injected") {
						t.Errorf("raw CRLF from PROPPATCH value reflected in later PROPFIND response")
					}
					return nil
				},
			},
			{
				ID: "11.13-redirect-loop-no-hang", Group: "robustness", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					start := time.Now()
					_, _ = t.Client.Do(ctx, client.Request{Method: "GET", Path: "/.well-known/caldav"})
					elapsed := time.Since(start)
					if elapsed > 20*time.Second {
						t.Errorf("well-known redirect followed for %v (>20s), possible redirect loop hang", elapsed)
					}
					return nil
				},
			},
		},
	})
}
