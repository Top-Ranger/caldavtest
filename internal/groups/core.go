package groups

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

// tokenRe matches a DAV header value: an HTTP token or, per RFC 4918 §10.1,
// a Coded-URL in angle brackets (e.g. <http://apache.org/dav/propset/fs/1>).
var tokenRe = regexp.MustCompile(`^(?:[!#$%&'*+\-.^_` + "`" + `|~0-9A-Za-z]+|<[^<>\s]+>)$`)

func davTokens(hdr map[string][]string) []string {
	vals := hdr[http.CanonicalHeaderKey("DAV")]
	if len(vals) == 0 {
		vals = hdr["DAV"]
	}
	var toks []string
	for _, v := range vals {
		for _, tok := range strings.Split(v, ",") {
			if tok = strings.TrimSpace(tok); tok != "" {
				toks = append(toks, tok)
			}
		}
	}
	return toks
}

func hasToken(toks []string, want string) bool {
	for _, tok := range toks {
		if strings.EqualFold(tok, want) {
			return true
		}
	}
	return false
}

func propfindReq(path, depth string, body []byte) client.Request {
	return client.Request{
		Method:  "PROPFIND",
		Path:    path,
		Body:    body,
		Headers: map[string]string{"Depth": depth},
	}
}

func propfindProps(props ...string) []byte {
	return dav.PropfindBody(false, props...)
}

// registerCore wires roadmap section 0 (discovery & bootstrap). Cases are
// added one roadmap test at a time.
func registerCore(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "discovery",
		Cases: []harness.Case{
			{
				ID: "0.1-options-dav-header", Group: "discovery", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := t.Client.Do(ctx, mkReq("OPTIONS", davRoot(t)))
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204) // RFC 9110 §9.3.7: 204 is valid for OPTIONS
					t.ExpectHeaderPresent(resp.Headers, "DAV")
					t.ExpectHeaderPresent(resp.Headers, "Allow")
					toks := davTokens(resp.Headers)
					if len(toks) == 0 {
						t.Errorf("DAV header has no tokens")
					}
					for _, tok := range toks {
						if !tokenRe.MatchString(tok) {
							t.Errorf("DAV token %q is not well-formed", tok)
						}
					}
					return nil
				},
			},
			{
				ID: "0.2-options-missing-path-404", Group: "discovery", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := t.Client.Do(ctx, mkReq("OPTIONS", "/caldavtest-no-such-path-xyz"))
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 404)
					return nil
				},
			},
			{
				ID: "0.3-propfind-principal", Group: "discovery", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					principal := t.Feats.CurrentPrincipal
					if principal == "" {
						principal = "/"
					}
					resp, err := t.Client.Do(ctx, propfindReq(principal, "0", propfindProps("<D:current-user-principal/>")))
					if err != nil {
						return err
					}
					ms := t.ExpectMultistatus(resp)
					if ms == nil {
						return nil
					}
					if len(ms.Responses) == 0 {
						t.Errorf("multistatus has no responses")
						return nil
					}
					for _, r := range ms.Responses {
						if r.Href == "" {
							t.Errorf("response missing href")
						}
					}
					return nil
				},
			},
			{
				ID: "0.4-discover-home-sets", Group: "discovery", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					principal := t.Feats.CurrentPrincipal
					if principal == "" {
						principal = "/"
					}
					resp, err := t.Client.Do(ctx, propfindReq(principal, "0", propfindProps(
						`<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`, `<R:addressbook-home-set xmlns:R="urn:ietf:params:xml:ns:carddav"/>`,
					)))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					return nil
				},
			},
			{
				ID: "0.5-propfind-depth-infinity", Group: "discovery", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := t.Client.Do(ctx, propfindReq(davRoot(t), "infinity", propfindProps("<D:resourcetype/>")))
					if err != nil {
						return err
					}
					// RFC 4918 §9.1: servers MAY reject Depth: infinity (403 with
					// propfind-finite-depth); one that supports it answers 207.
					t.ExpectStatusIn(resp.Status, 207, 400, 403)
					return nil
				},
			},
			{
				ID: "0.6-propfind-invalid-xml", Group: "discovery", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					variants := [][]byte{
						[]byte("this is not xml at all"),
						[]byte(`<?xml version="1.0"?><propfind xmlns="DAV:"><prop><resourcetype/></propfind>`),
						[]byte(`<propfind xmlns="DAV:"><prop><resourcetype/></prop></propfind`),
					}
					for i, body := range variants {
						resp, err := t.Client.Do(ctx, propfindReq(davRoot(t), "0", body))
						if err != nil {
							return err
						}
						if resp.Status != 400 {
							t.Errorf("variant %d: status: got %d, want 400", i, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "0.7-propfind-invalid-depth", Group: "discovery", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					for i, depth := range []string{"2", "banana", "1.5", "-1"} {
						resp, err := t.Client.Do(ctx, propfindReq(davRoot(t), depth, propfindProps("<D:resourcetype/>")))
						if err != nil {
							return err
						}
						if resp.Status != 400 {
							t.Errorf("depth %q (variant %d): status: got %d, want 400", depth, i, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "0.8-unauthenticated-401", Group: "discovery", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: davRoot(t), Body: propfindProps("<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}, NoAuth: true})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 401)
					t.ExpectHeaderPresent(resp.Headers, "WWW-Authenticate")
					return nil
				},
			},
			{
				ID: "0.9-wrong-credentials-401", Group: "discovery", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					user, _ := t.Client.Credentials()
					wrong := "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":caldavtest-definitely-wrong-password"))
					resp, err := t.Client.Do(ctx, client.Request{
						Method: "PROPFIND", Path: davRoot(t),
						Body:    propfindProps("<D:resourcetype/>"),
						Headers: map[string]string{"Depth": "0"},
						RawAuth: wrong,
					})
					if err != nil {
						return err
					}
					if resp.Status != 401 {
						t.Errorf("wrong password: status: got %d, want 401", resp.Status)
					}
					for i, raw := range []string{"Basic !!!not-base64!!!", "Bearer", "Digest nonsense", `Basic "unclosed`} {
						resp, err := t.Client.Do(ctx, client.Request{
							Method: "PROPFIND", Path: davRoot(t),
							Body:    propfindProps("<D:resourcetype/>"),
							Headers: map[string]string{"Depth": "0"},
							RawAuth: raw,
						})
						if err != nil {
							return err
						}
						if resp.Status != 401 {
							t.Errorf("malformed auth variant %d %q: status: got %d, want 401", i, raw, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "0.10-dav-compliance-classes", Group: "discovery", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := t.Client.Do(ctx, mkReq("OPTIONS", davRoot(t)))
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204) // RFC 9110 §9.3.7: 204 is valid for OPTIONS
					// RFC 4918 §10.1: the DAV header MUST be included in all OPTIONS responses.
					// Only class 1 is required by RFC 4791/6352; classes 2 and 3 are optional.
					for _, class := range []string{"1"} {
						t.ExpectHeaderToken(resp.Headers, "DAV", class)
					}
					if t.Feats.HasCalendar {
						t.ExpectHeaderToken(resp.Headers, "DAV", "calendar-access")
					}
					if t.Feats.HasAddressbook {
						t.ExpectHeaderToken(resp.Headers, "DAV", "addressbook")
					}
					for _, tok := range davTokens(resp.Headers) {
						if !tokenRe.MatchString(tok) {
							t.Errorf("DAV token %q is not spec-valid", tok)
						}
					}
					return nil
				},
			},
			{
				ID: "0.11-options-collection-feature-token", Group: "discovery", Kind: harness.Positive,
				RequiresFunc: func(f *discovery.Features) bool {
					return (f.HasCalendar && f.CalendarHome != "") || (f.HasAddressbook && f.AddressbookHome != "")
				},
				Run: func(ctx context.Context, t *harness.T) error {
					var path, token string
					if t.Feats.HasCalendar && t.Feats.CalendarHome != "" {
						path = strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "cal-011"), "/")
						if err := t.Fixtures.MKCALENDAR(ctx, path, "cal-011", "VEVENT"); err != nil {
							return err
						}
						token = "calendar-access"
					} else {
						path = strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "ab-011"), "/")
						resp, err := t.Fixtures.Request(ctx, "MKCOL", path, []byte(`<?xml version="1.0"?><mkcol xmlns="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><C:addressbook/></resourcetype></prop></set></mkcol>`), nil)
						if err != nil {
							return err
						}
						if resp.Status != 201 {
							return fmt.Errorf("MKCOL addressbook: status %d", resp.Status)
						}
						t.Fixtures.Track(path)
						token = "addressbook"
					}
					resp, err := t.Fixtures.Options(ctx, path)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204) // RFC 9110 §9.3.7: 204 is valid for OPTIONS
					t.ExpectHeaderToken(resp.Headers, "DAV", token)
					return nil
				},
			},
			{
				ID: "0.12-propfind-allprop", Group: "discovery", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					bodies := [][]byte{
						dav.PropfindBody(true),
						[]byte(`<?xml version="1.0" encoding="utf-8"?><propfind xmlns="DAV:"><allprop/><include><resourcetype/><displayname/></include></propfind>`),
					}
					for i, body := range bodies {
						resp, err := t.Client.Do(ctx, propfindReq(davRoot(t), "0", body))
						if err != nil {
							return err
						}
						ms := t.ExpectMultistatus(resp)
						if ms == nil {
							continue
						}
						if i == 1 && len(ms.Responses) > 0 {
							foundRT := false
							for _, r := range ms.Responses {
								if p := r.Prop(); p != nil && (p.Resourcetype.Collection != nil || p.Displayname != "" || p.InnerXML != "") {
									foundRT = true
								}
							}
							if !foundRT {
								t.Errorf("allprop+include: no properties returned")
							}
						}
					}
					return nil
				},
			},
			{
				ID: "0.13-propfind-allprop-and-prop", Group: "discovery", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					bodies := [][]byte{
						[]byte(`<?xml version="1.0"?><propfind xmlns="DAV:"><allprop/><prop><resourcetype/></prop></propfind>`),
						[]byte(`<?xml version="1.0"?><propfind xmlns="DAV:"><prop><displayname/></prop><allprop/></propfind>`),
					}
					for i, body := range bodies {
						resp, err := t.Client.Do(ctx, propfindReq(davRoot(t), "0", body))
						if err != nil {
							return err
						}
						if resp.Status != 400 {
							t.Errorf("variant %d: status: got %d, want 400", i, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "0.14-propfind-propname-allprop", Group: "discovery", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					bodies := [][]byte{
						[]byte(`<?xml version="1.0"?><propfind xmlns="DAV:"><propname/><allprop/></propfind>`),
						[]byte(`<?xml version="1.0"?><propfind xmlns="DAV:"><allprop/><propname/></propfind>`),
					}
					for i, body := range bodies {
						resp, err := t.Client.Do(ctx, propfindReq(davRoot(t), "0", body))
						if err != nil {
							return err
						}
						if resp.Status != 400 {
							t.Errorf("variant %d: status: got %d, want 400", i, resp.Status)
						}
					}
					resp, err := t.Client.Do(ctx, propfindReq(davRoot(t), "0", []byte(`<?xml version="1.0"?><propfind xmlns="DAV:"><propname/></propfind>`)))
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					return nil
				},
			},
			{
				ID: "0.15-options-asterisk", Group: "discovery", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					root, err := t.Client.Do(ctx, mkReq("OPTIONS", davRoot(t)))
					if err != nil {
						return err
					}
					star, err := t.Client.Do(ctx, mkReq("OPTIONS", "*"))
					if err != nil {
						return err
					}
					// RFC 4918 §10.1: the DAV header MUST be included in all
					// OPTIONS responses, including the asterisk form.
					t.ExpectHeaderPresent(star.Headers, "DAV")
					// RFC 9110 §9.3.7 does not mandate a 200 for OPTIONS *;
					// when the server does answer 200 it SHOULD send Allow and
					// the same DAV tokens as OPTIONS /.
					if star.Status == 200 {
						t.ExpectHeaderPresent(star.Headers, "Allow")
						rootToks := davTokens(root.Headers)
						starToks := davTokens(star.Headers)
						for _, tok := range rootToks {
							if !hasToken(starToks, tok) {
								t.Errorf("OPTIONS * DAV missing token %q present on OPTIONS /", tok)
							}
						}
					}
					return nil
				},
			},
			{
				ID: "0.16-propfind-empty-body-allprop", Group: "discovery", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					for i, body := range [][]byte{nil, {}} {
						resp, err := t.Client.Do(ctx, propfindReq(davRoot(t), "0", body))
						if err != nil {
							return err
						}
						if resp.Status != 207 {
							t.Errorf("variant %d: status: got %d, want 207", i, resp.Status)
							continue
						}
						if _, err := dav.ParseMultistatus(resp.Body); err != nil {
							t.Errorf("variant %d: response is not a multistatus: %v", i, err)
						}
					}
					return nil
				},
			},
		},
	})
}
