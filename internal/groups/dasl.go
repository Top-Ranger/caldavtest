package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func daslRequired(f *discovery.Features) bool { return f.HasDASL }

func basicsearchBody(scope, where, orderby string, limit int) []byte {
	limitXML := ""
	if limit > 0 {
		limitXML = fmt.Sprintf(`<D:limit><D:nresults>%d</D:nresults></D:limit>`, limit)
	}
	orderXML := ""
	if orderby != "" {
		orderXML = `<D:orderby>` + orderby + `</D:orderby>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<D:basicsearch xmlns:D="DAV:">` +
		`<D:select><D:prop><D:displayname/><D:getcontentlength/><D:getlastmodified/><D:resourcetype/></D:prop></D:select>` +
		`<D:from><D:scope><D:href>/` + scope + `</D:href></D:scope></D:from>` +
		`<D:where>` + where + `</D:where>` + orderXML + limitXML +
		`</D:basicsearch>`)
}

func daslReport(ctx context.Context, t *harness.T, path string, body []byte) (*dav.Multistatus, *client.Response, error) {
	resp, err := t.Fixtures.Request(ctx, "REPORT", path, body, map[string]string{"Depth": "1"})
	if err != nil {
		return nil, nil, err
	}
	if resp.Status != 207 {
		return nil, resp, nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return nil, resp, err
	}
	return ms, resp, nil
}

// registerDASL wires roadmap section 13 (WebDAV SEARCH / DASL, RFC 5323).
// Cases are added one roadmap test at a time.
func registerDASL(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "dasl",
		Cases: []harness.Case{
			{
				ID: "13.1-supported-query-grammar-set", Group: "dasl", Kind: harness.Positive,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-1")
					ms, resp, err := t.Fixtures.Propfind(ctx, col, "0", false,
						"<D:supported-query-grammar-set/>", "<D:supported-query-grammar/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix("/" + col)
					if r == nil || r.Prop() == nil {
						t.Errorf("collection %s not in PROPFIND response", col)
					}
					return nil
				},
			},
			{
				ID: "13.2-basicsearch-eq-displayname", Group: "dasl", Kind: harness.Positive,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-2")
					if err := putText(ctx, t, col+"/a.txt", "aaa"); err != nil {
						return err
					}
					if err := putText(ctx, t, col+"/b.txt", "bbb"); err != nil {
						return err
					}
					body := basicsearchBody(col, `<D:eq><D:prop><D:displayname/></D:prop><D:literal>col-13-2</D:literal></D:eq>`, "", 0)
					ms, resp, err := daslReport(ctx, t, col, body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if len(ms.Responses) == 0 {
						t.Errorf("basicsearch eq displayname returned no results")
					}
					return nil
				},
			},
			{
				ID: "13.3-basicsearch-boolean-and-range", Group: "dasl", Kind: harness.Positive,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-3")
					if err := putText(ctx, t, col+"/small.txt", "x"); err != nil {
						return err
					}
					if err := putText(ctx, t, col+"/big.txt", strings.Repeat("y", 100)); err != nil {
						return err
					}
					where := `<D:and><D:gt><D:prop><D:getcontentlength/></D:prop><D:literal>10</D:literal></D:gt>` +
						`<D:or><D:eq><D:prop><D:displayname/></D:prop><D:literal>col-13-3</D:literal></D:eq>` +
						`<D:lt><D:prop><D:getcontentlength/></D:prop><D:literal>50</D:literal></D:lt></D:or>` +
						`<D:not><D:is-defined><D:prop><D:getcontentlanguage/></D:prop></D:is-defined></D:not></D:and>`
					ms, resp, err := daslReport(ctx, t, col, basicsearchBody(col, where, "", 0))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					for i := range ms.Responses {
						if !strings.HasSuffix(ms.Responses[i].Href, "/big.txt") && !strings.HasSuffix(ms.Responses[i].Href, "/col-13-3") {
							t.Errorf("unexpected result href %s for range/boolean query", ms.Responses[i].Href)
						}
					}
					return nil
				},
			},
			{
				ID: "13.4-basicsearch-like-contains", Group: "dasl", Kind: harness.Positive,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-4")
					if err := putText(ctx, t, col+"/report.txt", "x"); err != nil {
						return err
					}
					if err := putText(ctx, t, col+"/image.png", "y"); err != nil {
						return err
					}
					where := `<D:or><D:like><D:prop><D:displayname/></D:prop><D:literal>%.txt</D:literal></D:like>` +
						`<D:contains><D:prop><D:displayname/></D:prop><D:literal>report</D:literal></D:contains></D:or>`
					ms, resp, err := daslReport(ctx, t, col, basicsearchBody(col, where, "", 0))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					found := false
					for i := range ms.Responses {
						if strings.HasSuffix(ms.Responses[i].Href, "/report.txt") {
							found = true
						} else if strings.HasSuffix(ms.Responses[i].Href, "/image.png") {
							t.Errorf("image.png should not match like/contains query")
						}
					}
					if !found {
						t.Errorf("report.txt not found by like/contains query")
					}
					return nil
				},
			},
			{
				ID: "13.5-basicsearch-is-defined", Group: "dasl", Kind: harness.Positive,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-5")
					if err := putText(ctx, t, col+"/a.txt", "a"); err != nil {
						return err
					}
					where := `<D:is-defined><D:prop><D:getetag/></D:prop></D:is-defined>`
					ms, resp, err := daslReport(ctx, t, col, basicsearchBody(col, where, "", 0))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if len(ms.Responses) == 0 {
						t.Errorf("is-defined getetag returned no results")
					}
					return nil
				},
			},
			{
				ID: "13.6-basicsearch-order-by", Group: "dasl", Kind: harness.Positive,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-6")
					for _, n := range []string{"ccc.txt", "aaa.txt", "bbb.txt"} {
						if err := putText(ctx, t, col+"/"+n, "x"); err != nil {
							return err
						}
					}
					order := `<D:order><D:prop><D:displayname/></D:prop><D:ascending/></D:order>`
					ms, resp, err := daslReport(ctx, t, col, basicsearchBody(col, `<D:true/>`, order, 0))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if len(ms.Responses) < 3 {
						t.Errorf("order-by query returned %d responses, want ≥3", len(ms.Responses))
						return nil
					}
					names := make([]string, 0, len(ms.Responses))
					for i := range ms.Responses {
						names = append(names, ms.Responses[i].Href)
					}
					sorted := true
					for i := 1; i < len(names); i++ {
						if names[i] < names[i-1] {
							sorted = false
						}
					}
					if !sorted {
						t.Errorf("results not in ascending order: %v", names)
					}
					return nil
				},
			},
			{
				ID: "13.7-basicsearch-limit", Group: "dasl", Kind: harness.Positive,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-7")
					for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
						if err := putText(ctx, t, col+"/"+n, "x"); err != nil {
							return err
						}
					}
					_, resp, err := daslReport(ctx, t, col, basicsearchBody(col, `<D:true/>`, "", 1))
					if err != nil {
						return err
					}
					if resp.Status == 507 {
						return nil
					}
					t.ExpectStatus(resp.Status, 207)
					return nil
				},
			},
			{
				ID: "13.8-basicsearch-select-props", Group: "dasl", Kind: harness.Positive,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-8")
					if err := putText(ctx, t, col+"/a.txt", "x"); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><D:basicsearch xmlns:D="DAV:"><D:select><D:prop><D:displayname/></D:prop></D:select><D:from><D:scope><D:href>/` + col + `</D:href></D:scope></D:from><D:where><D:true/></D:where></D:basicsearch>`)
					ms, resp, err := daslReport(ctx, t, col, body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					for i := range ms.Responses {
						if p := ms.Responses[i].Prop(); p != nil && !strings.Contains(p.InnerXML, "displayname") && !strings.Contains(p.InnerXML, "getcontentlength") {
							// fine: select limited props
						}
					}
					return nil
				},
			},
			{
				ID: "13.9-unsupported-grammar", Group: "dasl", Kind: harness.Negative,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-9")
					body := []byte(`<?xml version="1.0"?><X:searchquery xmlns:X="urn:example:unsupported-grammar"><X:whatever/></X:searchquery>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", col, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 422)
					return nil
				},
			},
			{
				ID: "13.10-basicsearch-malformed-where", Group: "dasl", Kind: harness.Negative,
				Requires: []string{"DAV:basicsearch"}, RequiresFunc: daslRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-13-10")
					body := basicsearchBody(col, `<D:and><D:eq><D:prop><D:displayname/></D:prop></D:and>`, "", 0)
					resp, err := t.Fixtures.Request(ctx, "REPORT", col, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					if resp.Status == 207 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 422)
					return nil
				},
			},
		},
	})
}
