package groups

import (
	"bytes"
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

type strictConditionalProfile struct {
	body    []byte
	headers map[string]string
}

func strictConditionalRequest(method, destination, lockToken, patchType string, patchBody []byte) strictConditionalProfile {
	profile := strictConditionalProfile{headers: map[string]string{}}
	switch method {
	case "PUT", "POST":
		profile.body = []byte("updated")
		profile.headers["Content-Type"] = "text/plain; charset=utf-8"
	case "PROPPATCH":
		profile.body = dav.PropPatchSetBody(`<X:conditional xmlns:X="urn:caldavtest:test">updated</X:conditional>`)
	case "COPY", "MOVE":
		profile.headers["Destination"] = destination
		profile.headers["Overwrite"] = "F"
	case "PROPFIND":
		profile.body = propfindProps("<D:resourcetype/>")
		profile.headers["Depth"] = "0"
	case "PATCH":
		profile.body = patchBody
		profile.headers["Content-Type"] = patchType
	case "LOCK":
		profile.body = dav.LockBody("caldavtest", 120)
	case "UNLOCK":
		profile.headers["Lock-Token"] = "<" + lockToken + ">"
	}
	return profile
}

func strictMemberHrefs(ctx context.Context, t *harness.T, col string) ([]string, error) {
	ms, _, err := t.Fixtures.Propfind(ctx, col, "1", false, "<D:resourcetype/>")
	if err != nil {
		return nil, err
	}
	hrefs := make([]string, 0, len(ms.Responses))
	for _, response := range ms.Responses {
		hrefs = append(hrefs, response.Href)
	}
	return hrefs, nil
}

func strictExpectMissing(ctx context.Context, t *harness.T, label, path string) {
	resp, err := t.Fixtures.Request(ctx, "PROPFIND", path, propfindProps("<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if err != nil {
		t.Errorf("%s: PROPFIND %s: %v", label, path, err)
		return
	}
	strictExpectStatus(t, label, resp, 404)
}

func strictExpectConditionalState(ctx context.Context, t *harness.T, label, col, obj, destination, beforeETag string, beforeBody []byte, beforeMembers []string) {
	afterMembers, err := strictMemberHrefs(ctx, t, col)
	if err != nil {
		t.Errorf("%s: read collection members: %v", label, err)
	} else if !strictHrefSetEqual(beforeMembers, afterMembers) {
		t.Errorf("%s: collection members changed from %v to %v", label, beforeMembers, afterMembers)
	}
	afterBody, afterETag, ok := strictGET(ctx, t, obj)
	if ok && (!bytes.Equal(beforeBody, afterBody) || beforeETag != afterETag) {
		t.Errorf("%s: representation or ETag changed from %q/%q to %q/%q", label, beforeBody, beforeETag, afterBody, afterETag)
	}
	ms, _, err := t.Fixtures.Propfind(ctx, obj, "0", false, `<X:conditional xmlns:X="urn:caldavtest:test"/>`)
	if err != nil {
		t.Errorf("%s: read dead property: %v", label, err)
	} else if r := strictResponse(t, ms, obj, label+" dead property"); strictPropstat(r, testNamespace, "conditional", 200) != nil {
		t.Errorf("%s: rejected request changed the dead property", label)
	}
	if destination != "" {
		strictExpectMissing(ctx, t, label+" destination", destination)
	}
}

func registerStrictConditionals(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-conditionals",
		Cases: []harness.Case{
			{
				ID: strictPrecedenceCaseID, Group: "strict-conditionals", Kind: harness.Negative,
				Run: runStrictConditionalPrecedence,
			},
			{
				ID: strictAlreadySucceededCaseID, Group: "strict-conditionals", Kind: harness.Negative,
				Run: runStrictAlreadySucceeded,
			},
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
							if strictDeadPropertyRefusal(resp.Status, true) {
								t.Skipf("optional dead property conditional probe refused with HTTP %d", resp.Status)
								continue
							}
							if strictExpectStatus(t, label, resp, 207) {
								ms := t.ExpectMultistatus(resp)
								r := strictResponse(t, ms, obj, label)
								ok := strictPropstat(r, testNamespace, "conditional", 200) != nil
								refused := strictPropstat(r, testNamespace, "conditional", 403, 409, 422, 424, 501) != nil
								switch {
								case ok && refused:
									t.Errorf("%s: conflicting propstat statuses for the dead property", label)
								case ok:
								case refused:
									t.Skipf("optional dead property conditional probe refused by propstat")
								default:
									strictExpectPropstat(t, label, r, testNamespace, "conditional", 200)
								}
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
			{
				ID: "19b.8a-false-wildcard-preconditions", Group: "strict-conditionals", Kind: harness.Negative,
				Run: func(ctx context.Context, t *harness.T) error {
					col := davCol(t, "col-19b-8a")
					if err := t.Fixtures.MKCOL(ctx, col); err != nil {
						return err
					}
					allowObj := col + "/allow.txt"
					if err := putText(ctx, t, allowObj, "original"); err != nil {
						return err
					}
					allowed := strictConditionAllow(ctx, t, allowObj)
					collectionAllowed := strictConditionAllow(ctx, t, col)
					for _, method := range []string{"PUT", "MKCOL", "POST"} {
						if !allowed[method] && !collectionAllowed[method] {
							t.Notef("If-Match missing-resource wildcard %s is not advertised", method)
							continue
						}
						control := col + "/if-match-missing-control-" + strings.ToLower(method)
						obj := col + "/if-match-missing-" + strings.ToLower(method)
						t.Fixtures.Track(control)
						t.Fixtures.Track(obj)
						profile := strictConditionalRequest(method, "", "", "", nil)
						controlResp, err := t.Fixtures.Request(ctx, method, control, profile.body, profile.headers)
						if err != nil {
							return err
						}
						if controlResp.Status < 200 || controlResp.Status >= 300 {
							t.Notef("If-Match missing-resource %s control returned HTTP %d; conditional profile is inconclusive", method, controlResp.Status)
							continue
						}
						profile.headers["If-Match"] = "*"
						resp, err := t.Fixtures.Request(ctx, method, obj, profile.body, profile.headers)
						if err != nil {
							return err
						}
						label := "If-Match wildcard missing " + method
						strictExpectStatus(t, label, resp, 412)
						strictExpectMissing(ctx, t, label+" non-creation", obj)
					}
					for _, method := range []string{"GET", "HEAD", "PUT", "DELETE", "PROPPATCH", "COPY", "MOVE", "PROPFIND", "OPTIONS", "POST", "PATCH", "LOCK", "UNLOCK"} {
						if !allowed[method] {
							t.Notef("If-None-Match existing-resource wildcard %s is not advertised on the fixture resource", method)
							continue
						}
						control := col + "/if-none-control-" + strings.ToLower(method) + ".txt"
						obj := col + "/if-none-" + strings.ToLower(method) + ".txt"
						if err := putText(ctx, t, control, "original"); err != nil {
							return err
						}
						if err := putText(ctx, t, obj, "original"); err != nil {
							return err
						}
						controlToken := ""
						objToken := ""
						if method == "UNLOCK" {
							for _, locked := range []struct {
								path  string
								token *string
							}{{control, &controlToken}, {obj, &objToken}} {
								lock, err := t.Fixtures.Request(ctx, "LOCK", locked.path, dav.LockBody("caldavtest", 120), nil)
								if err != nil {
									return err
								}
								token, ok := strictCheckLock(t, "UNLOCK false-wildcard fixture", lock, "exclusive", "caldavtest", "", "infinity", true)
								if !ok {
									return fmt.Errorf("UNLOCK false-wildcard fixture returned HTTP %d", lock.Status)
								}
								*locked.token = token
							}
						}
						patchType := ""
						var patchBody []byte
						if method == "PATCH" {
							opt, err := t.Fixtures.Options(ctx, control)
							if err != nil {
								return err
							}
							formats, err := advertisedPatchMediaTypes(opt.Headers)
							if err != nil {
								t.Errorf("PATCH false-wildcard Accept-Patch: %v", err)
								continue
							}
							if len(formats) == 0 {
								t.Notef("SHOULD: PATCH-capable resource omitted Accept-Patch; no valid control profile is available")
								continue
							}
							patchType = formats[0].value
							switch formats[0].kind {
							case "application/merge-patch+json":
								patchBody = []byte(`{}`)
							case "application/json-patch+json":
								patchBody = []byte(`[]`)
							case "application/xml", "text/xml":
								patchBody = []byte(`<?xml version="1.0"?><D:patch xmlns:D="DAV:"/>`)
							}
						}
						controlDestination := ""
						destination := ""
						if method == "COPY" || method == "MOVE" {
							controlDestination = col + "/if-none-control-" + strings.ToLower(method) + "-destination.txt"
							destination = col + "/if-none-" + strings.ToLower(method) + "-destination.txt"
							t.Fixtures.Track(controlDestination)
							t.Fixtures.Track(destination)
						}
						controlProfile := strictConditionalRequest(method, t.Client.Root()+"/"+controlDestination, controlToken, patchType, patchBody)
						controlResp, err := t.Fixtures.Request(ctx, method, control, controlProfile.body, controlProfile.headers)
						if err != nil {
							return err
						}
						if controlResp.Status < 200 || controlResp.Status >= 300 {
							t.Notef("If-None-Match existing-resource %s control returned HTTP %d; normal request failure takes precedence", method, controlResp.Status)
							continue
						}
						beforeBody, beforeETag, ok := strictGET(ctx, t, obj)
						if !ok {
							continue
						}
						beforeMembers, err := strictMemberHrefs(ctx, t, col)
						if err != nil {
							return err
						}
						profile := strictConditionalRequest(method, t.Client.Root()+"/"+destination, objToken, patchType, patchBody)
						profile.headers["If-None-Match"] = "*"
						resp, err := t.Fixtures.Request(ctx, method, obj, profile.body, profile.headers)
						if err != nil {
							return err
						}
						label := "If-None-Match wildcard existing " + method
						want := 412
						if method == "GET" || method == "HEAD" {
							want = 304
						}
						strictExpectStatus(t, label, resp, want)
						if want == 304 && len(resp.Body) != 0 {
							t.Errorf("%s: 304 returned a %d-byte body", label, len(resp.Body))
						}
						strictExpectConditionalState(ctx, t, label, col, obj, destination, beforeETag, beforeBody, beforeMembers)
						if method == "LOCK" || method == "UNLOCK" {
							_, lockResp, err := t.Fixtures.Propfind(ctx, obj, "0", false, "<D:lockdiscovery/>")
							if err != nil {
								return err
							}
							tokens, valid := strictLockTokens(t, label+" lock state", obj, lockResp.Body)
							if !valid {
								continue
							}
							if method == "LOCK" && len(tokens) != 0 {
								t.Errorf("%s: rejected LOCK created tokens %v", label, tokens)
							}
							if method == "UNLOCK" && !strictHrefSetContains(tokens, objToken) {
								t.Errorf("%s: rejected UNLOCK removed token %q; remaining tokens %v", label, objToken, tokens)
							}
						}
					}
					if allowed["REPORT"] || collectionAllowed["REPORT"] {
						type reportProfile struct {
							name  string
							body  []byte
							depth string
						}
						var profiles []reportProfile
						if t.Feats.HasSync {
							profiles = append(profiles, reportProfile{name: "sync-collection", body: dav.SyncCollectionBody("", 0), depth: "0"})
						}
						if t.Feats.HasDASL {
							body := dav.BasicsearchBody(`<D:eq><D:prop><D:displayname/></D:prop><D:literal>caldavtest-no-match</D:literal></D:eq>`, "", 0)
							body = bytes.Replace(body, []byte(`<D:href>/</D:href>`), []byte(`<D:href>/`+col+`</D:href>`), 1)
							profiles = append(profiles, reportProfile{name: "basicsearch", body: body, depth: "0"})
						}
						if t.Feats.HasCalendar {
							body := dav.CalendarQueryBody(`<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter>`)
							profiles = append(profiles, reportProfile{name: "calendar-query", body: body, depth: "1"})
						}
						if t.Feats.HasAddressbook {
							body := dav.AddressbookQueryBody(`<C:prop-filter name="FN"><C:text-match>caldavtest-no-match</C:text-match></C:prop-filter>`)
							profiles = append(profiles, reportProfile{name: "addressbook-query", body: body, depth: "1"})
						}
						testedReport := false
						for _, report := range profiles {
							controlProfile := strictConditionalRequest("REPORT", "", "", "", nil)
							controlProfile.body = report.body
							controlProfile.headers["Depth"] = report.depth
							controlResp, err := t.Fixtures.Request(ctx, "REPORT", col, controlProfile.body, controlProfile.headers)
							if err != nil {
								return err
							}
							if controlResp.Status < 200 || controlResp.Status >= 300 {
								t.Notef("If-None-Match REPORT %s control returned HTTP %d; normal request failure takes precedence", report.name, controlResp.Status)
								continue
							}
							beforeMembers, err := strictMemberHrefs(ctx, t, col)
							if err != nil {
								return err
							}
							readSyncToken := func() string {
								ms, _, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:sync-token/>")
								if err != nil {
									t.Errorf("If-None-Match REPORT sync-token PROPFIND: %v", err)
									return ""
								}
								r := strictResponse(t, ms, col, "If-None-Match REPORT sync-token")
								ps := strictPropstat(r, davNamespace, "sync-token", 200)
								if ps == nil {
									t.Errorf("If-None-Match REPORT: missing successful DAV:sync-token propstat")
									return ""
								}
								value, _ := strictPropText(ps, davNamespace, "sync-token")
								return value
							}
							beforeToken := ""
							if report.name == "sync-collection" {
								beforeToken = readSyncToken()
							}
							profile := strictConditionalRequest("REPORT", "", "", "", nil)
							profile.body = report.body
							profile.headers["Depth"] = report.depth
							profile.headers["If-None-Match"] = "*"
							resp, err := t.Fixtures.Request(ctx, "REPORT", col, profile.body, profile.headers)
							if err != nil {
								return err
							}
							label := "If-None-Match wildcard existing REPORT " + report.name
							strictExpectStatus(t, label, resp, 412)
							afterMembers, err := strictMemberHrefs(ctx, t, col)
							if err != nil {
								return err
							}
							if !strictHrefSetEqual(beforeMembers, afterMembers) {
								t.Errorf("%s: collection members changed from %v to %v", label, beforeMembers, afterMembers)
							}
							if report.name == "sync-collection" {
								afterToken := readSyncToken()
								if beforeToken != afterToken {
									t.Errorf("%s: sync-token changed from %q to %q", label, beforeToken, afterToken)
								}
							}
							testedReport = true
							break
						}
						if !testedReport && len(profiles) == 0 {
							t.Notef("If-None-Match REPORT has no advertised report profile on the fixture collection")
						}
					}
					return nil
				},
			},
		},
	})
}
