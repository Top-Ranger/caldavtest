package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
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

func davCol(t *harness.T, name string) string {
	if t.Feats.PlainHome == "" {
		panic(fmt.Errorf("no plain WebDAV storage area found (set -files-home): %w", fixtures.ErrUnsupported))
	}
	return strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.PlainHome, name), "/")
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
					dead := `<X:color xmlns:X="urn:caldavtest:test">blue</X:color>`
					resp, err := t.Fixtures.Request(ctx, "PROPPATCH", obj, dav.PropPatchSetBody(dead), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					getBody := propfindProps(`<X:color xmlns:X="urn:caldavtest:test"/>`)
					resp, err = t.Fixtures.Request(ctx, "PROPFIND", obj, getBody, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					ms := t.ExpectMultistatus(resp)
					if ms != nil {
						r := ms.FindHrefSuffix("/" + obj)
						if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "blue") {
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
					resp, err := t.Fixtures.Request(ctx, "PROPPATCH", obj, dav.PropPatchSetBody("<D:getcontentlength>999</D:getcontentlength>"), nil)
					if err != nil {
						return err
					}
					if resp.Status == 207 {
						ms, perr := dav.ParseMultistatus(resp.Body)
						if perr != nil {
							t.Errorf("207 body not multistatus: %v", perr)
							return nil
						}
						ok := false
						for _, r := range ms.Responses {
							for _, ps := range r.Propstats {
								if strings.Contains(ps.Status, "403") || strings.Contains(ps.Status, "409") {
									ok = true
								}
							}
						}
						if !ok {
							t.Errorf("207 without 403/409 propstat for protected property")
						}
					} else if resp.Status != 403 && resp.Status != 409 {
						t.Errorf("status: got %d, want 207-with-403/409-propstat or 403/409", resp.Status)
					}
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
					col := davCol(t, "col-1-6")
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
					col := davCol(t, "col-1-7")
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
					col := davCol(t, "col-1-8")
					body := []byte(`<?xml version="1.0"?><mkcol xmlns="DAV:"><set><prop><displayname>ext-mkcol</displayname></prop></set></mkcol>`)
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
					col := davCol(t, "col-1-9")
					body := []byte(`<?xml version="1.0"?><mkcol xmlns="DAV:"><set><prop><displayname>ext-mkcol-1-9</displayname></prop></set></mkcol>`)
					resp, err := t.Fixtures.Request(ctx, "MKCOL", col, body, nil)
					if err != nil {
						return err
					}
					if err := mkcolRefused(resp.Status); err != nil {
						return err
					}
					if resp.Status == 415 {
						return nil
					}
					t.ExpectStatus(resp.Status, 201)
					t.Fixtures.Track(col)
					ms, _, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:displayname/>")
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + col)
					if r == nil || r.Prop() == nil || strings.TrimSpace(r.Prop().Displayname) != "ext-mkcol-1-9" {
						t.Errorf("displayname not set by extended MKCOL")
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
					base := davCol(t, "col-1-13")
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
					col := davCol(t, "col-1-14")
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
					resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"Range": "bytes=2-5"})
					if err != nil {
						return err
					}
					if resp.Status != 206 && resp.Status != 200 {
						t.Errorf("status: got %d, want 206 (or 200 if ranges unsupported)", resp.Status)
						return nil
					}
					if resp.Status == 206 {
						if string(resp.Body) != content[2:6] {
							t.Errorf("range body = %q, want %q", resp.Body, content[2:6])
						}
						cr := resp.Headers.Get("Content-Range")
						if !strings.Contains(cr, "bytes 2-5/16") {
							t.Errorf("Content-Range = %q, want it to contain %q", cr, "bytes 2-5/16")
						}
					}
					return nil
				},
			},
			{
				ID: "1.16-get-range-unsatisfiable-416", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-16")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "0123456789abcdef"); err != nil {
						return err
					}
					for i, rng := range []string{"bytes=100-200", "bytes=16-"} {
						resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"Range": rng})
						if err != nil {
							return err
						}
						if resp.Status != 416 && resp.Status != 200 {
							t.Errorf("range %q (variant %d): status: got %d, want 416 (or 200 if ranges unsupported)", rng, i, resp.Status)
						}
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
					if err := t.Fixtures.MKCOL(ctx, src+"/sub"); err != nil {
						return err
					}
					if err := putText(ctx, t, src+"/sub/b.txt", "bbb"); err != nil {
						return err
					}
					dst := davCol(t, "col-1-18-dst")
					resp, err := t.Fixtures.Request(ctx, "COPY", src, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dst,
						"Depth":       "infinity",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 201, 204)
					t.Fixtures.Track(dst)
					// RFC 4918 §9.1: Depth:1 lists only the collection and its
					// direct children, so sub/b.txt needs a second Depth:1 query.
					ms, _, err := t.Fixtures.Propfind(ctx, dst, "1", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					if ms.FindHrefSuffix("/"+dst+"/a.txt") == nil {
						t.Errorf("multistatus missing href %q", "/"+dst+"/a.txt")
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
				ID: "1.19-copy-collection-depth0", Group: "webdav-core", Kind: harness.Negative,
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
					return nil
				},
			},
			{
				ID: "1.25-move-collection-into-own-child", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-25")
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
					col := davCol(t, "col-1-28")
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
					for i, inm := range []string{etag, weak, "*"} {
						resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-None-Match": inm})
						if err != nil {
							return err
						}
						if inm == "*" {
							continue
						}
						if resp.Status != 304 {
							t.Errorf("If-None-Match %q (variant %d): status: got %d, want 304", inm, i, resp.Status)
						}
					}
					resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-None-Match": `"deadbeef-not-the-etag"`})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					return nil
				},
			},
			{
				ID: "1.31-put-if-none-match-star", Group: "webdav-core", Kind: harness.Positive,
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
					t.ExpectStatus(resp.Status, 412)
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
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					etag := get.Headers.Get("ETag")
					if etag == "" {
						t.Errorf("missing ETag, cannot test If-Match")
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("v2"), map[string]string{
						"Content-Type": "text/plain",
						"If-Match":     etag,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					resp2, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("v3"), map[string]string{
						"Content-Type": "text/plain",
						"If-Match":     `"stale-etag-0000"`,
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp2.Status, 412)
					return nil
				},
			},
			{
				ID: "1.33-if-match-star-nonexistent-412", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-33")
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
					t.ExpectStatus(resp.Status, 412)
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
					for i, prefer := range []string{"return=minimal", "return=representation"} {
						obj := col + "/f-" + strconv.Itoa(i) + ".txt"
						resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("prefer test"), map[string]string{
							"Content-Type": "text/plain",
							"Prefer":       prefer,
						})
						if err != nil {
							return err
						}
						if resp.Status < 200 || resp.Status >= 300 {
							t.Errorf("Prefer %s (variant %d): status: got %d, want 2xx", prefer, i, resp.Status)
						}
						t.Fixtures.Track(obj)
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
					if resp.Status >= 500 {
						t.Errorf("POST to a plain resource caused status %d", resp.Status)
					}
					if resp.Status == 405 {
						t.ExpectHeaderPresent(resp.Headers, "Allow")
					}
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
					lm := head.Headers.Get("Last-Modified")
					if lm == "" {
						t.Errorf("GET response missing Last-Modified")
						return nil
					}
					lmTime, err := http.ParseTime(lm)
					if err != nil {
						t.Errorf("Last-Modified %q unparseable: %v", lm, err)
						return nil
					}
					newer := lmTime.Add(time.Hour).UTC().Format(http.TimeFormat)
					older := lmTime.Add(-time.Hour).UTC().Format(http.TimeFormat)
					resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-Modified-Since": newer})
					if err != nil {
						return err
					}
					if resp.Status != 304 && resp.Status != 200 {
						t.Errorf("If-Modified-Since newer: status %d, want 304 (or 200 if unsupported)", resp.Status)
					}
					if resp.Status == 304 {
						resp2, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If-Modified-Since": older})
						if err != nil {
							return err
						}
						t.ExpectStatus(resp2.Status, 200)
					}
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
					lm := head.Headers.Get("Last-Modified")
					lmTime, terr := http.ParseTime(lm)
					if terr != nil || lm == "" {
						t.Errorf("Last-Modified missing/unparseable: %q", lm)
						return nil
					}
					stale := lmTime.Add(-time.Hour).UTC().Format(http.TimeFormat)
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("v2"), map[string]string{
						"Content-Type":        "text/plain",
						"If-Unmodified-Since": stale,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 412, 400)
					return nil
				},
			},
			{
				ID: "1.42-get-on-collection", Group: "webdav-core", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-42")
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
				ID: "1.45-copy-move-cross-host-502", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-45")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/f.txt"
					if err := putText(ctx, t, src, "data"); err != nil {
						return err
					}
					for i, method := range []string{"COPY", "MOVE"} {
						resp, err := t.Fixtures.Request(ctx, method, src, nil, map[string]string{
							"Destination": "https://caldavtest.invalid-other-host.example/" + col + "/dst.txt",
						})
						if err != nil {
							return err
						}
						if resp.Status != 502 && resp.Status != 400 && resp.Status != 403 {
							t.Errorf("%s cross-host (variant %d): status: got %d, want 502 (or 400/403 rejection)", method, i, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "1.51-copy-move-no-destination-400", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-51")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/f.txt"
					if err := putText(ctx, t, src, "data"); err != nil {
						return err
					}
					for i, method := range []string{"COPY", "MOVE"} {
						resp, err := t.Fixtures.Request(ctx, method, src, nil, nil)
						if err != nil {
							return err
						}
						if resp.Status != 400 {
							t.Errorf("%s without Destination (variant %d): status: got %d, want 400", method, i, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "1.52-copy-move-bad-destination-400", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-52")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/f.txt"
					if err := putText(ctx, t, src, "data"); err != nil {
						return err
					}
					for i, dst := range []string{"not-an-absolute-uri", "relative/path.txt", "http://exa mple.com/x"} {
						resp, err := t.Fixtures.Request(ctx, "COPY", src, nil, map[string]string{"Destination": dst})
						if err != nil {
							return err
						}
						if resp.Status != 400 && resp.Status != 502 {
							t.Errorf("Destination %q (variant %d): status: got %d, want 400 (or 502)", dst, i, resp.Status)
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
						resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"If": ifHdr})
						if err != nil {
							return err
						}
						if resp.Status != 400 && resp.Status != 200 {
							t.Errorf("If %q (variant %d): status: got %d, want 400 (or 200 if ignored)", ifHdr, i, resp.Status)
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
					if opt, err := t.Fixtures.Options(ctx, obj); err != nil {
						return err
					} else if !strings.Contains(strings.ToLower(opt.Headers.Get("Accept-Patch")), "xml") {
						return fmt.Errorf("server does not advertise an XML patch format in Accept-Patch: %w", fixtures.ErrUnsupported)
					}
					patch := []byte(`<?xml version="1.0"?><D:patch xmlns:D="DAV:" xmlns:X="urn:caldavtest:t"><D:set><D:prop><X:color>red</X:color></D:prop></D:set></D:patch>`)
					resp, err := t.Fixtures.Request(ctx, "PATCH", obj, patch, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status == 405 || resp.Status == 501 {
						return nil
					}
					t.ExpectStatus(resp.Status, 207)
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
				ID: "1.47-patch-unsupported-content-type-415", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-47")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PATCH", obj, []byte("x=1"), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
					if err != nil {
						return err
					}
					if resp.Status == 405 || resp.Status == 501 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 415, 400)
					return nil
				},
			},
			{
				ID: "1.48-patch-malformed-xml-400", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-48")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					obj := col + "/f.txt"
					if err := putText(ctx, t, obj, "data"); err != nil {
						return err
					}
					if opt, err := t.Fixtures.Options(ctx, obj); err != nil {
						return err
					} else if !strings.Contains(strings.ToLower(opt.Headers.Get("Accept-Patch")), "xml") {
						return fmt.Errorf("server does not advertise an XML patch format in Accept-Patch: %w", fixtures.ErrUnsupported)
					}
					for i, body := range [][]byte{
						[]byte("not xml"),
						[]byte(`<D:patch xmlns:D="DAV:"><D:set><D:prop><X:p xmlns:X="urn:t">v</D:p></D:set></D:patch>`),
					} {
						resp, err := t.Fixtures.Request(ctx, "PATCH", obj, body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
						if err != nil {
							return err
						}
						if resp.Status == 405 || resp.Status == 501 {
							return nil
						}
						if resp.Status != 400 {
							t.Errorf("variant %d: status: got %d, want 400", i, resp.Status)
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
					dst := davCol(t, "col-1-49-dst")
					resp, err := t.Fixtures.Request(ctx, "MOVE", src, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dst,
						"Depth":       "infinity",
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
					if lockResp.Status != 200 && lockResp.Status != 201 {
						t.Errorf("LOCK status %d, want 200/201", lockResp.Status)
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
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil {
						t.Errorf("multistatus missing /%s", obj)
						return nil
					}
					if !strings.Contains(r.Prop().InnerXML, "lockdiscovery") {
						t.Errorf("lockdiscovery missing from 207 response")
					}
					return nil
				},
			},
			{
				ID: "1.58-copy-move-duplicate-destination-400", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-58")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					src := col + "/f.txt"
					if err := putText(ctx, t, src, "data"); err != nil {
						return err
					}
					for i, method := range []string{"COPY", "MOVE"} {
						resp, err := t.Client.Do(ctx, client.Request{
							Method: method,
							Path:   "/" + src,
							HeaderAdds: []string{
								"Destination: " + t.Client.Root() + "/" + col + "/dst1.txt",
								"Destination: " + t.Client.Root() + "/" + col + "/dst2.txt",
							},
						})
						if err != nil {
							return err
						}
						if resp.Status != 400 {
							t.Errorf("%s duplicate Destination (variant %d): status: got %d, want 400", method, i, resp.Status)
						}
					}
					return nil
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
					lockResp, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("caldavtest", 120), nil)
					if err != nil {
						return err
					}
					if lockResp.Status != 200 && lockResp.Status != 201 {
						t.Errorf("LOCK status %d, want 200/201", lockResp.Status)
						return nil
					}
					patch := []byte(`<?xml version="1.0"?><D:patch xmlns:D="DAV:" xmlns:X="urn:caldavtest:t"><D:set><D:prop><X:color>red</X:color></D:prop></D:set></D:patch>`)
					resp, err := t.Fixtures.Request(ctx, "PATCH", obj, patch, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status == 405 || resp.Status == 501 {
						return nil
					}
					t.ExpectStatus(resp.Status, 423)
					return nil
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
				ID: "1.43-put-exceeds-quota-507", Group: "webdav-core", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-1-43")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					size := int64(8 << 20)
					if t.Feats.HasQuota {
						ms, _, err := t.Fixtures.Propfind(ctx, davBase(t), "0", false, "<D:quota-available-bytes/>")
						if err == nil {
							for _, r := range ms.Responses {
								if p := r.Prop(); p != nil {
									if m := quotaAvailable(p.InnerXML); m >= 0 && m < size {
										size = m + 1
									}
								}
							}
						}
					}
					body := make([]byte, size)
					for i := range body {
						body[i] = 'x'
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", col+"/big.bin", body, map[string]string{"Content-Type": "application/octet-stream"})
					if err != nil {
						return err
					}
					if resp.Status == 507 || resp.Status == 413 || resp.Status == 403 {
						return nil
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(col + "/big.bin")
						return nil
					}
					t.Errorf("oversized PUT: status %d, want 507 (or 413/403, or 2xx if quota not reached)", resp.Status)
					return nil
				},
			},
		},
	})
}

var quotaAvailRe = regexp.MustCompile(`quota-available-bytes[^0-9]*([0-9]+)`)

func quotaAvailable(innerXML string) int64 {
	m := quotaAvailRe.FindStringSubmatch(innerXML)
	if m == nil {
		return -1
	}
	n, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return -1
	}
	return n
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
