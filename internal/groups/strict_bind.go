package groups

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictBindState struct {
	id   string
	body []byte
}

func strictBindXMLEscape(value string) string {
	var buffer bytes.Buffer
	_ = xml.EscapeText(&buffer, []byte(value))
	return buffer.String()
}

func strictBindRequest(ctx context.Context, t *harness.T, method, path string, body []byte) (*client.Response, error) {
	headers := map[string]string{"DAV": "bind"}
	if method == "PROPFIND" {
		headers["Depth"] = "0"
	}
	if method == "BIND" || method == "REBIND" {
		headers["Overwrite"] = "F"
	}
	if body != nil {
		headers["Content-Type"] = "application/xml; charset=utf-8"
	}
	return t.Fixtures.Request(ctx, method, path, body, headers)
}

func strictBindOptions(ctx context.Context, t *harness.T, path string) (bool, error) {
	response, err := t.Fixtures.Options(ctx, path)
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, "19g.3 OPTIONS "+path, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("19g.3 OPTIONS %s returned HTTP %d, want 2xx", path, response.Status)
		return false, fmt.Errorf("19g.3 OPTIONS %s returned HTTP %d", path, response.Status)
	}
	return strictHeaderToken(response.Headers, "DAV", "bind"), nil
}

func strictBindPut(ctx context.Context, t *harness.T, path string, body []byte, create bool) error {
	t.Fixtures.Track(path)
	response, err := t.Fixtures.Request(ctx, http.MethodPut, path, body, map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.3 PUT "+path, response)
	if create && response.Status == http.StatusCreated || !create && (response.Status == http.StatusOK || response.Status == http.StatusNoContent) {
		return nil
	}
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		return fmt.Errorf("19g.3 fixture PUT %s returned HTTP %d: %w", path, response.Status, fixtures.ErrUnsupported)
	default:
		t.Errorf("19g.3 PUT %s returned HTTP %d, want %s", path, response.Status, map[bool]string{true: "201", false: "200 or 204"}[create])
		return fmt.Errorf("19g.3 PUT %s returned HTTP %d", path, response.Status)
	}
}

func strictBindDelete(ctx context.Context, t *harness.T, path string) error {
	response, err := t.Fixtures.Request(ctx, http.MethodDelete, path, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.3 DELETE "+path, response)
	if response.Status != http.StatusOK && response.Status != http.StatusAccepted && response.Status != http.StatusNoContent {
		t.Errorf("19g.3 DELETE %s returned HTTP %d, want 200, 202, or 204", path, response.Status)
		return fmt.Errorf("19g.3 DELETE %s returned HTTP %d", path, response.Status)
	}
	return nil
}

func strictBindChange(ctx context.Context, t *harness.T, method, collection, segment, source string) error {
	destination := collection + "/" + segment
	t.Fixtures.Track(destination)
	var body []byte
	switch method {
	case "BIND":
		body = []byte(`<?xml version="1.0"?><D:bind xmlns:D="DAV:"><D:segment>` + strictBindXMLEscape(segment) + `</D:segment><D:href>` + strictBindXMLEscape("/"+strings.TrimPrefix(source, "/")) + `</D:href></D:bind>`)
	case "REBIND":
		body = []byte(`<?xml version="1.0"?><D:rebind xmlns:D="DAV:"><D:segment>` + strictBindXMLEscape(segment) + `</D:segment><D:href>` + strictBindXMLEscape("/"+strings.TrimPrefix(source, "/")) + `</D:href></D:rebind>`)
	default:
		return fmt.Errorf("19g.3 unsupported binding method %s", method)
	}
	response, err := strictBindRequest(ctx, t, method, collection, body)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.3 "+method+" "+destination, response)
	if response.Status != http.StatusCreated {
		t.Errorf("19g.3 %s %s returned HTTP %d, want 201 for a new binding", method, destination, response.Status)
		return fmt.Errorf("19g.3 %s %s returned HTTP %d", method, destination, response.Status)
	}
	return nil
}

func strictBindUnbind(ctx context.Context, t *harness.T, collection, segment string) error {
	body := []byte(`<?xml version="1.0"?><D:unbind xmlns:D="DAV:"><D:segment>` + strictBindXMLEscape(segment) + `</D:segment></D:unbind>`)
	response, err := strictBindRequest(ctx, t, "UNBIND", collection, body)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.3 UNBIND "+collection+"/"+segment, response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("19g.3 UNBIND %s/%s returned HTTP %d, want 200 or 204", collection, segment, response.Status)
		return fmt.Errorf("19g.3 UNBIND %s/%s returned HTTP %d", collection, segment, response.Status)
	}
	return nil
}

func strictBindResourceID(ctx context.Context, t *harness.T, path string) (string, error) {
	body := dav.PropfindBody(false, "<D:resource-id/>")
	response, err := strictBindRequest(ctx, t, "PROPFIND", path, body)
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, "19g.3 PROPFIND resource-id "+path, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19g.3 PROPFIND %s returned HTTP %d, want 207", path, response.Status)
		return "", fmt.Errorf("19g.3 PROPFIND %s returned HTTP %d", path, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("19g.3 PROPFIND %s returned malformed XML: %v", path, err)
		return "", fmt.Errorf("19g.3 PROPFIND %s returned malformed XML: %w", path, err)
	}
	responseNode := strictXMLResponse(root, "/"+path)
	if responseNode == nil {
		t.Errorf("19g.3 PROPFIND %s omitted its response", path)
		return "", fmt.Errorf("19g.3 PROPFIND %s omitted its response", path)
	}
	property := strictXMLProperty(responseNode, davNamespace, "resource-id", http.StatusOK)
	if property == nil {
		t.Errorf("19g.3 PROPFIND %s omitted successful DAV:resource-id", path)
		return "", fmt.Errorf("19g.3 PROPFIND %s omitted successful DAV:resource-id", path)
	}
	hrefs := strictXMLChildren(property, davNamespace, "href")
	if len(hrefs) != 1 {
		t.Errorf("19g.3 DAV:resource-id on %s has %d href children, want 1", path, len(hrefs))
		return "", fmt.Errorf("19g.3 DAV:resource-id on %s has %d href children", path, len(hrefs))
	}
	identifier := strictXMLText(hrefs[0])
	parsed, parseErr := url.Parse(identifier)
	if identifier == "" || parseErr != nil || !parsed.IsAbs() || parsed.Scheme == "" || strings.ContainsAny(identifier, " \t\r\n") {
		t.Errorf("19g.3 DAV:resource-id on %s = %q, want an absolute URI", path, identifier)
		return "", fmt.Errorf("19g.3 DAV:resource-id on %s is not an absolute URI", path)
	}
	return identifier, nil
}

func strictBindReadState(ctx context.Context, t *harness.T, path string) (strictBindState, error) {
	identifier, err := strictBindResourceID(ctx, t, path)
	if err != nil {
		return strictBindState{}, err
	}
	response, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictBindState{}, err
	}
	strictNoteStatus(t, "19g.3 GET "+path, response)
	if response.Status != http.StatusOK {
		t.Errorf("19g.3 GET %s returned HTTP %d, want 200", path, response.Status)
		return strictBindState{}, fmt.Errorf("19g.3 GET %s returned HTTP %d", path, response.Status)
	}
	return strictBindState{id: identifier, body: append([]byte(nil), response.Body...)}, nil
}

func strictBindExpectState(ctx context.Context, t *harness.T, path string, want strictBindState, label string) error {
	got, err := strictBindReadState(ctx, t, path)
	if err != nil {
		return fmt.Errorf("19g.3 %s: %w", label, err)
	}
	if got.id != want.id {
		t.Errorf("19g.3 %s resource-id = %q, want %q", label, got.id, want.id)
		return fmt.Errorf("19g.3 %s changed resource identity", label)
	}
	if !bytes.Equal(got.body, want.body) {
		t.Errorf("19g.3 %s content differs from the reference binding", label)
		return fmt.Errorf("19g.3 %s changed content", label)
	}
	return nil
}

func strictBindExpectMissing(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.3 "+label+" GET "+path, response)
	if response.Status != http.StatusNotFound {
		t.Errorf("19g.3 %s GET %s returned HTTP %d, want 404", label, path, response.Status)
		return fmt.Errorf("19g.3 %s remains visible", label)
	}
	return nil
}

func strictBindFreshID(t *harness.T, seen map[string]string, identifier, path, label string) error {
	if previous, ok := seen[identifier]; ok {
		t.Errorf("19g.3 %s reused DAV:resource-id %q from %s", label, identifier, previous)
		return fmt.Errorf("19g.3 %s reused a resource identifier", label)
	}
	seen[identifier] = path
	return nil
}

func strictBindRun(ctx context.Context, t *harness.T) error {
	source := davCol(t, "strict-bind-source")
	destination := davCol(t, "strict-bind-destination")
	for _, collection := range []string{source, destination} {
		if err := t.Fixtures.MKCOL(ctx, collection); err != nil {
			return err
		}
	}
	for _, collection := range []string{source, destination} {
		advertised, err := strictBindOptions(ctx, t, collection)
		if err != nil {
			return err
		}
		if !advertised {
			return harness.NotApplicablef("19g.3 OPTIONS %s does not advertise DAV: bind", collection)
		}
	}
	originalPath := source + "/original.txt"
	originalBody := []byte("bind-original-v1\n")
	if err := strictBindPut(ctx, t, originalPath, originalBody, true); err != nil {
		return err
	}
	original, err := strictBindReadState(ctx, t, originalPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(original.body, originalBody) {
		t.Errorf("19g.3 original content = %q, want %q", original.body, originalBody)
		return fmt.Errorf("19g.3 original content was not stored")
	}
	seen := map[string]string{original.id: originalPath}
	siblingPath := source + "/sibling.txt"
	siblingBody := []byte("bind-sibling\n")
	if err := strictBindPut(ctx, t, siblingPath, siblingBody, true); err != nil {
		return err
	}
	sibling, err := strictBindReadState(ctx, t, siblingPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(sibling.body, siblingBody) {
		t.Errorf("19g.3 sibling content = %q, want %q", sibling.body, siblingBody)
		return fmt.Errorf("19g.3 sibling content was not stored")
	}
	if err := strictBindFreshID(t, seen, sibling.id, siblingPath, "new sibling"); err != nil {
		return err
	}
	aliasPath := source + "/alias.txt"
	if err := strictBindChange(ctx, t, "BIND", source, "alias.txt", originalPath); err != nil {
		return err
	}
	if err := strictBindExpectState(ctx, t, aliasPath, original, "initial alias"); err != nil {
		return err
	}
	otherPath := destination + "/other.txt"
	if err := strictBindChange(ctx, t, "BIND", destination, "other.txt", originalPath); err != nil {
		return err
	}
	if err := strictBindExpectState(ctx, t, otherPath, original, "second alias"); err != nil {
		return err
	}
	movedPath := destination + "/moved.txt"
	if err := strictBindChange(ctx, t, "REBIND", destination, "moved.txt", aliasPath); err != nil {
		return err
	}
	if err := strictBindExpectMissing(ctx, t, aliasPath, "REBIND old alias"); err != nil {
		return err
	}
	for _, item := range []struct {
		path  string
		want  strictBindState
		label string
	}{{movedPath, original, "REBIND new alias"}, {originalPath, original, "original after REBIND"}, {otherPath, original, "other alias after REBIND"}, {siblingPath, sibling, "sibling after REBIND"}} {
		if err := strictBindExpectState(ctx, t, item.path, item.want, item.label); err != nil {
			return err
		}
	}
	updatedBody := []byte("bind-original-v2-through-alias\n")
	if err := strictBindPut(ctx, t, movedPath, updatedBody, false); err != nil {
		return err
	}
	updated := strictBindState{id: original.id, body: updatedBody}
	for _, item := range []struct {
		path  string
		label string
	}{{movedPath, "updated alias"}, {originalPath, "original after alias update"}, {otherPath, "other alias after update"}} {
		if err := strictBindExpectState(ctx, t, item.path, updated, item.label); err != nil {
			return err
		}
	}
	if err := strictBindExpectState(ctx, t, siblingPath, sibling, "sibling after alias update"); err != nil {
		return err
	}
	if err := strictBindUnbind(ctx, t, destination, "other.txt"); err != nil {
		return err
	}
	if err := strictBindExpectMissing(ctx, t, otherPath, "UNBIND alias"); err != nil {
		return err
	}
	for _, item := range []struct {
		path  string
		want  strictBindState
		label string
	}{{originalPath, updated, "underlying resource after UNBIND"}, {movedPath, updated, "remaining alias after UNBIND"}, {siblingPath, sibling, "sibling after UNBIND"}} {
		if err := strictBindExpectState(ctx, t, item.path, item.want, item.label); err != nil {
			return err
		}
	}
	freshPath := source + "/fresh.txt"
	freshBody := append([]byte(nil), updatedBody...)
	if err := strictBindPut(ctx, t, freshPath, freshBody, true); err != nil {
		return err
	}
	fresh, err := strictBindReadState(ctx, t, freshPath)
	if err != nil {
		return err
	}
	if !bytes.Equal(fresh.body, freshBody) {
		t.Errorf("19g.3 fresh resource content = %q, want %q", fresh.body, freshBody)
		return fmt.Errorf("19g.3 fresh resource content was not stored")
	}
	if err := strictBindFreshID(t, seen, fresh.id, freshPath, "fresh resource with identical content"); err != nil {
		return err
	}
	ephemeralPath := source + "/ephemeral.txt"
	ephemeralBody := []byte("bind-ephemeral\n")
	if err := strictBindPut(ctx, t, ephemeralPath, ephemeralBody, true); err != nil {
		return err
	}
	ephemeral, err := strictBindReadState(ctx, t, ephemeralPath)
	if err != nil {
		return err
	}
	if err := strictBindFreshID(t, seen, ephemeral.id, ephemeralPath, "ephemeral resource"); err != nil {
		return err
	}
	if err := strictBindDelete(ctx, t, ephemeralPath); err != nil {
		return err
	}
	if err := strictBindExpectMissing(ctx, t, ephemeralPath, "deleted resource"); err != nil {
		return err
	}
	laterPath := ephemeralPath
	if err := strictBindPut(ctx, t, laterPath, ephemeralBody, true); err != nil {
		return err
	}
	later, err := strictBindReadState(ctx, t, laterPath)
	if err != nil {
		return err
	}
	if err := strictBindFreshID(t, seen, later.id, laterPath, "resource created after DELETE"); err != nil {
		return err
	}
	return nil
}

func registerStrictBind(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-bind",
		Cases: []harness.Case{
			{
				ID: "19g.3-bind-resource-identity", Group: "strict-bind", Kind: harness.Positive,
				Requires: []string{"bind"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasBind },
				SkipDetail: "bind is not advertised",
				Run:        strictBindRun,
			},
		},
	})
}
