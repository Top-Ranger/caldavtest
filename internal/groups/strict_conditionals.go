package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

func strictAllowMethods(values []string) map[string]bool {
	allowed := map[string]bool{}
	for _, value := range values {
		for _, method := range strings.Split(value, ",") {
			method = strings.ToUpper(strings.TrimSpace(method))
			if method != "" {
				allowed[method] = true
			}
		}
	}
	if allowed["GET"] {
		allowed["HEAD"] = true
	}
	return allowed
}

func strictConditionAllow(ctx context.Context, t *harness.T, path string) map[string]bool {
	allowed := strictAllowMethods(nil)
	for method := range t.Feats.Allow {
		allowed[method] = true
	}
	if t.Feats.Allow["GET"] {
		allowed["HEAD"] = true
	}
	resp, err := t.Fixtures.Options(ctx, path)
	if err != nil {
		t.Notef("OPTIONS %s for conditional method discovery: %v", path, err)
		return allowed
	}
	if resp.Status < 200 || resp.Status >= 300 {
		t.Notef("OPTIONS %s for conditional method discovery returned HTTP %d", path, resp.Status)
		return allowed
	}
	values := resp.Headers.Values("Allow")
	if len(values) == 0 {
		return allowed
	}
	return strictAllowMethods(values)
}

func registerStrictConditionals(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-conditionals",
		Cases: []harness.Case{
			{
				ID: "19b.8-true-wildcard-preconditions", Group: "strict-conditionals", Kind: harness.Positive,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-19b-8")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					allowed := strictConditionAllow(ctx, t, col)
					for _, method := range []string{"GET", "HEAD", "PUT", "DELETE", "PROPPATCH", "COPY", "MOVE", "LOCK", "UNLOCK"} {
						if !allowed[method] {
							t.Notef("If-Match wildcard %s not advertised on the fixture collection", method)
							continue
						}
						obj := col + "/if-match-" + strings.ToLower(method) + ".txt"
						if err := putText(ctx, t, obj, "original"); err != nil {
							return err
						}
						headers := map[string]string{"If-Match": "*"}
						var body []byte
						destination := ""
						switch method {
						case "PUT":
							body = []byte("updated")
							headers["Content-Type"] = "text/plain; charset=utf-8"
						case "PROPPATCH":
							body = dav.PropPatchSetBody(`<X:conditional xmlns:X="urn:caldavtest:test">updated</X:conditional>`)
						case "COPY", "MOVE":
							destination = col + "/if-match-" + strings.ToLower(method) + "-destination.txt"
							t.Fixtures.Track(destination)
							headers["Destination"] = t.Client.Root() + "/" + destination
							headers["Overwrite"] = "F"
						case "LOCK":
							body = dav.LockBody("caldavtest", 120)
						case "UNLOCK":
							lock, err := t.Fixtures.Request(ctx, "LOCK", obj, dav.LockBody("caldavtest", 120), nil)
							if err != nil {
								return err
							}
							token, ok := strictCheckLock(t, "UNLOCK wildcard fixture", lock, "exclusive", "caldavtest", "", "infinity", true)
							if !ok {
								return fmt.Errorf("UNLOCK wildcard fixture returned HTTP %d", lock.Status)
							}
							headers["Lock-Token"] = "<" + token + ">"
						}
						resp, err := t.Fixtures.Request(ctx, method, obj, body, headers)
						if err != nil {
							return err
						}
						label := "If-Match wildcard " + method
						switch method {
						case "GET", "HEAD":
							if !strictExpectStatus(t, label, resp, 200) {
								continue
							}
							if method == "GET" && string(resp.Body) != "original" {
								t.Errorf("%s body = %q, want original", label, resp.Body)
							}
							if method == "HEAD" && len(resp.Body) != 0 {
								t.Errorf("%s returned a %d-byte body", label, len(resp.Body))
							}
						case "PUT":
							if strictExpectStatus(t, label, resp, 200, 204) {
								strictExpectGETBody(ctx, t, obj, "updated", label+" stored representation")
							}
						case "DELETE":
							if strictExpectStatus(t, label, resp, 200, 204) {
								get, err := t.Fixtures.GET(ctx, obj)
								if err != nil {
									return err
								}
								strictExpectStatus(t, label+" removal", get, 404)
							}
						case "PROPPATCH":
							if strictExpectStatus(t, label, resp, 207) {
								ms := t.ExpectMultistatus(resp)
								r := strictResponse(t, ms, obj, label)
								strictExpectPropstat(t, label, r, testNamespace, "conditional", 200)
							}
						case "COPY", "MOVE":
							if strictExpectStatus(t, label, resp, 201) {
								strictExpectGETBody(ctx, t, destination, "original", label+" destination")
								source, err := t.Fixtures.GET(ctx, obj)
								if err != nil {
									return err
								}
								if method == "COPY" {
									strictExpectStatus(t, label+" source preservation", source, 200)
								} else {
									strictExpectStatus(t, label+" source removal", source, 404)
								}
							}
						case "LOCK":
							strictCheckLock(t, label, resp, "exclusive", "caldavtest", "", "infinity", true)
						case "UNLOCK":
							if strictExpectStatus(t, label, resp, 204) {
								put, err := t.Fixtures.Request(ctx, "PUT", obj, []byte("after-unlock"), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
								if err != nil {
									return err
								}
								strictExpectStatus(t, label+" released the lock", put, 200, 204)
							}
						}
					}
					for _, method := range []string{"GET", "HEAD", "PUT"} {
						if !allowed[method] {
							t.Notef("If-None-Match missing-resource wildcard %s not advertised on the fixture collection", method)
							continue
						}
						obj := col + "/if-none-missing-" + strings.ToLower(method) + ".txt"
						headers := map[string]string{"If-None-Match": "*"}
						var body []byte
						if method == "PUT" {
							body = []byte("created")
							headers["Content-Type"] = "text/plain; charset=utf-8"
						}
						resp, err := t.Fixtures.Request(ctx, method, obj, body, headers)
						if err != nil {
							return err
						}
						label := "If-None-Match wildcard missing " + method
						if method == "PUT" {
							if strictExpectStatus(t, label, resp, 201) {
								t.Fixtures.Track(obj)
								strictExpectGETBody(ctx, t, obj, "created", label+" stored representation")
							}
							continue
						}
						if strictExpectStatus(t, label, resp, 404) {
							get, err := t.Fixtures.GET(ctx, obj)
							if err != nil {
								return err
							}
							strictExpectStatus(t, label+" non-creation", get, 404)
						}
					}
					return nil
				},
			},
		},
	})
}
