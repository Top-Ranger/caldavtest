package groups

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

// davRoot returns the path that serves the DAV root (well-known target when
// the server redirects, else "/"), for probes aimed at the DAV root itself
// rather than at a user's home collection.
func davRoot(t *harness.T) string {
	if t.Feats.DavBase != "" {
		return t.Feats.DavBase
	}
	return "/"
}

func davBase(t *harness.T) string {
	if t.Feats.CalendarHome != "" {
		return t.Feats.CalendarHome
	}
	if t.Feats.AddressbookHome != "" {
		return t.Feats.AddressbookHome
	}
	if len(t.Feats.PrincipalCollections) > 0 {
		return t.Feats.PrincipalCollections[0]
	}
	if t.Feats.CurrentPrincipal != "" {
		return t.Feats.CurrentPrincipal
	}
	return "/"
}

func davPath(t *harness.T, name string) string {
	base := davBase(t)
	if t.Feats.PlainHome != "" {
		base = t.Feats.PlainHome
	} else if t.Feats.GenericHome != "" {
		base = t.Feats.GenericHome
	}
	return strings.TrimPrefix(t.Fixtures.HomePath(base, name), "/")
}

func davPlainHome(t *harness.T, label string) string {
	if t.Feats.PlainHome == "" {
		panic(fmt.Errorf("%s: no verified plain WebDAV home: %w", label, fixtures.ErrUnsupported))
	}
	return t.Feats.PlainHome
}

func davCol(t *harness.T, name string) string {
	home := davPlainHome(t, "davCol "+name)
	return strings.TrimPrefix(t.Fixtures.HomePath(home, name), "/")
}

func davGenericCol(t *harness.T, name string) string {
	if t.Feats.PlainHome == "" && t.Feats.GenericHome == "" {
		panic(fmt.Errorf("davGenericCol %s: no verified generic WebDAV home: %w", name, fixtures.ErrUnsupported))
	}
	return davPath(t, name)
}

func expectReportOnOrdinaryCollection(ctx context.Context, t *harness.T, collection string, resp *client.Response, report string) {
	switch resp.Status {
	case 400, 403, 409:
		return
	case 200, 207:
		ms, _, err := t.Fixtures.Propfind(ctx, collection, "0", false, "<D:supported-report-set/>")
		if err != nil {
			t.Errorf("REPORT %s succeeded on an ordinary collection but supported-report-set is unreadable: %v", report, err)
			return
		}
		r := ms.FindHrefSuffix("/" + collection)
		if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, report) {
			t.Errorf("REPORT %s succeeded on an ordinary collection that does not list it in DAV:supported-report-set (RFC 4791 §7)", report)
		}
	default:
		t.Errorf("REPORT %s on an ordinary collection: status %d, want 2xx with the report advertised, or 400/403/409", report, resp.Status)
	}
}

func putText(ctx context.Context, t *harness.T, path, body string) error {
	return t.Fixtures.PUT(ctx, path, "text/plain; charset=utf-8", []byte(body))
}

func strictWebDAVLastModified(t *harness.T, label string, resp *client.Response) (time.Time, bool) {
	if !strictExpectStatus(t, label, resp, 200) {
		return time.Time{}, false
	}
	value := strings.TrimSpace(resp.Headers.Get("Last-Modified"))
	if value == "" {
		t.Notef("SHOULD: %s omitted Last-Modified; dependent conditional date checks were not run", label)
		return time.Time{}, false
	}
	parsed, err := http.ParseTime(value)
	if err != nil {
		t.Errorf("%s: Last-Modified %q is invalid: %v", label, value, err)
		return time.Time{}, false
	}
	return parsed, true
}

func strictDestinationStatus(t *harness.T, label string, resp *client.Response) {
	strictNon2xx(t, label, resp)
	if resp.Status != 400 {
		t.Notef("SHOULD: %s returned HTTP %d instead of 400", label, resp.Status)
	}
}

func strictExpectCollectionMembers(ctx context.Context, t *harness.T, col string, want ...string) error {
	ms, _, err := t.Fixtures.Propfind(ctx, col, "1", false, "<D:resourcetype/>")
	if err != nil {
		return err
	}
	if len(ms.Responses) != len(want)+1 {
		t.Errorf("collection %s has %d Depth-1 responses, want %d", col, len(ms.Responses), len(want)+1)
	}
	for _, path := range want {
		if ms.FindHrefSuffix("/"+path) == nil {
			t.Errorf("collection %s is missing member %s", col, path)
		}
	}
	return nil
}

type copyMoveDestinationProbe struct {
	name  string
	query string
}

func runCopyMoveDestination(ctx context.Context, t *harness.T, col string, probe copyMoveDestinationProbe) error {
	for _, method := range []string{"COPY", "MOVE"} {
		src := col + "/" + strings.ToLower(method) + "-src.txt"
		dst := col + "/" + strings.ToLower(method) + "-dst.txt"
		if err := putText(ctx, t, src, "data"); err != nil {
			return err
		}
		t.Fixtures.Track(dst)
		dstURL := t.Client.Root() + "/" + dst + probe.query
		if probe.query != "" {
			defer func(rawurl string) {
				errs := harness.RunCleanup(ctx, "copy/move query Destination cleanup "+rawurl, 15*time.Second, func(cleanupCtx context.Context) []error {
					resp, err := t.Client.Do(cleanupCtx, client.Request{Method: "DELETE", Path: rawurl})
					if err != nil {
						return []error{fmt.Errorf("cleanup DELETE %s: %w", rawurl, err)}
					}
					if (resp.Status < 200 || resp.Status >= 300) && resp.Status != 404 {
						return []error{fmt.Errorf("cleanup DELETE %s: status %d", rawurl, resp.Status)}
					}
					return nil
				})
				for _, err := range errs {
					t.Errorf("%v", err)
				}
			}(dstURL)
		}
		label := method + " " + probe.name + " Destination"
		resp, err := t.Fixtures.Request(ctx, method, src, nil, map[string]string{"Destination": "/" + dst + probe.query})
		if err != nil {
			return err
		}
		if probe.query != "" && (resp.Status < 200 || resp.Status >= 300) {
			strictNoteStatus(t, label, resp)
			return fmt.Errorf("server refused query Destination with HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		if !strictExpectStatus(t, label, resp, 201) {
			return nil
		}
		var get *client.Response
		if probe.query != "" {
			get, err = t.Client.Do(ctx, client.Request{Method: "GET", Path: dstURL})
		} else {
			get, err = t.Fixtures.GET(ctx, dst)
		}
		if err != nil {
			return err
		}
		if strictExpectStatus(t, label+" destination GET", get, 200) && string(get.Body) != "data" {
			t.Errorf("%s destination body = %q, want data", label, get.Body)
		}
		source, err := t.Fixtures.GET(ctx, src)
		if err != nil {
			return err
		}
		if method == "MOVE" {
			strictExpectStatus(t, label+" source removal", source, 404)
		} else if strictExpectStatus(t, label+" source preservation", source, 200) && string(source.Body) != "data" {
			t.Errorf("%s source body = %q, want data", label, source.Body)
		}
	}
	return nil
}

// registerWebDAV wires roadmap section 1 (core WebDAV, RFC 4918). Cases are
// added one roadmap test at a time.
func registerWebDAV(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "webdav-core",
		Cases: []harness.Case{
			{
				ID: "1.1-propfind-depth1-children", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-1")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/file.txt"
					if err := putText(ctx, t, obj, "hello webdav"); err != nil {
						return err
					}
					ms, _, err := t.Fixtures.Propfind(ctx, col, "1", false,
						"<D:resourcetype/>", "<D:getcontentlength/>", "<D:getlastmodified/>")
					if err != nil {
						return err
					}
					child := ms.FindHrefSuffix("/" + obj)
					if child == nil {
						t.Errorf("multistatus missing child href /%s", obj)
						return nil
					}
					p := child.Prop()
					if p == nil || p.Resourcetype.Collection != nil {
						t.Errorf("child resourcetype is collection, want plain resource")
					}
					if p != nil && p.Getcontentlength != int64(len("hello webdav")) {
						t.Errorf("getcontentlength = %d, want %d", p.Getcontentlength, len("hello webdav"))
					}
					return nil
				},
			},
			{
				ID: "1.2-propfind-unknown-prop-404-propstat", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-2")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					body := propfindProps("<D:getcontentlength/>", `<X:unknownprop xmlns:X="urn:caldavtest:unknown"/>`)
					resp, err := t.Fixtures.Request(ctx, "PROPFIND", obj, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					ms := t.ExpectMultistatus(resp)
					if ms == nil {
						return nil
					}
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil {
						t.Errorf("multistatus missing href /%s", obj)
						return nil
					}
					var has200, has404 bool
					for _, ps := range r.Propstats {
						if strings.Contains(ps.Status, "200") {
							has200 = true
							if !strings.Contains(ps.Prop.InnerXML, "getcontentlength") {
								t.Errorf("200 propstat missing getcontentlength")
							}
						}
						if strings.Contains(ps.Status, "404") {
							has404 = true
							if !strings.Contains(ps.Prop.InnerXML, "unknownprop") {
								t.Errorf("404 propstat missing unknownprop")
							}
						}
					}
					if !has200 {
						t.Errorf("no 200 propstat for known property")
					}
					if !has404 {
						t.Errorf("no 404 propstat for unknown property")
					}
					return nil
				},
			},
			{
				ID: "1.3-proppatch-dead-property-roundtrip", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-3")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					if !strictSetDeadProperty(ctx, t, obj, "color", "blue") {
						return nil
					}
					getBody := propfindProps(`<X:color xmlns:X="urn:caldavtest:test"/>`)
					resp, err := t.Fixtures.Request(ctx, "PROPFIND", obj, getBody, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					ms := t.ExpectMultistatus(resp)
					if ms != nil {
						r := ms.FindHrefSuffix("/" + obj)
						ps := strictPropstat(r, testNamespace, "color", 200)
						if ps == nil || !strings.Contains(ps.Prop.InnerXML, "blue") {
							t.Errorf("dead property did not round-trip (want value blue)")
						}
					}
					resp, err = t.Fixtures.Request(ctx, "PROPPATCH", obj, dav.PropPatchRemoveBody(`<X:color xmlns:X="urn:caldavtest:test"/>`), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					resp, err = t.Fixtures.Request(ctx, "PROPFIND", obj, getBody, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					ms = t.ExpectMultistatus(resp)
					if ms != nil {
						r := ms.FindHrefSuffix("/" + obj)
						if r != nil && r.Prop() != nil && strings.Contains(r.Prop().InnerXML, "blue") {
							t.Errorf("dead property still present after remove")
						}
					}
					return nil
				},
			},
			{
				ID: "1.4-proppatch-protected-property", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-4")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					if !strictSetDeadProperty(ctx, t, obj, "color", "old") {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:propertyupdate xmlns:D="DAV:" xmlns:X="urn:caldavtest:test"><D:set><D:prop><X:color>new</X:color></D:prop></D:set><D:set><D:prop><D:getcontentlength>999</D:getcontentlength></D:prop></D:set><D:set><D:prop><X:after>dependent</X:after></D:prop></D:set></D:propertyupdate>`)
					resp, err := t.Fixtures.Request(ctx, "PROPPATCH", obj, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 207 {
						strictNoteStatus(t, "PROPPATCH protected property high-level rejection", resp)
						if resp.Status < 400 || resp.Status >= 500 {
							t.Errorf("PROPPATCH protected property: status %d, want 207 property failure or high-level 4xx rejection", resp.Status)
						}
					} else {
						ms := t.ExpectMultistatus(resp)
						r := strictResponse(t, ms, obj, "PROPPATCH protected property")
						strictExpectNo200Propstats(t, "PROPPATCH atomic failure", r)
						strictExpectFailedPropstat(t, "protected getcontentlength", r, davNamespace, "getcontentlength", 403)
						strictExpectPropstat(t, "dependent color", r, testNamespace, "color", 424)
						strictExpectPropstat(t, "dependent after", r, testNamespace, "after", 424)
						strictNoteXMLElement(t, "protected-property PROPPATCH", resp.Body, davNamespace, "cannot-modify-protected-property")
					}
					pf, err := t.Fixtures.Request(ctx, "PROPFIND", obj, propfindProps(`<X:color xmlns:X="urn:caldavtest:test"/>`, `<X:after xmlns:X="urn:caldavtest:test"/>`), map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					ms := t.ExpectMultistatus(pf)
					r := strictResponse(t, ms, obj, "PROPPATCH rollback verification")
					color := strictPropstat(r, testNamespace, "color", 200)
					if color == nil || !strings.Contains(color.Prop.InnerXML, "old") || strings.Contains(color.Prop.InnerXML, "new") {
						t.Errorf("atomic PROPPATCH changed the original dead property: %.160s", resp.Body)
					}
					strictExpectPropstat(t, "dependent property rollback", r, testNamespace, "after", 404)
					return nil
				},
			},
			{
				ID: "1.5-proppatch-malformed", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-5")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					for i, body := range [][]byte{
						nil,
						[]byte("not xml"),
						[]byte(`<propertyupdate xmlns="DAV:"><set><prop><displayname>x</displayname></set></propertyupdate>`),
					} {
						resp, err := t.Fixtures.Request(ctx, "PROPPATCH", obj, body, nil)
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
				ID: "1.6-mkcol-creates-collection", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-1-6")
					resp, err := t.Fixtures.Request(ctx, "MKCOL", col, nil, nil)
					if err != nil {
						return err
					}
					if err := mkcolRefused(resp.Status); err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 201)
					t.Fixtures.Track(col)
					resp2, err := t.Fixtures.Request(ctx, "MKCOL", col+"/", nil, nil)
					if err != nil {
						return err
					}
					if resp2.Status != 201 && resp2.Status != 405 {
						t.Errorf("MKCOL trailing-slash variant: status %d, want 201 or 405 (already exists)", resp2.Status)
					}
					ms, _, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					t.ExpectResourcetype(ms, "/"+col, "collection")
					return nil
				},
			},
			{
				ID: "1.7-mkcol-existing-405", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-1-7")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					for i, p := range []string{col, col + "/"} {
						resp, err := t.Fixtures.Request(ctx, "MKCOL", p, nil, nil)
						if err != nil {
							return err
						}
						if resp.Status != 405 {
							t.Errorf("variant %d (%q): status: got %d, want 405", i, p, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "1.8-mkcol-with-body", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-1-8")
					body := []byte(`<?xml version="1.0"?><mkcol xmlns="DAV:"><set><prop><resourcetype><collection/></resourcetype><displayname>ext-mkcol</displayname></prop></set></mkcol>`)
					resp, err := t.Fixtures.Request(ctx, "MKCOL", col, body, nil)
					if err != nil {
						return err
					}
					if err := mkcolRefused(resp.Status); err != nil {
						return err
					}
					if resp.Status != 415 && resp.Status != 201 {
						t.Errorf("status: got %d, want 415 (no extended MKCOL) or 201 (RFC 5689 supported)", resp.Status)
					}
					if resp.Status == 201 {
						t.Fixtures.Track(col)
					}
					return nil
				},
			},
			{
				ID: "1.9-extended-mkcol-sets-props", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-1-9")
					body := []byte(`<?xml version="1.0"?><mkcol xmlns="DAV:"><set><prop><resourcetype><collection/></resourcetype><displayname>ext-mkcol-1-9</displayname></prop></set></mkcol>`)
					resp, err := t.Fixtures.Request(ctx, "MKCOL", col, body, nil)
					if err != nil {
						return err
					}
					if err := mkcolRefused(resp.Status); err != nil {
						return err
					}
					if resp.Status == 415 {
						return fmt.Errorf("extended MKCOL body type is unsupported: %w", fixtures.ErrUnsupported)
					}
					if resp.Status != 201 {
						t.Errorf("status: got %d, want 201", resp.Status)
						return nil
					}
					t.Fixtures.Track(col)
					ms, _, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:displayname/><D:resourcetype/>")
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + col)
					displayname := strictPropstat(r, davNamespace, "displayname", 200)
					if displayname == nil || strings.TrimSpace(displayname.Prop.Displayname) != "ext-mkcol-1-9" {
						t.Errorf("displayname not set by extended MKCOL")
					}
					resourcetype := strictPropstat(r, davNamespace, "resourcetype", 200)
					if resourcetype == nil || !resourcetype.Prop.HasResourcetype("collection") {
						t.Errorf("collection resourcetype not set by extended MKCOL")
					}
					return nil
				},
			},
			{
				ID: "1.10-mkcol-under-file-409", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-10")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					file := col + "/f.txt"
					if err := putText(ctx, t, file, "data"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "MKCOL", file+"/child", nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 409, 403)
					return nil
				},
			},
			{
				ID: "1.11-put-get-identical", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-11")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					content := "line one\r\nline two with unicode ✓\r\n"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte(content), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 201)
					t.Fixtures.Track(obj)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					if string(get.Body) != content {
						t.Errorf("GET body = %q, want %q", get.Body, content)
					}
					ct := get.Headers.Get("Content-Type")
					if !strings.Contains(ct, "text/plain") {
						t.Errorf("Content-Type = %q, want text/plain", ct)
					}
					t.ExpectHeaderPresent(get.Headers, "ETag")
					return nil
				},
			},
			{
				ID: "1.12-put-overwrite", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-12")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("v2-replaced"), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					if string(get.Body) != "v2-replaced" {
						t.Errorf("after overwrite GET body = %q, want %q", get.Body, "v2-replaced")
					}
					return nil
				},
			},
			{
				ID: "1.13-put-missing-parent-409", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					base := davGenericCol(t, "col-1-13")
					if err := t.Fixtures.MKCOL(ctx, base); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", base+"/no-such-parent/f.txt", []byte("x"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 409, 403)
					return nil
				},
			},
			{
				ID: "1.14-put-content-length-mismatch", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-1-14")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					shortCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
					defer cancel()
					override := int64(999)
					resp, err := t.Client.Do(shortCtx, client.Request{
						Method: "PUT", Path: "/" + obj, Body: []byte("12345"),
						Headers:               map[string]string{"Content-Type": "text/plain"},
						ContentLengthOverride: &override,
					})
					if err != nil {
						// Transport-level rejection (timeout, connection reset,
						// or net/http refusing the mismatched Content-Length)
						// is a safe handling of the probe.
						return nil
					}
					if resp.Status == 400 || resp.Status == 408 || resp.Status == 413 {
						return nil
					}
					t.Errorf("status: got %d, want 400/408/413 (or request hang guarded by timeout)", resp.Status)
					return nil
				},
			},
			{
				ID: "1.15-get-range-206", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-15")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					content := "0123456789abcdef"
					if err := putText(ctx, t, obj, content); err != nil {
						return err
					}
					head, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					etag := head.Headers.Get("ETag")
					resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"Range": "bytes=2-5"})
					if err != nil {
						return err
					}
					if resp.Status == 200 {
						strictNoteStatus(t, "Range ignored", resp)
						if string(resp.Body) != content {
							t.Errorf("ignored Range returned body %q, want full representation", resp.Body)
						}
						return nil
					}
					strictExpectStatus(t, "single byte range", resp, 206)
					if string(resp.Body) != content[2:6] {
						t.Errorf("range body = %q, want %q", resp.Body, content[2:6])
					}
					if cr := strings.TrimSpace(resp.Headers.Get("Content-Range")); cr != "bytes 2-5/16" {
						t.Errorf("Content-Range = %q, want %q", cr, "bytes 2-5/16")
					}
					multi, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"Range": "bytes=0-1,4-5"})
					if err != nil {
						return err
					}
					if multi.Status == 200 {
						t.Notef("server ignored the multiple-range request")
						if string(multi.Body) != content {
							t.Errorf("ignored multiple ranges returned body %q, want full representation", multi.Body)
						}
					} else if multi.Status == 206 {
						mediaType, params, mimeErr := mime.ParseMediaType(multi.Headers.Get("Content-Type"))
						if mimeErr != nil || mediaType != "multipart/byteranges" || params["boundary"] == "" {
							t.Errorf("multiple ranges Content-Type = %q, want multipart/byteranges with boundary", multi.Headers.Get("Content-Type"))
						} else {
							mr := multipart.NewReader(bytes.NewReader(multi.Body), params["boundary"])
							wantRanges := []string{"bytes 0-1/16", "bytes 4-5/16"}
							wantBodies := []string{"01", "45"}
							for i := range wantRanges {
								part, partErr := mr.NextPart()
								if partErr != nil {
									t.Errorf("multipart range %d: %v", i, partErr)
									break
								}
								body, readErr := io.ReadAll(part)
								if readErr != nil {
									t.Errorf("multipart range %d: %v", i, readErr)
									break
								}
								if strings.TrimSpace(part.Header.Get("Content-Range")) != wantRanges[i] || string(body) != wantBodies[i] {
									t.Errorf("multipart range %d = %q %q, want %q %q", i, part.Header.Get("Content-Range"), body, wantRanges[i], wantBodies[i])
								}
							}
							if part, partErr := mr.NextPart(); partErr != io.EOF {
								t.Errorf("multipart ranges have an extra part or invalid framing: part=%v err=%v", part != nil, partErr)
							}
						}
					} else {
						strictExpectStatus(t, "multiple byte ranges", multi, 200, 206)
					}
					if etag != "" {
						for _, validator := range []string{etag, strictWeakETag(etag), `"stale-if-range"`} {
							conditional, condErr := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"Range": "bytes=2-5", "If-Range": validator})
							if condErr != nil {
								return condErr
							}
							if validator == etag && !strings.HasPrefix(etag, "W/") {
								if conditional.Status == 206 {
									strictNoteStatus(t, "matching strong If-Range", conditional)
									if string(conditional.Body) != content[2:6] {
										t.Errorf("matching If-Range body = %q, want %q", conditional.Body, content[2:6])
									}
								} else {
									strictExpectStatus(t, "matching strong If-Range with Range ignored", conditional, 200)
									if string(conditional.Body) != content {
										t.Errorf("matching If-Range with Range ignored did not return the full representation")
									}
								}
							} else {
								strictExpectStatus(t, "weak or stale If-Range", conditional, 200)
								if string(conditional.Body) != content {
									t.Errorf("weak or stale If-Range did not return the full representation")
								}
							}
						}
					}
					return nil
				},
			},
			{
				ID: "1.16-get-range-unsatisfiable", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-16")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					content := "0123456789abcdef"
					if err := putText(ctx, t, obj, content); err != nil {
						return err
					}
					for _, rng := range []string{"bytes=100-200", "bytes=16-"} {
						resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"Range": rng})
						if err != nil {
							return err
						}
						if resp.Status == 200 {
							strictNoteStatus(t, "unsatisfiable Range ignored", resp)
							if string(resp.Body) != content {
								t.Errorf("ignored unsatisfiable Range %q returned a partial body", rng)
							}
							continue
						}
						strictNoteStatus(t, "unsatisfiable Range", resp)
						if resp.Status >= 200 && resp.Status < 300 {
							t.Errorf("unsatisfiable Range %q returned unexpected 2xx status %d", rng, resp.Status)
							continue
						}
						if resp.Status != 416 {
							t.Notef("SHOULD: unsatisfiable Range used HTTP %d instead of 416", resp.Status)
						} else if strings.TrimSpace(resp.Headers.Get("Content-Range")) != "bytes */16" {
							t.Notef("SHOULD: 416 Content-Range = %q, want bytes */16", resp.Headers.Get("Content-Range"))
						}
					}
					resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"Range": "items=0-1"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "unknown Range unit ignored", resp, 200)
					if string(resp.Body) != content {
						t.Errorf("unknown Range unit did not return the full representation")
					}
					resp, err = t.Fixtures.Request(ctx, "HEAD", obj, nil, map[string]string{"Range": "bytes=0-1"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "Range on HEAD ignored", resp, 200)
					if len(resp.Body) != 0 {
						t.Errorf("HEAD with Range returned a body")
					}
					resp, err = t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"Range": "bytes=not-a-range"})
					if err != nil {
						return err
					}
					strictNoteStatus(t, "invalid Range specifier", resp)
					if resp.Status == 200 {
						if string(resp.Body) != content {
							t.Errorf("ignored invalid Range did not return the full representation")
						}
					} else if resp.Status >= 200 && resp.Status < 300 {
						t.Errorf("invalid Range specifier returned unexpected 2xx status %d", resp.Status)
					} else {
						t.Notef("server rejected the invalid Range specifier with HTTP %d", resp.Status)
					}
					return nil
				},
			},
			{
				ID: "1.17-copy-resource", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-17")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/src.txt"
					dst := col + "/dst.txt"
					if err := putText(ctx, t, src, "copy me"); err != nil {
						return err
					}
					if !strictSetDeadProperty(ctx, t, src, "color", "blue") {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "COPY", src, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dst,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 201, 204)
					t.Fixtures.Track(dst)
					get, err := t.Fixtures.GET(ctx, dst)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					if string(get.Body) != "copy me" {
						t.Errorf("copied body = %q, want %q", get.Body, "copy me")
					}
					ms, _, err := t.Fixtures.Propfind(ctx, dst, "0", false, `<X:color xmlns:X="urn:caldavtest:test"/>`, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					r := strictResponse(t, ms, dst, "COPY property verification")
					if color := strictPropstat(r, testNamespace, "color", 200); color != nil && !strings.Contains(color.Prop.InnerXML, "blue") {
						t.Errorf("COPY changed the dead property value")
					} else if color == nil && strictPropstat(r, testNamespace, "color", 404) != nil {
						t.Notef("SHOULD: COPY did not duplicate the dead property")
					} else if color == nil {
						t.Errorf("COPY dead property returned no 200 or 404 propstat")
					}
					strictExpectPropstat(t, "COPY live resourcetype", r, davNamespace, "resourcetype", 200)
					return nil
				},
			},
			{
				ID: "1.18-copy-collection-infinity", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					src := davCol(t, "col-1-18-src")
					if err := t.Fixtures.MKCOL(ctx, src); err != nil {
						return err
					}
					if err := putText(ctx, t, src+"/a.txt", "aaa"); err != nil {
						return err
					}
					if !strictSetDeadProperty(ctx, t, src+"/a.txt", "color", "blue") {
						return nil
					}
					if err := t.Fixtures.MKCOL(ctx, src+"/sub"); err != nil {
						return err
					}
					if err := putText(ctx, t, src+"/sub/b.txt", "bbb"); err != nil {
						return err
					}
					dst := davCol(t, "col-1-18-dst")
					resp, err := t.Fixtures.Request(ctx, "COPY", src, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dst,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 201, 204)
					t.Fixtures.Track(dst)
					// RFC 4918 §9.1: Depth:1 lists only the collection and its
					// direct children, so sub/b.txt needs a second Depth:1 query.
					ms, _, err := t.Fixtures.Propfind(ctx, dst, "1", false, "<D:resourcetype/>", `<X:color xmlns:X="urn:caldavtest:test"/>`)
					if err != nil {
						return err
					}
					rA := ms.FindHrefSuffix("/" + dst + "/a.txt")
					if rA == nil {
						t.Errorf("multistatus missing href %q", "/"+dst+"/a.txt")
					} else if color := strictPropstat(rA, testNamespace, "color", 200); color != nil && !strings.Contains(color.Prop.InnerXML, "blue") {
						t.Errorf("collection COPY changed a dead property")
					} else if color == nil && strictPropstat(rA, testNamespace, "color", 404) != nil {
						t.Notef("SHOULD: collection COPY did not duplicate a dead property")
					}
					if ms.FindHrefSuffix("/"+dst+"/sub") == nil {
						t.Errorf("multistatus missing href %q", "/"+dst+"/sub")
					}
					ms2, _, err := t.Fixtures.Propfind(ctx, dst+"/sub", "1", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					if ms2.FindHrefSuffix("/"+dst+"/sub/b.txt") == nil {
						t.Errorf("multistatus missing href %q", "/"+dst+"/sub/b.txt")
					}
					return nil
				},
			},
			{
				ID: "1.19-copy-collection-depth0", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					src := davCol(t, "col-1-19-src")
					if err := t.Fixtures.MKCOL(ctx, src); err != nil {
						return err
					}
					if err := putText(ctx, t, src+"/a.txt", "aaa"); err != nil {
						return err
					}
					dst := davCol(t, "col-1-19-dst")
					resp, err := t.Fixtures.Request(ctx, "COPY", src, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dst,
						"Depth":       "0",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 201, 204)
					t.Fixtures.Track(dst)
					ms, _, err := t.Fixtures.Propfind(ctx, dst, "1", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					if ms.FindHrefSuffix("/"+dst+"/a.txt") != nil {
						t.Errorf("Depth:0 COPY copied child a.txt, want collection only")
					}
					return nil
				},
			},
			{
				ID: "1.20-copy-move-default-overwrite-t", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-20")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/src.txt"
					dst := col + "/dst.txt"
					if err := putText(ctx, t, src, "src"); err != nil {
						return err
					}
					if err := putText(ctx, t, dst, "dst-original"); err != nil {
						return err
					}
					for i, method := range []string{"COPY", "MOVE"} {
						resp, err := t.Fixtures.Request(ctx, method, src, nil, map[string]string{
							"Destination": t.Client.Root() + "/" + dst,
						})
						if err != nil {
							return err
						}
						if resp.Status != 200 && resp.Status != 201 && resp.Status != 204 {
							t.Errorf("%s without Overwrite (variant %d): status: got %d, want 2xx (default Overwrite: T)", method, i, resp.Status)
							return nil
						}
						get, err := t.Fixtures.GET(ctx, dst)
						if err != nil {
							return err
						}
						if string(get.Body) != "src" {
							t.Errorf("%s without Overwrite: destination = %q, want %q (default Overwrite: T)", method, get.Body, "src")
						}
						if method == "MOVE" {
							break
						}
						if err := putText(ctx, t, dst, "dst-original"); err != nil {
							return err
						}
					}
					return nil
				},
			},
			{
				ID: "1.21-copy-move-overwrite-t", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-21")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/src.txt"
					dst := col + "/dst.txt"
					if err := putText(ctx, t, src, "new-content"); err != nil {
						return err
					}
					if err := putText(ctx, t, dst, "old-content"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "COPY", src, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dst,
						"Overwrite":   "T",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					get, err := t.Fixtures.GET(ctx, dst)
					if err != nil {
						return err
					}
					if string(get.Body) != "new-content" {
						t.Errorf("destination = %q, want %q after Overwrite: T", get.Body, "new-content")
					}
					return nil
				},
			},
			{
				ID: "1.22-copy-move-missing-dst-collection-409", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-22")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/src.txt"
					if err := putText(ctx, t, src, "data"); err != nil {
						return err
					}
					dst := col + "/no-such-col/dst.txt"
					for i, method := range []string{"COPY", "MOVE"} {
						resp, err := t.Fixtures.Request(ctx, method, src, nil, map[string]string{
							"Destination": t.Client.Root() + "/" + dst,
						})
						if err != nil {
							return err
						}
						if resp.Status != 409 {
							t.Errorf("%s to missing collection (variant %d): status: got %d, want 409", method, i, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "1.23-copy-overwrite-f-existing-412", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-23")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/src.txt"
					dst := col + "/dst.txt"
					if err := putText(ctx, t, src, "src"); err != nil {
						return err
					}
					if err := putText(ctx, t, dst, "dst"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "COPY", src, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dst,
						"Overwrite":   "F",
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 412)
					return nil
				},
			},
			{
				ID: "1.24-move-resource", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-24")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/src.txt"
					dst := col + "/dst.txt"
					if err := putText(ctx, t, src, "move me"); err != nil {
						return err
					}
					if !strictSetDeadProperty(ctx, t, src, "color", "blue") {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "MOVE", src, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dst,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 201, 204)
					t.Fixtures.Track(dst)
					srcGet, err := t.Fixtures.GET(ctx, src)
					if err != nil {
						return err
					}
					t.ExpectStatus(srcGet.Status, 404)
					dstGet, err := t.Fixtures.GET(ctx, dst)
					if err != nil {
						return err
					}
					t.ExpectStatus(dstGet.Status, 200)
					if string(dstGet.Body) != "move me" {
						t.Errorf("moved body = %q, want %q", dstGet.Body, "move me")
					}
					ms, _, err := t.Fixtures.Propfind(ctx, dst, "0", false, `<X:color xmlns:X="urn:caldavtest:test"/>`, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					r := strictResponse(t, ms, dst, "MOVE property verification")
					color := strictPropstat(r, testNamespace, "color", 200)
					if color == nil || !strings.Contains(color.Prop.InnerXML, "blue") {
						t.Errorf("MOVE did not preserve the dead property")
					}
					strictExpectPropstat(t, "MOVE live resourcetype", r, davNamespace, "resourcetype", 200)
					return nil
				},
			},
			{
				ID: "1.25-move-collection-into-own-child", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-1-25")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					if err := t.Fixtures.MKCOL(ctx, col+"/child"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "MOVE", col, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + col + "/child/moved",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 403, 409, 400)
					return nil
				},
			},
			{
				ID: "1.26-delete-resource", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-26")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "bye"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "DELETE", obj, nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					return nil
				},
			},
			{
				ID: "1.27-delete-collection-tree", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-27")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					if err := putText(ctx, t, col+"/a.txt", "a"); err != nil {
						return err
					}
					if err := t.Fixtures.MKCOL(ctx, col+"/sub"); err != nil {
						return err
					}
					if err := putText(ctx, t, col+"/sub/b.txt", "b"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "DELETE", col, nil, map[string]string{"Depth": "infinity"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					for _, p := range []string{col, col + "/a.txt", col + "/sub", col + "/sub/b.txt"} {
						get, err := t.Fixtures.GET(ctx, p)
						if err != nil {
							return err
						}
						if get.Status != 404 {
							t.Errorf("GET /%s after tree DELETE: status %d, want 404", p, get.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "1.28-delete-nonexistent-404", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-1-28")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "DELETE", col+"/no-such.txt", nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 404)
					return nil
				},
			},
			{
				ID: "1.30-get-if-none-match-304", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-30")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "etag me"); err != nil {
						return err
					}
					head, err := t.Fixtures.Request(ctx, "GET", obj, nil, nil)
					if err != nil {
						return err
					}
					if !strictExpectStatus(t, "If-None-Match baseline GET", head, 200) {
						return nil
					}
					if string(head.Body) != "etag me" {
						t.Errorf("If-None-Match baseline GET body = %q, want %q", head.Body, "etag me")
					}
					etag := head.Headers.Get("ETag")
					if etag == "" {
						t.Errorf("GET response missing ETag")
						return nil
					}
					weak := etag
					if !strings.HasPrefix(weak, "W/") {
						if strings.HasPrefix(weak, `"`) {
							weak = "W/" + weak
						} else {
							weak = `W/"` + weak + `"`
						}
					}
					nonmatch := `"caldavtest-not-the-etag"`
					if strings.TrimPrefix(etag, "W/") == strings.TrimPrefix(nonmatch, "W/") {
						nonmatch = `"caldavtest-not-the-etag-either"`
					}
					for i, inm := range []string{etag, weak, "*", nonmatch + ", " + weak} {
						resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-None-Match": inm})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "If-None-Match weak comparison", resp, 304)
						if resp.Status == 304 && len(resp.Body) != 0 {
							t.Errorf("If-None-Match %q (variant %d): 304 returned a %d-byte body", inm, i, len(resp.Body))
						}
					}
					for i, inm := range []string{nonmatch, nonmatch + ", " + nonmatch} {
						resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-None-Match": inm})
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, "If-None-Match nonmatching list", resp, 200) {
							continue
						}
						if string(resp.Body) != "etag me" {
							t.Errorf("If-None-Match %q (variant %d): body = %q, want normal representation", inm, i, resp.Body)
						}
					}
					return nil
				},
			},
			{
				ID: "1.31-put-if-none-match-star", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-31")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					existing := col + "/exists.txt"
					if err := putText(ctx, t, existing, "v1"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", existing, []byte("v2"), map[string]string{
						"Content-Type":  "text/plain",
						"If-None-Match": "*",
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "If-None-Match wildcard on existing PUT", resp, 412)
					strictExpectGETBody(ctx, t, existing, "v1", "If-None-Match wildcard rollback")
					fresh := col + "/fresh.txt"
					resp2, err := t.Fixtures.Request(ctx, "PUT", fresh, []byte("new"), map[string]string{
						"Content-Type":  "text/plain",
						"If-None-Match": "*",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp2.Status, 200, 201, 204)
					t.Fixtures.Track(fresh)
					return nil
				},
			},
			{
				ID: "1.32-put-if-match", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-32")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					originalETag, ok := strictExpectGETBody(ctx, t, obj, "v1", "If-Match original")
					if !ok {
						return nil
					}
					if originalETag == "" {
						t.Errorf("missing ETag, cannot test If-Match")
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("weak-must-not-write"), map[string]string{
						"Content-Type": "text/plain",
						"If-Match":     strictWeakETag(originalETag),
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "If-Match weak comparison", resp, 412)
					currentETag, _ := strictExpectGETBody(ctx, t, obj, "v1", "weak If-Match rollback")
					if currentETag != originalETag {
						t.Errorf("weak If-Match changed ETag from %q to %q", originalETag, currentETag)
					}
					if !strings.HasPrefix(originalETag, "W/") {
						resp, err = t.Fixtures.Request(ctx, "PUT", obj, []byte("v2"), map[string]string{
							"Content-Type": "text/plain",
							"If-Match":     `"stale-etag-0000", ` + originalETag,
						})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "If-Match strong list", resp, 200, 204)
						currentETag, _ = strictExpectGETBody(ctx, t, obj, "v2", "strong If-Match update")
					} else {
						t.Notef("server supplied only a weak ETag; no strong If-Match success is possible")
						currentETag = originalETag
					}
					resp, err = t.Fixtures.Request(ctx, "PUT", obj, []byte("stale-must-not-write"), map[string]string{
						"Content-Type": "text/plain",
						"If-Match":     `"stale-etag-0000"`,
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "If-Match stale tag", resp, 412)
					wantBody := "v2"
					if strings.HasPrefix(originalETag, "W/") {
						wantBody = "v1"
					}
					finalETag, _ := strictExpectGETBody(ctx, t, obj, wantBody, "stale If-Match rollback")
					if finalETag != currentETag {
						t.Errorf("stale If-Match changed ETag from %q to %q", currentETag, finalETag)
					}
					return nil
				},
			},
			{
				ID: "1.33-if-match-star-nonexistent-412", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-1-33")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", col+"/new.txt", []byte("x"), map[string]string{
						"Content-Type": "text/plain",
						"If-Match":     "*",
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "If-Match wildcard on missing resource", resp, 412)
					get, err := t.Fixtures.GET(ctx, col+"/new.txt")
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					return nil
				},
			},
			{
				ID: "1.34-put-prefer", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-34")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					baselinePath := col + "/baseline.txt"
					baseline, err := t.Fixtures.Request(ctx, "PUT", baselinePath, []byte("prefer test"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "PUT baseline", baseline, 200, 201, 204)
					t.Fixtures.Track(baselinePath)
					for i, prefer := range []string{"return=minimal", "return=representation"} {
						obj := col + "/f-" + strconv.Itoa(i) + ".txt"
						resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("prefer test"), map[string]string{
							"Content-Type": "text/plain",
							"Prefer":       prefer,
						})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "PUT "+prefer, resp, 200, 201, 204)
						t.Fixtures.Track(obj)
						stored, _, ok := strictGET(ctx, t, obj)
						if !ok {
							continue
						}
						applied := strictHeaderToken(resp.Headers, "Preference-Applied", prefer)
						honored := applied
						if prefer == "return=minimal" && len(baseline.Body) > 0 && len(resp.Body) == 0 {
							honored = true
						}
						if prefer == "return=representation" && len(baseline.Body) == 0 && len(resp.Body) > 0 {
							honored = true
						}
						if !honored {
							t.Notef("%s was ignored or not observable", prefer)
							continue
						}
						if !strictHeaderToken(resp.Headers, "Vary", "Prefer") && !strictHeaderToken(resp.Headers, "Vary", "*") {
							t.Errorf("%s was honored without Vary: Prefer or Vary: *", prefer)
						}
						if prefer == "return=minimal" && len(resp.Body) != 0 {
							t.Errorf("honored return=minimal returned a %d-byte representation", len(resp.Body))
						}
						if prefer == "return=representation" {
							if !bytes.Equal(resp.Body, stored) {
								t.Errorf("honored return=representation body %q does not match stored representation %q", resp.Body, stored)
							}
							if resp.Headers.Get("Content-Type") == "" {
								t.Errorf("honored return=representation omitted Content-Type")
							}
						}
					}
					obj := col + "/conflicting.txt"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("prefer test"), map[string]string{
						"Content-Type": "text/plain",
						"Prefer":       "return=minimal, return=representation, unknown-caldavtest-preference",
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "PUT conflicting preferences", resp, 200, 201, 204)
					t.Fixtures.Track(obj)
					minimal := strictHeaderToken(resp.Headers, "Preference-Applied", "return=minimal")
					representation := strictHeaderToken(resp.Headers, "Preference-Applied", "return=representation")
					if minimal && representation {
						t.Errorf("conflicting return preferences were both reported as applied")
					}
					if strictHeaderToken(resp.Headers, "Preference-Applied", "unknown-caldavtest-preference") {
						t.Errorf("unknown preference was reported as applied")
					}
					return nil
				},
			},
			{
				ID: "1.35-unknown-method-405", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					for i, m := range []string{"FOOBAR", "BREW"} {
						resp, err := t.Client.Do(ctx, client.Request{Method: m, Path: davRoot(t)})
						if err != nil {
							return err
						}
						if resp.Status != 405 && resp.Status != 501 {
							t.Errorf("method %s (variant %d): status: got %d, want 405 (or 501)", m, i, resp.Status)
						}
						if resp.Status == 405 {
							t.ExpectHeaderPresent(resp.Headers, "Allow")
						}
					}
					return nil
				},
			},
			{
				ID: "1.36-post-not-accepted-405", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-36")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "POST", obj, []byte("x"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 405, 403, 415)
					return nil
				},
			},
			{
				ID: "1.37-live-properties-after-put", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-37")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					content := "live props check"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte(content), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					t.Fixtures.Track(obj)
					putEtag := resp.Headers.Get("ETag")
					ms, _, err := t.Fixtures.Propfind(ctx, obj, "0", false,
						"<D:getcontenttype/>", "<D:getcontentlength/>", "<D:getetag/>", "<D:displayname/>", "<D:getlastmodified/>")
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil || r.Prop() == nil {
						t.Errorf("multistatus missing /%s", obj)
						return nil
					}
					p := r.Prop()
					if !strings.Contains(p.Getcontenttype, "text/plain") {
						t.Errorf("getcontenttype = %q, want text/plain", p.Getcontenttype)
					}
					if p.Getcontentlength != int64(len(content)) {
						t.Errorf("getcontentlength = %d, want %d", p.Getcontentlength, len(content))
					}
					if p.Getetag == "" {
						t.Errorf("getetag empty")
					} else if putEtag != "" && strings.TrimSpace(p.Getetag) != strings.TrimSpace(putEtag) {
						t.Errorf("getetag %q != PUT ETag %q", p.Getetag, putEtag)
					}
					return nil
				},
			},
			{
				ID: "1.38-get-if-modified-since", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-38")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "ims test"); err != nil {
						return err
					}
					head, err := t.Fixtures.Request(ctx, "GET", obj, nil, nil)
					if err != nil {
						return err
					}
					lmTime, ok := strictWebDAVLastModified(t, "GET before If-Modified-Since", head)
					if !ok {
						return nil
					}
					newer := lmTime.Add(time.Hour).UTC().Format(http.TimeFormat)
					older := lmTime.Add(-time.Hour).UTC().Format(http.TimeFormat)
					resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-Modified-Since": newer})
					if err != nil {
						return err
					}
					strictNoteStatus(t, "If-Modified-Since newer", resp)
					if resp.Status == 200 {
						t.Notef("SHOULD: false If-Modified-Since condition returned 200 instead of 304")
					} else if resp.Status != 304 {
						t.Errorf("If-Modified-Since newer: status %d, want 304 or 200 with a SHOULD note", resp.Status)
					}
					resp2, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-Modified-Since": older})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "If-Modified-Since older", resp2, 200)
					etag := head.Headers.Get("ETag")
					if etag != "" {
						resp2, err = t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-None-Match": etag, "If-Modified-Since": older})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "If-None-Match precedence over If-Modified-Since", resp2, 304)
						resp2, err = t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-None-Match": `"deadbeef-not-the-etag"`, "If-Modified-Since": newer})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "true If-None-Match ignores false If-Modified-Since", resp2, 200)
					}
					resp2, err = t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-Modified-Since": "not-an-http-date"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "invalid If-Modified-Since ignored", resp2, 200)
					return nil
				},
			},
			{
				ID: "1.39-put-if-unmodified-since-stale-412", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-39")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					head, err := t.Fixtures.Request(ctx, "GET", obj, nil, nil)
					if err != nil {
						return err
					}
					lmTime, ok := strictWebDAVLastModified(t, "GET before If-Unmodified-Since", head)
					if !ok {
						return nil
					}
					stale := lmTime.Add(-time.Hour).UTC().Format(http.TimeFormat)
					originalETag := head.Headers.Get("ETag")
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("v2-must-not-write"), map[string]string{
						"Content-Type":        "text/plain",
						"If-Unmodified-Since": stale,
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "false If-Unmodified-Since", resp, 412)
					currentETag, _ := strictExpectGETBody(ctx, t, obj, "v1", "If-Unmodified-Since rollback")
					if currentETag != originalETag {
						t.Errorf("false If-Unmodified-Since changed ETag from %q to %q", originalETag, currentETag)
					}
					resp, err = t.Fixtures.Request(ctx, "PUT", obj, []byte("if-match-precedence"), map[string]string{
						"Content-Type":        "text/plain",
						"If-Match":            "*",
						"If-Unmodified-Since": stale,
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "If-Match precedence over If-Unmodified-Since", resp, 200, 204)
					strictExpectGETBody(ctx, t, obj, "if-match-precedence", "If-Match precedence update")
					resp, err = t.Fixtures.Request(ctx, "PUT", obj, []byte("invalid-date-ignored"), map[string]string{
						"Content-Type":        "text/plain",
						"If-Unmodified-Since": "not-an-http-date",
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "invalid If-Unmodified-Since ignored", resp, 200, 204)
					strictExpectGETBody(ctx, t, obj, "invalid-date-ignored", "invalid If-Unmodified-Since update")
					resp, err = t.Fixtures.Request(ctx, "PUT", obj, []byte("ims-ignored-on-put"), map[string]string{
						"Content-Type":      "text/plain",
						"If-Modified-Since": lmTime.Add(time.Hour).UTC().Format(http.TimeFormat),
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "If-Modified-Since ignored on PUT", resp, 200, 204)
					strictExpectGETBody(ctx, t, obj, "ims-ignored-on-put", "If-Modified-Since on PUT update")
					return nil
				},
			},
			{
				ID: "1.42-get-on-collection", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davGenericCol(t, "col-1-42")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "GET", col, nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 403, 405)
					return nil
				},
			},
			{
				ID: "1.44-head-matches-get", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-44")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "head test"); err != nil {
						return err
					}
					get, err := t.Fixtures.Request(ctx, "GET", obj, nil, nil)
					if err != nil {
						return err
					}
					head, err := t.Fixtures.Request(ctx, "HEAD", obj, nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(head.Status, 200)
					if len(head.Body) != 0 {
						t.Errorf("HEAD returned body of %d bytes, want none", len(head.Body))
					}
					for _, h := range []string{"Content-Type", "Content-Length", "ETag", "Last-Modified"} {
						gv := get.Headers.Get(h)
						hv := head.Headers.Get(h)
						if gv != "" && hv == "" {
							t.Errorf("HEAD missing %s present on GET (%q)", h, gv)
						}
						if gv != "" && hv != "" && gv != hv {
							t.Errorf("HEAD %s = %q, GET = %q", h, hv, gv)
						}
					}
					return nil
				},
			},
			{
				ID: "1.45-copy-move-cross-origin", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-45")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/f.txt"
					if err := putText(ctx, t, src, "data"); err != nil {
						return err
					}
					for _, method := range []string{"COPY", "MOVE"} {
						resp, err := t.Fixtures.Request(ctx, method, src, nil, map[string]string{
							"Destination": "https://caldavtest.invalid-other-host.example/" + col + "/dst.txt",
						})
						if err != nil {
							return err
						}
						ok := strictNon2xx(t, method+" cross-origin Destination", resp)
						if !ok {
							t.Fixtures.Track(col + "/dst.txt")
						}
						strictExpectGETBody(ctx, t, src, "data", method+" cross-origin source preservation")
						localDst, err := t.Fixtures.GET(ctx, col+"/dst.txt")
						if err != nil {
							return err
						}
						if localDst.Status != 404 {
							t.Errorf("%s cross-origin request created a local destination with status %d", method, localDst.Status)
							t.Fixtures.Track(col + "/dst.txt")
						}
					}
					return nil
				},
			},
			{
				ID: "1.51-copy-move-no-destination", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-51")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/f.txt"
					if err := putText(ctx, t, src, "data"); err != nil {
						return err
					}
					for _, method := range []string{"COPY", "MOVE"} {
						resp, err := t.Fixtures.Request(ctx, method, src, nil, nil)
						if err != nil {
							return err
						}
						strictDestinationStatus(t, method+" without Destination", resp)
						strictExpectGETBody(ctx, t, src, "data", method+" without Destination source preservation")
						if err := strictExpectCollectionMembers(ctx, t, col, src); err != nil {
							return err
						}
					}
					return nil
				},
			},
			{
				ID: "1.52-copy-move-bad-destination", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-52")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/f.txt"
					if err := putText(ctx, t, src, "data"); err != nil {
						return err
					}
					probes := []struct {
						dst     string
						created []string
					}{
						{dst: "not-an-absolute-uri", created: []string{col + "/not-an-absolute-uri"}},
						{dst: "relative/path.txt", created: []string{col + "/relative", col + "/relative/path.txt"}},
						{dst: "/" + col + "/./escaped.txt", created: []string{col + "/escaped.txt"}},
					}
					for _, method := range []string{"COPY", "MOVE"} {
						for _, probe := range probes {
							resp, err := t.Fixtures.Request(ctx, method, src, nil, map[string]string{"Destination": probe.dst})
							if err != nil {
								return err
							}
							label := fmt.Sprintf("%s Destination %q", method, probe.dst)
							if resp.Status >= 200 && resp.Status < 300 {
								for _, path := range probe.created {
									t.Fixtures.Track(path)
								}
								t.Notef("%s returned HTTP %d; accepting an invalid Destination is inconclusive", label, resp.Status)
								t.Notef("SHOULD: %s returned HTTP %d instead of 400", label, resp.Status)
								return fmt.Errorf("server accepted invalid Destination %q: %w", probe.dst, fixtures.ErrUnsupported)
							}
							strictDestinationStatus(t, label, resp)
							strictExpectGETBody(ctx, t, src, "data", label+" source preservation")
							if err := strictExpectCollectionMembers(ctx, t, col, src); err != nil {
								return err
							}
						}
					}
					return nil
				},
			},
			{
				ID: "1.53-propfind-depth1-on-resource", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-53")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					ms, _, err := t.Fixtures.Propfind(ctx, obj, "1", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					if len(ms.Responses) != 1 {
						t.Errorf("PROPFIND Depth:1 on resource returned %d responses, want 1", len(ms.Responses))
					}
					t.ExpectHref(ms, "/"+obj)
					return nil
				},
			},
			{
				ID: "1.54-multistatus-content-type", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-54")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					if err := putText(ctx, t, col+"/f.txt", "data"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PROPFIND", col, propfindProps("<D:resourcetype/>"), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					ct := resp.Headers.Get("Content-Type")
					if !strings.Contains(ct, "xml") {
						t.Errorf("207 Content-Type = %q, want application/xml or text/xml", ct)
					}
					return nil
				},
			},
			{
				ID: "1.55-malformed-if-header-400", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-55")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					for i, ifHdr := range []string{
						`(<"unbalanced`,
						`<http://x/y> (<token>`,
						`garbage no tags at all`,
					} {
						before, etag, ok := strictGET(ctx, t, obj)
						if !ok {
							return nil
						}
						resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("malformed-must-not-write"), map[string]string{"Content-Type": "text/plain", "If": ifHdr})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "malformed If header", resp, 400)
						after, afterETag, ok := strictGET(ctx, t, obj)
						if ok && (!bytes.Equal(before, after) || etag != afterETag) {
							t.Errorf("malformed If variant %d changed the resource or ETag", i)
						}
					}
					for i, ifHdr := range []string{
						`(<urn:caldavtest:no-such-lock>)`,
						`(["deadbeef-not-the-etag"])`,
						`(<urn:caldavtest:no-such-lock>) (["deadbeef-not-the-etag"])`,
						`<` + t.Client.Root() + `/caldavtest-no-such-resource> (<urn:caldavtest:no-such-lock>)`,
					} {
						before, etag, ok := strictGET(ctx, t, obj)
						if !ok {
							return nil
						}
						resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("false-if-must-not-write"), map[string]string{"Content-Type": "text/plain", "If": ifHdr})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "false If list", resp, 412)
						after, afterETag, ok := strictGET(ctx, t, obj)
						if ok && (!bytes.Equal(before, after) || etag != afterETag) {
							t.Errorf("false If variant %d changed the resource or ETag", i)
						}
					}
					return nil
				},
			},
			{
				ID: "1.56-error-xml-body", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-56")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "v1"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("v2"), map[string]string{
						"Content-Type": "text/plain",
						"If-Match":     `"no-such-etag"`,
					})
					if err != nil {
						return err
					}
					if resp.Status != 412 {
						t.Errorf("status: got %d, want 412", resp.Status)
						return nil
					}
					// RFC 9110 does not require an error body for 412; if
					// one is present it should be an XML DAV:error document.
					trimmed := strings.TrimSpace(string(resp.Body))
					if trimmed != "" && !strings.HasPrefix(trimmed, "<") {
						t.Errorf("412 body is not XML: %q", truncate(trimmed, 120))
					}
					return nil
				},
			},
			{
				ID: "1.57-allow-methods-work", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-57")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					root := t.Client.Root() + "/"
					probes := []struct {
						method, path string
						body         []byte
						headers      map[string]string
					}{
						{"GET", obj, nil, nil},
						{"HEAD", obj, nil, nil},
						{"PROPFIND", obj, propfindProps("<D:resourcetype/>"), map[string]string{"Depth": "0"}},
						{"PROPPATCH", obj, dav.PropPatchSetBody(`<X:p xmlns:X="urn:caldavtest:t">v</X:p>`), nil},
						{"PUT", col + "/f2.txt", []byte("x"), map[string]string{"Content-Type": "text/plain"}},
						{"DELETE", col + "/f2.txt", nil, nil},
						{"MKCOL", col + "/sub", nil, nil},
						{"COPY", obj, nil, map[string]string{"Destination": root + col + "/copy.txt"}},
						{"MOVE", col + "/copy.txt", nil, map[string]string{"Destination": root + col + "/moved.txt"}},
						{"LOCK", col + "/moved.txt", dav.LockBody("caldavtest", 60), map[string]string{"Timeout": "Second-60"}},
						{"REPORT", col, propfindProps("<D:resourcetype/>"), nil},
					}
					if t.Feats.Allow["OPTIONS"] {
						resp, err := t.Client.Do(ctx, client.Request{Method: "OPTIONS", Path: davRoot(t)})
						if err != nil {
							return err
						}
						if resp.Status == 501 || resp.Status == 405 {
							t.Errorf("advertised method OPTIONS returned %d", resp.Status)
						}
					}
					for _, p := range probes {
						if !t.Feats.Allow[p.method] {
							continue
						}
						resp, err := t.Fixtures.Request(ctx, p.method, p.path, p.body, p.headers)
						if err != nil {
							return err
						}
						if resp.Status == 501 || resp.Status == 405 {
							t.Errorf("advertised method %s returned %d", p.method, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "1.46-patch-xml", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-46")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					opt, err := t.Fixtures.Options(ctx, obj)
					if err != nil {
						return err
					}
					formats, err := advertisedPatchMediaTypes(opt.Headers)
					if err != nil {
						t.Errorf("invalid Accept-Patch header: %v", err)
						return nil
					}
					xmlFormat, xmlAdvertised := xmlPatchMediaType(formats)
					if !xmlAdvertised {
						if strictHeaderToken(opt.Headers, "Allow", "PATCH") {
							t.Notef("SHOULD: PATCH-capable resource omitted Accept-Patch on OPTIONS")
						}
						return fmt.Errorf("server does not advertise an XML patch format in Accept-Patch: %w", fixtures.ErrUnsupported)
					}
					patch := []byte(`<?xml version="1.0"?><D:patch xmlns:D="DAV:" xmlns:X="urn:caldavtest:t"><D:set><D:prop><X:color>red</X:color></D:prop></D:set></D:patch>`)
					resp, err := t.Fixtures.Request(ctx, "PATCH", obj, patch, map[string]string{"Content-Type": xmlFormat.value})
					if err != nil {
						return err
					}
					switch resp.Status {
					case 400, 403, 405, 415, 422, 501:
						return fmt.Errorf("implementation-specific DAV:patch profile returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
					}
					strictExpectStatus(t, "PATCH advertised XML format", resp, 200, 204, 207)
					if resp.Status == 207 {
						ms := t.ExpectMultistatus(resp)
						r := strictResponse(t, ms, obj, "PATCH property result")
						strictExpectPropstat(t, "PATCH color result", r, "urn:caldavtest:t", "color", 200)
					}
					ms, _, err := t.Fixtures.Propfind(ctx, obj, "0", false, `<X:color xmlns:X="urn:caldavtest:t"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "red") {
						t.Errorf("PATCH did not set property to red")
					}
					return nil
				},
			},
			{
				ID: "1.47-patch-unsupported-content-type", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-47")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					before, etag, ok := strictGET(ctx, t, obj)
					if !ok {
						return nil
					}
					opt, err := t.Fixtures.Options(ctx, obj)
					if err != nil {
						return err
					}
					formats, err := advertisedPatchMediaTypes(opt.Headers)
					if err != nil {
						t.Errorf("invalid Accept-Patch header: %v", err)
						return nil
					}
					if len(formats) == 0 {
						if strictHeaderToken(opt.Headers, "Allow", "PATCH") {
							t.Notef("SHOULD: PATCH-capable resource omitted Accept-Patch on OPTIONS")
						}
						return fmt.Errorf("no patch format is advertised, so an unsupported media type cannot be selected: %w", fixtures.ErrUnsupported)
					}
					contentType := "application/x-caldavtest-unsupported"
					for {
						collision := false
						for _, format := range formats {
							if format.kind == contentType {
								collision = true
								break
							}
						}
						if !collision {
							break
						}
						contentType += "x"
					}
					resp, err := t.Fixtures.Request(ctx, "PATCH", obj, []byte("x=1"), map[string]string{"Content-Type": contentType})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						strictNoteStatus(t, "PATCH probe media type accepted", resp)
						return fmt.Errorf("server accepted the unadvertised probe media type, so the unsupported-format fixture is inconclusive: %w", fixtures.ErrUnsupported)
					}
					if resp.Status == 405 || resp.Status == 501 {
						t.Errorf("PATCH returned %d despite Accept-Patch advertising support on this resource", resp.Status)
					} else {
						strictNon2xx(t, "PATCH unsupported media type", resp)
					}
					if resp.Status == 415 && resp.Headers.Get("Accept-Patch") == "" {
						t.Notef("SHOULD: 415 PATCH response omitted Accept-Patch")
					}
					after, afterETag, ok := strictGET(ctx, t, obj)
					if ok && (!bytes.Equal(before, after) || etag != afterETag) {
						t.Errorf("unsupported PATCH changed the resource or its ETag")
					}
					return nil
				},
			},
			{
				ID: "1.48-patch-malformed-xml", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-48")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					opt, err := t.Fixtures.Options(ctx, obj)
					if err != nil {
						return err
					}
					formats, err := advertisedPatchMediaTypes(opt.Headers)
					if err != nil {
						t.Errorf("invalid Accept-Patch header: %v", err)
						return nil
					}
					xmlFormat, xmlAdvertised := xmlPatchMediaType(formats)
					if !xmlAdvertised {
						return fmt.Errorf("server does not advertise an XML patch format in Accept-Patch: %w", fixtures.ErrUnsupported)
					}
					for i, body := range [][]byte{
						[]byte("not xml"),
						[]byte(`<D:patch xmlns:D="DAV:"><D:set><D:prop><X:p xmlns:X="urn:t">v</D:p></D:set></D:patch>`),
					} {
						before, etag, ok := strictGET(ctx, t, obj)
						if !ok {
							return nil
						}
						resp, err := t.Fixtures.Request(ctx, "PATCH", obj, body, map[string]string{"Content-Type": xmlFormat.value})
						if err != nil {
							return err
						}
						strictNon2xx(t, "malformed PATCH", resp)
						if resp.Status != 400 {
							t.Notef("SHOULD: malformed PATCH variant %d returned HTTP %d instead of 400", i, resp.Status)
						}
						after, afterETag, ok := strictGET(ctx, t, obj)
						if ok && (!bytes.Equal(before, after) || etag != afterETag) {
							t.Errorf("malformed PATCH variant %d changed the resource or ETag", i)
						}
					}
					return nil
				},
			},
			{
				ID: "1.49-move-collection-tree", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					src := davCol(t, "col-1-49-src")
					if err := t.Fixtures.MKCOL(ctx, src); err != nil {
						return err
					}
					if err := putText(ctx, t, src+"/a.txt", "a"); err != nil {
						return err
					}
					if err := t.Fixtures.MKCOL(ctx, src+"/sub"); err != nil {
						return err
					}
					if err := putText(ctx, t, src+"/sub/b.txt", "b"); err != nil {
						return err
					}
					if !strictSetDeadProperty(ctx, t, src+"/sub/b.txt", "color", "blue") {
						return nil
					}
					dst := davCol(t, "col-1-49-dst")
					resp, err := t.Fixtures.Request(ctx, "MOVE", src, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dst,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 201, 204)
					t.Fixtures.Track(dst)
					srcGet, err := t.Fixtures.GET(ctx, src+"/sub/b.txt")
					if err != nil {
						return err
					}
					t.ExpectStatus(srcGet.Status, 404)
					dstGet, err := t.Fixtures.GET(ctx, dst+"/sub/b.txt")
					if err != nil {
						return err
					}
					t.ExpectStatus(dstGet.Status, 200)
					ms, _, err := t.Fixtures.Propfind(ctx, dst+"/sub/b.txt", "0", false, `<X:color xmlns:X="urn:caldavtest:test"/>`)
					if err != nil {
						return err
					}
					r := strictResponse(t, ms, dst+"/sub/b.txt", "collection MOVE dead property")
					color := strictPropstat(r, testNamespace, "color", 200)
					if color == nil || !strings.Contains(color.Prop.InnerXML, "blue") {
						t.Errorf("collection MOVE did not preserve a descendant dead property")
					}
					return nil
				},
			},
			{
				ID: "1.29-delete-locked-423", Group: "webdav-core", Kind: harness.Negative,
				RequiresFunc: func(f *discovery.Features) bool { return f.Allow["LOCK"] },
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-29")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "locked"); err != nil {
						return err
					}
					lockResp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("caldavtest", 120), nil)
					if err != nil {
						return err
					}
					if lockResp.Status != 200 && lockResp.Status != 201 {
						t.Errorf("LOCK status %d, want 200/201", lockResp.Status)
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "DELETE", obj, nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 423)
					return nil
				},
			},
			{
				ID: "1.40-supportedlock-lockdiscovery", Group: "webdav-core", Kind: harness.Positive,
				RequiresFunc: func(f *discovery.Features) bool { return f.Allow["LOCK"] },
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-40")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "locked"); err != nil {
						return err
					}
					lockResp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("caldavtest", 120), nil)
					if err != nil {
						return err
					}
					token, ok := strictCheckLock(t, "LOCK discovery creation", lockResp, "exclusive", "caldavtest", "", "infinity", true)
					if !ok {
						return nil
					}
					body := propfindProps("<D:supportedlock/>", "<D:lockdiscovery/>")
					resp, err := t.Fixtures.Request(ctx, "PROPFIND", obj, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					ms := t.ExpectMultistatus(resp)
					if ms == nil {
						return nil
					}
					r := strictResponse(t, ms, obj, "LOCK property discovery")
					strictExpectPropstat(t, "supportedlock property", r, davNamespace, "supportedlock", 200)
					strictExpectPropstat(t, "lockdiscovery property", r, davNamespace, "lockdiscovery", 200)
					if !strings.Contains(string(resp.Body), token) {
						t.Errorf("lockdiscovery does not contain the granted lock token")
					}
					return nil
				},
			},
			{
				ID: "1.58-copy-move-duplicate-destination", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-58")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/f.txt"
					if err := putText(ctx, t, src, "data"); err != nil {
						return err
					}
					dst1 := col + "/dst1.txt"
					dst2 := col + "/dst2.txt"
					for _, method := range []string{"COPY", "MOVE"} {
						resp, err := t.Client.Do(ctx, client.Request{
							Method: method,
							Path:   "/" + src,
							HeaderAdds: []string{
								"Destination: " + t.Client.Root() + "/" + dst1,
								"Destination: " + t.Client.Root() + "/" + dst2,
							},
						})
						if err != nil {
							return err
						}
						label := method + " duplicate Destination"
						if resp.Status >= 200 && resp.Status < 300 {
							t.Fixtures.Track(dst1)
							t.Fixtures.Track(dst2)
							t.Notef("%s returned HTTP %d; accepting duplicate Destination headers is inconclusive", label, resp.Status)
							t.Notef("SHOULD: %s returned HTTP %d instead of 400", label, resp.Status)
							return fmt.Errorf("server accepted duplicate Destination headers: %w", fixtures.ErrUnsupported)
						}
						strictDestinationStatus(t, label, resp)
						strictExpectGETBody(ctx, t, src, "data", label+" source preservation")
						for _, dst := range []string{dst1, dst2} {
							get, err := t.Fixtures.GET(ctx, dst)
							if err != nil {
								return err
							}
							strictExpectStatus(t, label+" destination preservation", get, 404)
						}
						if err := strictExpectCollectionMembers(ctx, t, col, src); err != nil {
							return err
						}
					}
					return nil
				},
			},
			{
				ID: "1.59-copy-move-absolute-path-destination", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-59")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					return runCopyMoveDestination(ctx, t, col, copyMoveDestinationProbe{name: "absolute-path"})
				},
			},
			{
				ID: "1.60-copy-move-query-destination", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-60")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					return runCopyMoveDestination(ctx, t, col, copyMoveDestinationProbe{name: "absolute-path-query", query: "?caldavtest=destination"})
				},
			},
			{
				ID: "1.50-patch-locked-423", Group: "webdav-core", Kind: harness.Negative,
				RequiresFunc: func(f *discovery.Features) bool { return f.Allow["LOCK"] },
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-50")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "locked"); err != nil {
						return err
					}
					opt, err := t.Fixtures.Options(ctx, obj)
					if err != nil {
						return err
					}
					formats, err := advertisedPatchMediaTypes(opt.Headers)
					if err != nil {
						t.Errorf("invalid Accept-Patch header: %v", err)
						return nil
					}
					xmlFormat, xmlAdvertised := xmlPatchMediaType(formats)
					if !xmlAdvertised {
						return fmt.Errorf("server does not advertise an XML patch format in Accept-Patch: %w", fixtures.ErrUnsupported)
					}
					lockResp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("caldavtest", 120), nil)
					if err != nil {
						return err
					}
					token, locked := strictCheckLock(t, "LOCK before PATCH", lockResp, "exclusive", "caldavtest", "", "infinity", true)
					if !locked {
						return nil
					}
					defer func() {
						unlock, unlockErr := t.Fixtures.Request(ctx, "UNLOCK", obj, nil, map[string]string{"Lock-Token": "<" + token + ">"})
						if unlockErr != nil {
							t.Errorf("UNLOCK after PATCH: %v", unlockErr)
							return
						}
						strictExpectStatus(t, "UNLOCK after PATCH", unlock, 204)
					}()
					patch := []byte(`<?xml version="1.0"?><D:patch xmlns:D="DAV:" xmlns:X="urn:caldavtest:t"><D:set><D:prop><X:color>red</X:color></D:prop></D:set></D:patch>`)
					resp, err := t.Fixtures.Request(ctx, "PATCH", obj, patch, map[string]string{"Content-Type": xmlFormat.value})
					if err != nil {
						return err
					}
					var profileErr error
					switch resp.Status {
					case 400, 415, 422:
						profileErr = fmt.Errorf("implementation-specific DAV:patch profile returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
					case 405, 501:
						t.Errorf("PATCH returned %d despite Accept-Patch advertising support on this resource", resp.Status)
					default:
						strictExpectStatus(t, "PATCH on locked resource", resp, 423)
					}
					strictExpectGETBody(ctx, t, obj, "locked", "PATCH on locked resource preservation")
					return profileErr
				},
			},
			{
				ID: "1.41-lock-deadlock-cycle", Group: "webdav-core", Kind: harness.Negative,
				RequiresFunc: func(f *discovery.Features) bool { return f.Allow["LOCK"] },
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-41")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					a := col + "/a.txt"
					b := col + "/b.txt"
					if err := putText(ctx, t, a, "a"); err != nil {
						return err
					}
					if err := putText(ctx, t, b, "b"); err != nil {
						return err
					}
					shortCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
					defer cancel()
					lockA, err := t.Fixtures.Request(shortCtx, "LOCK", a, dav.LockBody("caldavtest", 120), nil)
					if err != nil {
						return err
					}
					if lockA.Status != 200 && lockA.Status != 201 {
						t.Errorf("LOCK A status %d, want 200/201", lockA.Status)
						return nil
					}
					token := lockToken(lockA.Body)
					if token == "" {
						t.Errorf("no lock token in LOCK response")
						return nil
					}
					resp, err := t.Fixtures.Request(shortCtx, "LOCK", b, dav.LockBody("caldavtest", 120), map[string]string{
						"If": "<" + t.Client.Root() + "/" + a + "> (<" + token + ">)",
					})
					if err != nil {
						if errors.Is(err, context.DeadlineExceeded) {
							t.Errorf("LOCK B while holding A hung (deadlock not detected)")
							return nil
						}
						return err
					}
					if resp.Status != 200 && resp.Status != 201 && resp.Status != 403 && resp.Status != 423 && resp.Status != 507 {
						t.Errorf("LOCK B holding A: status %d, want 2xx/403/423/507", resp.Status)
					}
					return nil
				},
			},
			{
				ID: "1.43-put-exceeds-quota", Group: "webdav-core", Kind: harness.Negative,
				Requires: []string{"quota"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasQuota },
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-43")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					return strictQuotaExhaustion(ctx, t, col, col+"/big.bin")
				},
			},
			{
				ID: strictLivePropertyCopyMoveCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictLivePropertyCopyMove,
			},
			{
				ID: strictHeaderCopyMoveCaseID, Group: "webdav-core", Kind: harness.Negative,
				Run: runStrictHeaderCopyMove,
			},
			{
				ID: strictPreferencesCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictPreferences,
			},
			{
				ID: strictReturnPreferencesCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictReturnPreferences,
			},
			{
				ID: strictPatchFormatsCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictPatchFormats,
			},
			{
				ID: strictPatchAtomicCaseID, Group: "webdav-core", Kind: harness.Negative,
				Run: runStrictPatchAtomic,
			},
			{
				ID: strictExtendedMKCOLCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictExtendedMKCOL,
			},
			{
				ID: strictExtendedMKCOLInvalidCaseID, Group: "webdav-core", Kind: harness.Negative,
				Run: runStrictExtendedMKCOLInvalid,
			},
			{
				ID: strictExtendedMKCOLFailureCaseID, Group: "webdav-core", Kind: harness.Negative,
				Run: runStrictExtendedMKCOLFailure,
			},
			{
				ID: strictClass2LockCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictClass2Lock,
			},
			{
				ID: strictUnmappedLockCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictUnmappedLock,
			},
			{
				ID: strictCollectionLockCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictCollectionLock,
			},
			{
				ID: strictIfListCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictIfList,
			},
			{
				ID: strictXMLExtensionCaseID, Group: "webdav-core", Kind: harness.Positive,
				Run: runStrictXMLExtension,
			},
			{
				ID: strictDescendantCopyMoveCaseID, Group: "webdav-core", Kind: harness.Negative,
				Run: runStrictDescendantCopyMove,
			},
		},
	})
}

type patchMediaType struct {
	value string
	kind  string
}

func advertisedPatchMediaTypes(h http.Header) ([]patchMediaType, error) {
	var formats []patchMediaType
	add := func(part string) error {
		part = strings.TrimSpace(part)
		kind, _, err := mime.ParseMediaType(part)
		if err != nil {
			return err
		}
		formats = append(formats, patchMediaType{value: part, kind: strings.ToLower(kind)})
		return nil
	}
	for _, header := range h.Values("Accept-Patch") {
		start := 0
		quoted := false
		escaped := false
		for i := 0; i <= len(header); i++ {
			if i == len(header) {
				if quoted || escaped {
					return nil, fmt.Errorf("unterminated quoted Accept-Patch parameter")
				}
				if err := add(header[start:]); err != nil {
					return nil, err
				}
				break
			}
			c := header[i]
			if escaped {
				escaped = false
				continue
			}
			if quoted && c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				quoted = !quoted
				continue
			}
			if c == ',' && !quoted {
				if err := add(header[start:i]); err != nil {
					return nil, err
				}
				start = i + 1
			}
		}
	}
	return formats, nil
}

func xmlPatchMediaType(formats []patchMediaType) (patchMediaType, bool) {
	for _, format := range formats {
		if format.kind == "application/xml" || format.kind == "text/xml" || strings.HasSuffix(format.kind, "+xml") {
			return format, true
		}
	}
	return patchMediaType{}, false
}

func lockToken(body []byte) string {
	return dav.LockToken(body)
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
