package groups

import (
	"context"
	"strings"

	"caldavtest/internal/harness"
)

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
	return strings.TrimPrefix(t.Fixtures.HomePath(davBase(t), name), "/")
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
		},
	})
}
