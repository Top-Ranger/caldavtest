package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictRedirectExpectContent(ctx context.Context, t *harness.T, path, want, label string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "GET", path, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" GET", response)
	if response.Status != http.StatusOK || string(response.Body) != want {
		t.Errorf("%s GET returned HTTP %d/%q, want 200/%q", label, response.Status, response.Body, want)
		return fmt.Errorf("%s content differs", label)
	}
	return nil
}

func strictRedirectGetExpected(ctx context.Context, t *harness.T, requestPath, referencePath, reftarget, label string) (bool, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "GET", requestPath, nil, nil)
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusNotFound {
		t.Notef("%s profile skipped: server returned 404 for a redirect path segment", label)
		return false, nil
	}
	if !strictRedirectExpectResponse(t, label+" GET", response, http.StatusFound, requestPath, referencePath, reftarget) {
		return false, fmt.Errorf("%s redirect response differs", label)
	}
	return true, nil
}

func strictRedirectCollectionProfile(ctx context.Context, t *harness.T, name, reftarget string) (bool, error) {
	label := "19g.7 collection " + name
	parent := davCol(t, "strict-redirect-collection-"+name)
	if err := strictRedirectMKCOL(ctx, t, parent); err != nil {
		return false, err
	}
	targetCollection := parent + "/targetcol"
	if err := strictRedirectMKCOL(ctx, t, targetCollection); err != nil {
		return false, err
	}
	child := targetCollection + "/child.txt"
	if err := strictRedirectPut(ctx, t, child, "collection-child\n"); err != nil {
		return false, err
	}
	reference := parent + "/refcol"
	created, err := strictRedirectCreate(ctx, t, reference, reftarget, "temporary", label+" setup", false)
	if err != nil || !created {
		return false, err
	}
	counted, err := strictRedirectGetExpected(ctx, t, reference, reference, reftarget, label+" direct")
	if err != nil || !counted {
		return counted, err
	}
	counted, err = strictRedirectGetExpected(ctx, t, reference+"/child.txt", reference, reftarget, label+" remainder")
	if err != nil || !counted {
		return counted, err
	}
	if err := strictRedirectExpectContent(ctx, t, child, "collection-child\n", label+" final target"); err != nil {
		return false, err
	}
	return true, nil
}

func strictRedirectChainProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.7 collection chain"
	parent := davCol(t, "strict-redirect-chain")
	if err := strictRedirectMKCOL(ctx, t, parent); err != nil {
		return false, err
	}
	collectionA := parent + "/a"
	collectionB := parent + "/b"
	for _, collection := range []string{collectionA, collectionB} {
		if err := strictRedirectMKCOL(ctx, t, collection); err != nil {
			return false, err
		}
	}
	finalTarget := parent + "/c.txt"
	if err := strictRedirectPut(ctx, t, finalTarget, "chain-target\n"); err != nil {
		return false, err
	}
	referenceX := parent + "/x"
	referenceY := collectionA + "/y"
	referenceZ := collectionB + "/z.txt"
	for _, item := range []struct {
		reference string
		target    string
		label     string
	}{{referenceX, "a/", "x"}, {referenceY, "../b/", "y"}, {referenceZ, "../c.txt", "z"}} {
		created, err := strictRedirectCreate(ctx, t, item.reference, item.target, "temporary", label+" "+item.label, false)
		if err != nil || !created {
			return false, err
		}
	}
	for _, hop := range []struct {
		request   string
		reference string
		target    string
		label     string
	}{
		{parent + "/x/y/z.txt", referenceX, "a/", "x"},
		{collectionA + "/y/z.txt", referenceY, "../b/", "y"},
		{collectionB + "/z.txt", referenceZ, "../c.txt", "z"},
	} {
		counted, err := strictRedirectGetExpected(ctx, t, hop.request, hop.reference, hop.target, label+" "+hop.label)
		if err != nil || !counted {
			return counted, err
		}
	}
	if err := strictRedirectExpectContent(ctx, t, finalTarget, "chain-target\n", label+" final target"); err != nil {
		return false, err
	}
	return true, nil
}

func strictRedirectCollectionsRun(ctx context.Context, t *harness.T) error {
	count := 0
	for _, run := range []func(context.Context, *harness.T) (bool, error){
		func(ctx context.Context, t *harness.T) (bool, error) {
			return strictRedirectCollectionProfile(ctx, t, "trailing", "targetcol/")
		},
		func(ctx context.Context, t *harness.T) (bool, error) {
			return strictRedirectCollectionProfile(ctx, t, "no-trailing", "targetcol")
		},
		strictRedirectChainProfile,
	} {
		counted, err := run(ctx, t)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	return strictInvalidOrderingFinish("19g.7 collection redirections", count)
}

func strictRedirectCheckCollectionResponse(t *harness.T, response *client.Response, method, parent, ordinary, reference, reftarget, label string, apply bool) error {
	strictNoteStatus(t, label+" collection "+method, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s collection %s returned HTTP %d, want 207", label, method, response.Status)
		return fmt.Errorf("%s collection %s returned HTTP %d", label, method, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s collection %s returned malformed XML: %v", label, method, err)
		return fmt.Errorf("%s collection %s returned malformed XML", label, method)
	}
	referenceResponse := strictXMLResponse(root, reference)
	if referenceResponse == nil {
		t.Errorf("%s collection %s omitted reference %s", label, method, reference)
		return fmt.Errorf("%s reference response is missing", label)
	}
	if apply {
		if status := strictXMLFirst(referenceResponse, davNamespace, "status"); status != nil {
			if code, statusErr := dav.StatusCode(strictXMLText(status)); statusErr == nil && code >= 300 && code < 400 {
				t.Errorf("%s Apply-T reference response returned HTTP %d", label, code)
				return fmt.Errorf("%s Apply-T reference redirected", label)
			}
		}
		resourceType := strictXMLProperty(referenceResponse, davNamespace, "resourcetype", 200)
		if strictXMLFirst(resourceType, davNamespace, "redirectref") == nil {
			t.Errorf("%s Apply-T response lacks DAV:redirectref", label)
			return fmt.Errorf("%s Apply-T resourcetype differs", label)
		}
		target := strictXMLProperty(referenceResponse, davNamespace, "reftarget", 200)
		if href := strictXMLFirst(target, davNamespace, "href"); href == nil || strictXMLText(href) != reftarget {
			t.Errorf("%s Apply-T reftarget differs from %q", label, reftarget)
			return fmt.Errorf("%s Apply-T reftarget differs", label)
		}
		lifetime := strictXMLProperty(referenceResponse, davNamespace, "redirect-lifetime", 200)
		if strictXMLFirst(lifetime, davNamespace, "temporary") == nil || strictXMLFirst(lifetime, davNamespace, "permanent") != nil {
			t.Errorf("%s Apply-T lifetime is not exclusively temporary", label)
			return fmt.Errorf("%s Apply-T lifetime differs", label)
		}
	} else {
		status := strictXMLFirst(referenceResponse, davNamespace, "status")
		code, statusErr := dav.StatusCode(strictXMLText(status))
		if statusErr != nil || code != http.StatusFound {
			t.Errorf("%s Apply-F reference status = %q, want 302", label, strictXMLText(status))
			return fmt.Errorf("%s Apply-F reference status differs", label)
		}
		if propstats := strictXMLChildren(referenceResponse, davNamespace, "propstat"); len(propstats) != 0 {
			t.Errorf("%s Apply-F reference returned requested properties instead of only redirection", label)
			return fmt.Errorf("%s Apply-F reference returned properties", label)
		}
		location := strictXMLFirst(referenceResponse, davNamespace, "location")
		href := strictXMLFirst(location, davNamespace, "href")
		if href == nil {
			t.Errorf("%s Apply-F reference omitted DAV:location/DAV:href", label)
			return fmt.Errorf("%s Apply-F location is missing", label)
		}
		responseHref := strictXMLText(strictXMLFirst(referenceResponse, davNamespace, "href"))
		base, err := strictRedirectURL(t, parent).Parse(responseHref)
		if err != nil {
			t.Errorf("%s Apply-F response href is invalid: %v", label, err)
			return fmt.Errorf("%s Apply-F response href is invalid", label)
		}
		actual, err := base.Parse(strictXMLText(href))
		if err != nil {
			t.Errorf("%s Apply-F location is invalid: %v", label, err)
			return fmt.Errorf("%s Apply-F location is invalid", label)
		}
		expected, err := base.Parse(reftarget)
		if err != nil || !strictRedirectSameURL(actual, expected) {
			t.Errorf("%s Apply-F location = %s, want %s", label, actual, expected)
			return fmt.Errorf("%s Apply-F location differs", label)
		}
	}
	if ordinaryResponse := strictXMLResponse(root, ordinary); ordinaryResponse != nil {
		if resourceType := strictXMLProperty(ordinaryResponse, davNamespace, "resourcetype", 200); resourceType == nil || strictXMLFirst(resourceType, davNamespace, "redirectref") != nil {
			t.Errorf("%s ordinary member was treated as a redirect reference", label)
			return fmt.Errorf("%s ordinary member resourcetype differs", label)
		}
	}
	return nil
}

func strictRedirectPropfindDepthProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.7 depth PROPFIND"
	parent := davCol(t, "strict-redirect-depth-propfind")
	if err := strictRedirectMKCOL(ctx, t, parent); err != nil {
		return false, err
	}
	ordinary := parent + "/ordinary.txt"
	target := parent + "/target.txt"
	for _, path := range []string{ordinary, target} {
		if err := strictRedirectPut(ctx, t, path, "depth-target\n"); err != nil {
			return false, err
		}
	}
	reference := parent + "/ref"
	created, err := strictRedirectCreate(ctx, t, reference, "target.txt", "temporary", label+" setup", false)
	if err != nil || !created {
		return false, err
	}
	for _, depth := range []string{"1", "infinity"} {
		for _, apply := range []bool{false, true} {
			value := "F"
			if apply {
				value = "T"
			}
			response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", parent, propfindProps("<D:resourcetype/>", "<D:reftarget/>", "<D:redirect-lifetime/>"), map[string]string{"Depth": depth, "Apply-To-Redirect-Ref": value})
			if err != nil {
				return false, err
			}
			if err := strictRedirectCheckCollectionResponse(t, response, "PROPFIND", parent, ordinary, reference, "target.txt", label+" depth "+depth+" Apply "+value, apply); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

func strictRedirectReportAvailable(ctx context.Context, t *harness.T, parent, label string) (bool, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", parent, propfindProps("<D:supported-report-set/>"), map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" supported-report-set", response)
	if response.Status >= 400 && response.Status < 500 {
		t.Notef("%s REPORT profile skipped: supported-report-set returned HTTP %d", label, response.Status)
		return false, nil
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s supported-report-set returned HTTP %d, want 207", label, response.Status)
		return false, fmt.Errorf("%s supported-report-set returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s supported-report-set returned malformed XML: %v", label, err)
		return false, fmt.Errorf("%s supported-report-set returned malformed XML", label)
	}
	resource := strictXMLResponse(root, parent)
	if resource == nil {
		t.Errorf("%s supported-report-set omitted %s", label, parent)
		return false, fmt.Errorf("%s supported-report-set response is missing", label)
	}
	reports := strictXMLProperty(resource, davNamespace, "supported-report-set", 200)
	if reports == nil || strictXMLDescendant(reports, davNamespace, "expand-property") == nil {
		t.Notef("%s REPORT profile skipped: DAV:expand-property is not advertised", label)
		return false, nil
	}
	return true, nil
}

func strictRedirectReportDepthProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.7 depth REPORT"
	parent := davCol(t, "strict-redirect-depth-report")
	if err := strictRedirectMKCOL(ctx, t, parent); err != nil {
		return false, err
	}
	ordinary := parent + "/ordinary.txt"
	target := parent + "/target.txt"
	for _, path := range []string{ordinary, target} {
		if err := strictRedirectPut(ctx, t, path, "depth-target\n"); err != nil {
			return false, err
		}
	}
	reference := parent + "/ref"
	created, err := strictRedirectCreate(ctx, t, reference, "target.txt", "temporary", label+" setup", false)
	if err != nil || !created {
		return false, err
	}
	available, err := strictRedirectReportAvailable(ctx, t, parent, label)
	if err != nil || !available {
		return false, err
	}
	body := []byte(`<?xml version="1.0"?><D:expand-property xmlns:D="DAV:"><D:property name="resourcetype"/><D:property name="reftarget"/><D:property name="redirect-lifetime"/></D:expand-property>`)
	for _, profile := range []struct {
		depth    string
		path     string
		ordinary string
	}{{"0", reference, ""}, {"1", parent, ordinary}, {"infinity", parent, ordinary}} {
		for _, apply := range []bool{false, true} {
			value := "F"
			if apply {
				value = "T"
			}
			profileLabel := label + " depth " + profile.depth + " Apply " + value
			response, err := t.Fixtures.RequestNoRedirect(ctx, "REPORT", profile.path, body, map[string]string{"Depth": profile.depth, "Apply-To-Redirect-Ref": value, "Content-Type": "application/xml; charset=utf-8"})
			if err != nil {
				return false, err
			}
			if profile.depth == "0" && !apply {
				if !strictRedirectExpectResponse(t, profileLabel+" REPORT", response, http.StatusFound, reference, reference, "target.txt") {
					return false, fmt.Errorf("%s redirect response differs", profileLabel)
				}
				continue
			}
			if err := strictRedirectCheckCollectionResponse(t, response, "REPORT", parent, profile.ordinary, reference, "target.txt", profileLabel, apply); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

func strictRedirectSetupDepthMethod(ctx context.Context, t *harness.T, name string) (string, string, string, error) {
	label := "19g.7 depth " + name
	parent := davCol(t, "strict-redirect-depth-"+name)
	if err := strictRedirectMKCOL(ctx, t, parent); err != nil {
		return "", "", "", err
	}
	target := parent + "/target.txt"
	if err := strictRedirectPut(ctx, t, target, "depth-target\n"); err != nil {
		return "", "", "", err
	}
	reference := parent + "/ref"
	created, err := strictRedirectCreate(ctx, t, reference, "target.txt", "temporary", label+" setup", false)
	if err != nil || !created {
		return "", "", "", err
	}
	return parent, reference, label, nil
}

func strictRedirectMethodRefusal(t *harness.T, label string, response *client.Response) bool {
	strictNoteStatus(t, label+" method", response)
	if response.Status >= 300 && response.Status < 400 {
		t.Errorf("%s returned HTTP %d instead of applying the method to the reference", label, response.Status)
		return false
	}
	if response.Status >= 400 && response.Status < 500 {
		t.Notef("%s profile skipped: method returned HTTP %d", label, response.Status)
		return true
	}
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d, want 2xx", label, response.Status)
		return false
	}
	return false
}

func strictRedirectCopyProfile(ctx context.Context, t *harness.T, move bool) (bool, error) {
	name := "COPY"
	if move {
		name = "MOVE"
	}
	parent, reference, label, err := strictRedirectSetupDepthMethod(ctx, t, strings.ToLower(name))
	if err != nil {
		return false, err
	}
	destination := davCol(t, "strict-redirect-depth-"+strings.ToLower(name)+"-destination")
	t.Fixtures.Track(destination)
	response, err := t.Fixtures.RequestNoRedirect(ctx, name, parent, nil, map[string]string{"Depth": "infinity", "Apply-To-Redirect-Ref": "F", "Destination": t.Client.Root() + "/" + destination, "Overwrite": "T"})
	if err != nil {
		return false, err
	}
	if strictRedirectMethodRefusal(t, label, response) {
		return false, nil
	}
	if response.Status < 200 || response.Status >= 300 {
		return false, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	destinationReference := destination + "/ref"
	state, err := strictRedirectReadState(ctx, t, destinationReference, label+" destination")
	if err != nil {
		return false, err
	}
	if err := strictRedirectExpectState(t, label+" destination", state, "target.txt", "temporary"); err != nil {
		return false, err
	}
	if err := strictRedirectExpectContent(ctx, t, destination+"/target.txt", "depth-target\n", label+" destination content"); err != nil {
		return false, err
	}
	if move {
		if err := strictRedirectExpectMissing(ctx, t, parent, label+" source"); err != nil {
			return false, err
		}
	}
	_ = reference
	return true, nil
}

func strictRedirectCopyZeroProfile(ctx context.Context, t *harness.T, move bool) (bool, error) {
	name := "COPY"
	if move {
		name = "MOVE"
	}
	parent, reference, label, err := strictRedirectSetupDepthMethod(ctx, t, strings.ToLower(name)+"-zero")
	if err != nil {
		return false, err
	}
	destination := davCol(t, "strict-redirect-depth-"+strings.ToLower(name)+"-zero-destination")
	t.Fixtures.Track(destination)
	headers := map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "F", "Destination": t.Client.Root() + "/" + destination, "Overwrite": "T"}
	response, err := t.Fixtures.RequestNoRedirect(ctx, name, reference, nil, headers)
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s Depth-0 profile skipped: method returned HTTP %d", label, response.Status)
		return false, nil
	}
	if !strictRedirectExpectResponse(t, label+" Depth-0 Apply-F "+name, response, http.StatusFound, reference, reference, "target.txt") {
		return false, fmt.Errorf("%s Depth-0 Apply-F response differs", label)
	}
	state, err := strictRedirectReadState(ctx, t, reference, label+" Depth-0 Apply-F source")
	if err != nil {
		return false, err
	}
	if err := strictRedirectExpectState(t, label+" Depth-0 Apply-F source", state, "target.txt", "temporary"); err != nil {
		return false, err
	}
	if err := strictRedirectExpectMissing(ctx, t, destination, label+" Depth-0 Apply-F destination"); err != nil {
		return false, err
	}
	headers["Apply-To-Redirect-Ref"] = "T"
	response, err = t.Fixtures.RequestNoRedirect(ctx, name, reference, nil, headers)
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s Depth-0 profile skipped: method returned HTTP %d", label, response.Status)
		return false, nil
	}
	strictNoteStatus(t, label+" Depth-0 Apply-T "+name, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s Depth-0 Apply-T %s returned HTTP %d, want 2xx", label, name, response.Status)
		return false, fmt.Errorf("%s Depth-0 Apply-T returned HTTP %d", label, response.Status)
	}
	state, err = strictRedirectReadState(ctx, t, destination, label+" Depth-0 destination")
	if err != nil {
		return false, err
	}
	if err := strictRedirectExpectState(t, label+" Depth-0 destination", state, "target.txt", "temporary"); err != nil {
		return false, err
	}
	if move {
		if err := strictRedirectExpectMissing(ctx, t, reference, label+" Depth-0 source"); err != nil {
			return false, err
		}
	} else {
		state, err = strictRedirectReadState(ctx, t, reference, label+" Depth-0 source")
		if err != nil {
			return false, err
		}
		if err := strictRedirectExpectState(t, label+" Depth-0 source", state, "target.txt", "temporary"); err != nil {
			return false, err
		}
	}
	if err := strictRedirectExpectContent(ctx, t, parent+"/target.txt", "depth-target\n", label+" Depth-0 target"); err != nil {
		return false, err
	}
	return true, nil
}

func strictRedirectDeleteProfile(ctx context.Context, t *harness.T) (bool, error) {
	parent, reference, label, err := strictRedirectSetupDepthMethod(ctx, t, "DELETE")
	if err != nil {
		return false, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "DELETE", parent, nil, map[string]string{"Depth": "infinity", "Apply-To-Redirect-Ref": "F"})
	if err != nil {
		return false, err
	}
	if strictRedirectMethodRefusal(t, label, response) {
		return false, nil
	}
	if response.Status < 200 || response.Status >= 300 {
		return false, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	if err := strictRedirectExpectMissing(ctx, t, parent, label+" collection"); err != nil {
		return false, err
	}
	if err := strictRedirectExpectMissing(ctx, t, reference, label+" reference"); err != nil {
		return false, err
	}
	return true, nil
}

func strictRedirectLockProfile(ctx context.Context, t *harness.T) (bool, error) {
	parent, reference, label, err := strictRedirectSetupDepthMethod(ctx, t, "LOCK")
	if err != nil {
		return false, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", parent, dav.LockBody("caldavtest", 120), map[string]string{"Depth": "infinity", "Apply-To-Redirect-Ref": "F", "Timeout": "Second-120", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return false, err
	}
	if strictRedirectMethodRefusal(t, label, response) {
		return false, nil
	}
	if response.Status < 200 || response.Status >= 300 {
		return false, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	token := strings.Trim(strings.TrimSpace(response.Headers.Get("Lock-Token")), "<>")
	if token == "" {
		token = dav.LockToken(response.Body)
	}
	if token == "" {
		t.Errorf("%s LOCK omitted a lock token", label)
		return false, fmt.Errorf("%s LOCK omitted a token", label)
	}
	propfind, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", reference, propfindProps("<D:lockdiscovery/>"), map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" reference lock PROPFIND", propfind)
	if propfind.Status != http.StatusMultiStatus {
		t.Errorf("%s reference lock PROPFIND returned HTTP %d, want 207", label, propfind.Status)
		return false, fmt.Errorf("%s reference lock PROPFIND returned HTTP %d", label, propfind.Status)
	}
	tokens, ok := strictLockTokens(t, label+" reference lock", reference, propfind.Body)
	if !ok || len(tokens) == 0 {
		t.Errorf("%s reference did not inherit the collection lock", label)
		return false, fmt.Errorf("%s reference lock is missing", label)
	}
	return true, nil
}

func strictRedirectReferenceLockToken(t *harness.T, label, reference string, body []byte) (string, error) {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s returned malformed XML: %v", label, err)
		return "", fmt.Errorf("%s returned malformed XML", label)
	}
	resource := strictXMLResponse(root, reference)
	if resource == nil {
		t.Errorf("%s omitted reference %s", label, reference)
		return "", fmt.Errorf("%s reference response is missing", label)
	}
	active := strictXMLDescendant(resource, davNamespace, "activelock")
	if active == nil {
		return "", nil
	}
	return strictXMLText(strictXMLFirst(strictXMLFirst(active, davNamespace, "locktoken"), davNamespace, "href")), nil
}

func strictRedirectLockZeroProfile(ctx context.Context, t *harness.T) (bool, error) {
	_, reference, label, err := strictRedirectSetupDepthMethod(ctx, t, "LOCK-zero")
	if err != nil {
		return false, err
	}
	body := dav.LockBody("caldavtest", 120)
	headers := map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "F", "Timeout": "Second-120", "Content-Type": "application/xml; charset=utf-8"}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", reference, body, headers)
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s Depth-0 profile skipped: method returned HTTP %d", label, response.Status)
		return false, nil
	}
	if !strictRedirectExpectResponse(t, label+" Depth-0 Apply-F LOCK", response, http.StatusFound, reference, reference, "target.txt") {
		return false, fmt.Errorf("%s Depth-0 Apply-F response differs", label)
	}
	propfind, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", reference, propfindProps("<D:lockdiscovery/>"), map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" Depth-0 Apply-F lock PROPFIND", propfind)
	if propfind.Status != http.StatusMultiStatus {
		t.Errorf("%s Depth-0 Apply-F lock PROPFIND returned HTTP %d, want 207", label, propfind.Status)
		return false, fmt.Errorf("%s Depth-0 Apply-F lock PROPFIND returned HTTP %d", label, propfind.Status)
	}
	token, err := strictRedirectReferenceLockToken(t, label+" Depth-0 Apply-F lock", reference, propfind.Body)
	if err != nil {
		return false, err
	}
	if token != "" {
		t.Errorf("%s Apply-F LOCK changed reference lock state to %q", label, token)
		return false, fmt.Errorf("%s Apply-F LOCK changed lock state", label)
	}
	headers["Apply-To-Redirect-Ref"] = "T"
	response, err = t.Fixtures.RequestNoRedirect(ctx, "LOCK", reference, body, headers)
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s Depth-0 profile skipped: method returned HTTP %d", label, response.Status)
		return false, nil
	}
	strictNoteStatus(t, label+" Depth-0 Apply-T LOCK", response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s Depth-0 Apply-T LOCK returned HTTP %d, want 2xx", label, response.Status)
		return false, fmt.Errorf("%s Depth-0 Apply-T LOCK returned HTTP %d", label, response.Status)
	}
	token = strings.Trim(strings.TrimSpace(response.Headers.Get("Lock-Token")), "<>")
	if token == "" {
		token = dav.LockToken(response.Body)
	}
	if token == "" {
		t.Errorf("%s Depth-0 LOCK omitted a lock token", label)
		return false, fmt.Errorf("%s Depth-0 LOCK omitted a token", label)
	}
	propfind, err = t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", reference, propfindProps("<D:lockdiscovery/>"), map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" Depth-0 reference lock PROPFIND", propfind)
	if propfind.Status != http.StatusMultiStatus {
		t.Errorf("%s Depth-0 reference lock PROPFIND returned HTTP %d, want 207", label, propfind.Status)
		return false, fmt.Errorf("%s Depth-0 reference lock PROPFIND returned HTTP %d", label, propfind.Status)
	}
	actual, err := strictRedirectReferenceLockToken(t, label+" Depth-0 reference lock", reference, propfind.Body)
	if err != nil {
		return false, err
	}
	if actual != token {
		t.Errorf("%s Depth-0 reference lock token = %q, want %q", label, actual, token)
		return false, fmt.Errorf("%s Depth-0 reference lock differs", label)
	}
	return true, nil
}

func strictRedirectDepthRun(ctx context.Context, t *harness.T) error {
	count := 0
	for _, run := range []func(context.Context, *harness.T) (bool, error){
		strictRedirectPropfindDepthProfile,
		strictRedirectReportDepthProfile,
		func(ctx context.Context, t *harness.T) (bool, error) { return strictRedirectCopyProfile(ctx, t, false) },
		func(ctx context.Context, t *harness.T) (bool, error) { return strictRedirectCopyProfile(ctx, t, true) },
		func(ctx context.Context, t *harness.T) (bool, error) {
			return strictRedirectCopyZeroProfile(ctx, t, false)
		},
		func(ctx context.Context, t *harness.T) (bool, error) {
			return strictRedirectCopyZeroProfile(ctx, t, true)
		},
		strictRedirectDeleteProfile,
		strictRedirectLockProfile,
		strictRedirectLockZeroProfile,
	} {
		counted, err := run(ctx, t)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	return strictInvalidOrderingFinish("19g.7 collection Depth defaults", count)
}

func registerStrictRedirectRefs(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-redirectrefs",
		Cases: []harness.Case{
			{
				ID: "19g.7-redirectref-lifetimes", Group: "strict-redirectrefs", Kind: harness.Positive,
				Requires: []string{"redirectrefs"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasRedirectRefs },
				SkipDetail: "redirectrefs is not advertised",
				Run:        strictRedirectLifetimesRun,
			},
			{
				ID: "19g.7-updateredirectref", Group: "strict-redirectrefs", Kind: harness.Positive,
				Requires: []string{"redirectrefs"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasRedirectRefs },
				SkipDetail: "redirectrefs is not advertised",
				Run:        strictRedirectUpdatesRun,
			},
			{
				ID: "19g.7-collection-redirections", Group: "strict-redirectrefs", Kind: harness.Positive,
				Requires: []string{"redirectrefs"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasRedirectRefs },
				SkipDetail: "redirectrefs is not advertised",
				Run:        strictRedirectCollectionsRun,
			},
			{
				ID: "19g.7-collection-depth-defaults", Group: "strict-redirectrefs", Kind: harness.Positive,
				Requires: []string{"redirectrefs"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasRedirectRefs },
				SkipDetail: "redirectrefs is not advertised",
				Run:        strictRedirectDepthRun,
			},
			{
				ID: "19g.7a-direct-apply-get-put", Group: "strict-redirectrefs", Kind: harness.Negative,
				Requires: []string{"redirectrefs"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasRedirectRefs },
				SkipDetail: "redirectrefs is not advertised",
				Run:        strictRedirectApplyRun,
			},
			{
				ID: "19g.8-mkredirectref-failures", Group: "strict-redirectrefs", Kind: harness.Negative,
				Requires: []string{"redirectrefs"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasRedirectRefs },
				SkipDetail: "redirectrefs is not advertised",
				Run:        strictRedirectCreateFailuresRun,
			},
			{
				ID: "19g.8-updateredirectref-failures", Group: "strict-redirectrefs", Kind: harness.Negative,
				Requires: []string{"redirectrefs"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasRedirectRefs },
				SkipDetail: "redirectrefs is not advertised",
				Run:        strictRedirectUpdateFailuresRun,
			},
		},
	})
}
