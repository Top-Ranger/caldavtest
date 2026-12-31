package groups

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictDigestWriteCounts struct {
	altered  int
	skipped  int
	statuses map[int]int
}

func (c *strictDigestWriteCounts) record(status int) {
	c.altered++
	if c.statuses == nil {
		c.statuses = map[int]int{}
	}
	c.statuses[status]++
}

func strictDigestWriteDiscover(ctx context.Context, t *harness.T) (*client.Client, bool, error) {
	request := strictDigestRequest(t)
	anonymous, err := t.Client.Do(ctx, request)
	if err != nil {
		return nil, false, err
	}
	if anonymous.Status != http.StatusUnauthorized {
		return nil, false, harness.NotApplicablef("19f.13 no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
	}
	challenges := anonymous.Headers.Values("WWW-Authenticate")
	if !client.DigestChallengeSupported(challenges) {
		return nil, false, harness.NotApplicablef("19f.13 no usable Digest challenge in %d WWW-Authenticate headers", len(challenges))
	}
	digestClient, err := strictDigestClient(t)
	if err != nil {
		return nil, false, err
	}
	return digestClient, true, nil
}

func strictDigestWriteRequest(method, path string, body []byte) client.Request {
	return client.Request{
		Method: method,
		Path:   path,
		Body:   body,
		Headers: map[string]string{
			"Content-Type": "text/plain; charset=utf-8",
		},
	}
}

func strictDigestWriteRaw(ctx context.Context, cl *client.Client, req client.Request, alteration, alternateURI string) (*client.Response, error) {
	header := cl.DigestAuthorizationForRequest(req)
	if header == "" {
		return nil, fmt.Errorf("no Digest session for %s %s", req.Method, req.Path)
	}
	altered, err := strictDigestAlterAuthorization(header, alteration, alternateURI)
	if err != nil {
		return nil, err
	}
	req.RawAuth = altered
	return cl.Do(ctx, req)
}

func strictDigestWriteGET(ctx context.Context, cl *client.Client, path string) (*client.Response, error) {
	resp, err := cl.Do(ctx, client.Request{Method: http.MethodGet, Path: path})
	if err != nil {
		return nil, err
	}
	if resp.Status != http.StatusMethodNotAllowed {
		return resp, nil
	}
	return cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: path, Body: propfindProps("<D:resourcetype/>"),
		Headers: map[string]string{"Depth": "0"},
	})
}

func strictDigestWriteExpectMissing(ctx context.Context, t *harness.T, cl *client.Client, label, path string) error {
	resp, err := strictDigestWriteGET(ctx, cl, path)
	if err != nil {
		return err
	}
	if resp.Status != http.StatusNotFound {
		t.Errorf("%s: GET returned HTTP %d, want 404", label, resp.Status)
		return fmt.Errorf("%s target exists after rejected create", label)
	}
	return nil
}

func strictDigestWriteExpectUnchanged(ctx context.Context, t *harness.T, cl *client.Client, label, path string, body []byte, etag string) error {
	resp, err := strictDigestWriteGET(ctx, cl, path)
	if err != nil {
		return err
	}
	if resp.Status != http.StatusOK {
		t.Errorf("%s: GET returned HTTP %d, want 200", label, resp.Status)
		return fmt.Errorf("%s baseline is unavailable", label)
	}
	if !bytes.Equal(resp.Body, body) || resp.Headers.Get("ETag") != etag {
		t.Errorf("%s: stored representation or ETag changed", label)
		return fmt.Errorf("%s changed the baseline", label)
	}
	return nil
}

func strictDigestWriteBaseline(ctx context.Context, cl *client.Client, path string, body []byte) ([]byte, string, error) {
	resp, err := cl.Do(ctx, strictDigestWriteRequest(http.MethodPut, path, body))
	if err != nil {
		return nil, "", err
	}
	if resp.Status != http.StatusOK && resp.Status != http.StatusCreated && resp.Status != http.StatusNoContent {
		switch resp.Status {
		case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
			return nil, "", fmt.Errorf("baseline PUT %s returned HTTP %d: %w", path, resp.Status, fixtures.ErrUnsupported)
		default:
			return nil, "", fmt.Errorf("baseline PUT %s returned HTTP %d", path, resp.Status)
		}
	}
	stored, err := strictDigestWriteGET(ctx, cl, path)
	if err != nil {
		return nil, "", err
	}
	if stored.Status != http.StatusOK {
		return nil, "", fmt.Errorf("baseline GET %s returned HTTP %d", path, stored.Status)
	}
	return stored.Body, stored.Headers.Get("ETag"), nil
}

func strictDigestWriteValidPUT(ctx context.Context, cl *client.Client, path string, body []byte) error {
	stored, _, err := strictDigestWriteBaseline(ctx, cl, path, body)
	if err != nil {
		return err
	}
	if !bytes.Equal(stored, body) {
		return fmt.Errorf("valid PUT %s changed the text representation", path)
	}
	return nil
}

func strictDigestWriteExpect4xx(t *harness.T, label, alteration string, resp *client.Response) bool {
	if resp.Status >= 400 && resp.Status < 500 {
		if alteration == "uri-mismatch" && resp.Status != http.StatusBadRequest {
			t.Notef("19f.13 SHOULD: %s returned HTTP %d, want 400 for uri/request-target mismatch", label, resp.Status)
		}
		return true
	}
	t.Errorf("%s: status %d, want an appropriate 4xx", label, resp.Status)
	return false
}

func strictDigestWriteApplicable(cl *client.Client, alteration string) bool {
	qop, session := cl.DigestAuthorizationFeatures()
	switch alteration {
	case "missing-qop":
		return qop != ""
	case "missing-cnonce", "missing-nc":
		return qop != "" || session
	default:
		return true
	}
}

func strictDigestWritePUT(ctx context.Context, t *harness.T, cl *client.Client, collection string) (*strictDigestWriteCounts, error) {
	counts := &strictDigestWriteCounts{}
	controlPath := fixtures.JoinPath(collection, "valid-control.txt")
	t.Fixtures.Track(controlPath)
	if err := strictDigestWriteValidPUT(ctx, cl, controlPath, []byte("valid-control")); err != nil {
		return counts, err
	}
	rawPath := fixtures.JoinPath(collection, "valid-reordered-control.txt")
	t.Fixtures.Track(rawPath)
	rawRequest := strictDigestWriteRequest(http.MethodPut, rawPath, []byte("valid-reordered-control"))
	rawResponse, err := strictDigestWriteRaw(ctx, cl, rawRequest, "reordered-valid", "")
	if err != nil {
		return counts, err
	}
	if rawResponse.Status < 200 || rawResponse.Status >= 300 {
		return counts, fmt.Errorf("valid reordered raw control returned HTTP %d", rawResponse.Status)
	}
	stored, err := strictDigestWriteGET(ctx, cl, rawPath)
	if err != nil {
		return counts, err
	}
	if stored.Status != http.StatusOK || !bytes.Equal(stored.Body, []byte("valid-reordered-control")) {
		return counts, fmt.Errorf("valid reordered raw control was not stored")
	}
	for _, alteration := range strictDigestAlterationNames {
		for _, overwrite := range []bool{false, true} {
			mode := "create"
			if overwrite {
				mode = "overwrite"
			}
			if !strictDigestWriteApplicable(cl, alteration) {
				counts.skipped++
				continue
			}
			label := "19f.13 PUT " + alteration + " " + mode
			path := fixtures.JoinPath(collection, "altered-"+alteration+"-"+mode+".txt")
			t.Fixtures.Track(path)
			alternate := ""
			if alteration == "uri-mismatch" {
				alternate = fixtures.JoinPath(collection, "uri-mismatch-"+mode+".txt")
				t.Fixtures.Track(alternate)
			}
			var baseline []byte
			baselineETag := ""
			if overwrite {
				baseline, baselineETag, err = strictDigestWriteBaseline(ctx, cl, path, []byte("baseline-"+alteration))
				if err != nil {
					return counts, err
				}
			}
			req := strictDigestWriteRequest(http.MethodPut, path, []byte("altered-"+alteration))
			resp, err := strictDigestWriteRaw(ctx, cl, req, alteration, alternate)
			if err != nil {
				return counts, err
			}
			counts.record(resp.Status)
			valid := strictDigestWriteExpect4xx(t, label, alteration, resp)
			if overwrite {
				err = strictDigestWriteExpectUnchanged(ctx, t, cl, label+" rollback", path, baseline, baselineETag)
			} else {
				err = strictDigestWriteExpectMissing(ctx, t, cl, label+" absent", path)
			}
			if err != nil {
				return counts, err
			}
			if alternate != "" {
				if err := strictDigestWriteExpectMissing(ctx, t, cl, label+" alternate absent", alternate); err != nil {
					return counts, err
				}
			}
			if !valid {
				return counts, fmt.Errorf("%s returned HTTP %d", label, resp.Status)
			}
		}
	}
	finalPath := fixtures.JoinPath(collection, "valid-final-control.txt")
	t.Fixtures.Track(finalPath)
	if err := strictDigestWriteValidPUT(ctx, cl, finalPath, []byte("valid-final-control")); err != nil {
		return counts, err
	}
	return counts, nil
}

type strictDigestWriteMember struct {
	body []byte
	etag string
}

func strictDigestWriteCollectionHref(collection string) string {
	href := fixtures.JoinPath(collection)
	if !strings.HasSuffix(href, "/") {
		href += "/"
	}
	return href
}

func strictDigestWriteSnapshot(ctx context.Context, cl *client.Client, collection string) (map[string]strictDigestWriteMember, error) {
	collectionHref := strictDigestWriteCollectionHref(collection)
	resp, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: collectionHref, Body: propfindProps("<D:resourcetype/>"),
		Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return nil, err
	}
	if resp.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("POST snapshot PROPFIND returned HTTP %d", resp.Status)
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return nil, err
	}
	members := map[string]strictDigestWriteMember{}
	for _, response := range ms.Responses {
		href := strictDefaultCalendarHref(response.Href)
		if href == "" || strings.TrimSuffix(href, "/") == strings.TrimSuffix(collectionHref, "/") || !strings.HasPrefix(href, collectionHref) {
			continue
		}
		stored, err := strictDigestWriteGET(ctx, cl, href)
		if err != nil {
			return nil, err
		}
		if stored.Status != http.StatusOK {
			return nil, fmt.Errorf("POST snapshot GET %s returned HTTP %d", href, stored.Status)
		}
		members[href] = strictDigestWriteMember{body: stored.Body, etag: stored.Headers.Get("ETag")}
	}
	return members, nil
}

func strictDigestWriteChanges(before, after map[string]strictDigestWriteMember) (added, changed, removed []string) {
	for href, afterMember := range after {
		beforeMember, exists := before[href]
		if !exists {
			added = append(added, href)
			continue
		}
		if !bytes.Equal(beforeMember.body, afterMember.body) || beforeMember.etag != afterMember.etag {
			changed = append(changed, href)
		}
	}
	for href := range before {
		if _, exists := after[href]; !exists {
			removed = append(removed, href)
		}
	}
	sort.Strings(added)
	sort.Strings(changed)
	sort.Strings(removed)
	return added, changed, removed
}

func strictDigestWriteTrackMembers(t *harness.T, collection string, members []string) {
	collectionHref := strictDigestWriteCollectionHref(collection)
	for _, href := range members {
		if strings.HasPrefix(href, collectionHref) {
			t.Fixtures.Track(href)
		}
	}
}

func strictDigestWriteExpectSnapshotUnchanged(t *harness.T, label, collection string, before, after map[string]strictDigestWriteMember) error {
	added, changed, removed := strictDigestWriteChanges(before, after)
	strictDigestWriteTrackMembers(t, collection, added)
	if len(added) != 0 || len(changed) != 0 || len(removed) != 0 {
		t.Errorf("%s: collection changed: added=%q changed=%q removed=%q", label, added, changed, removed)
		return fmt.Errorf("%s changed collection state", label)
	}
	return nil
}

func strictDigestWritePOSTControl(ctx context.Context, t *harness.T, cl *client.Client, collection string, body []byte) (bool, error) {
	collectionHref := strictDigestWriteCollectionHref(collection)
	before, err := strictDigestWriteSnapshot(ctx, cl, collection)
	if err != nil {
		return false, err
	}
	resp, err := cl.Do(ctx, strictDigestWriteRequest(http.MethodPost, collectionHref, body))
	if err != nil {
		return false, err
	}
	after, err := strictDigestWriteSnapshot(ctx, cl, collection)
	if err != nil {
		return false, err
	}
	added, changed, removed := strictDigestWriteChanges(before, after)
	strictDigestWriteTrackMembers(t, collection, added)
	if resp.Status < 200 || resp.Status >= 300 {
		if len(added) != 0 || len(changed) != 0 || len(removed) != 0 {
			return false, fmt.Errorf("rejected POST valid control changed state: added=%q changed=%q removed=%q", added, changed, removed)
		}
		if resp.Status == http.StatusUnauthorized || resp.Status >= 500 {
			return false, fmt.Errorf("POST valid control returned HTTP %d", resp.Status)
		}
		t.Notef("19f.13 POST valid control returned HTTP %d; POST alterations not exercised", resp.Status)
		return false, nil
	}
	if len(changed) != 0 || len(removed) != 0 {
		return false, fmt.Errorf("POST valid control changed existing members: changed=%q removed=%q", changed, removed)
	}
	if len(added) == 0 {
		t.Notef("19f.13 POST valid control produced no observable member; POST alterations not exercised")
		return false, nil
	}
	return true, nil
}

func strictDigestWritePOST(ctx context.Context, t *harness.T, cl *client.Client, collection string) error {
	applicable, err := strictDigestWritePOSTControl(ctx, t, cl, collection, []byte("valid-post-control"))
	if err != nil || !applicable {
		return err
	}
	counts := &strictDigestWriteCounts{}
	collectionHref := strictDigestWriteCollectionHref(collection)
	for _, alteration := range strictDigestAlterationNames {
		if !strictDigestWriteApplicable(cl, alteration) {
			counts.skipped++
			continue
		}
		label := "19f.13 POST " + alteration
		alternate := ""
		if alteration == "uri-mismatch" {
			alternate = fixtures.JoinPath(collection, "uri-mismatch-post.txt")
			t.Fixtures.Track(alternate)
		}
		before, err := strictDigestWriteSnapshot(ctx, cl, collection)
		if err != nil {
			return err
		}
		req := strictDigestWriteRequest(http.MethodPost, collectionHref, []byte("altered-"+alteration))
		resp, err := strictDigestWriteRaw(ctx, cl, req, alteration, alternate)
		if err != nil {
			return err
		}
		counts.record(resp.Status)
		valid := strictDigestWriteExpect4xx(t, label, alteration, resp)
		after, err := strictDigestWriteSnapshot(ctx, cl, collection)
		if err != nil {
			return err
		}
		if err := strictDigestWriteExpectSnapshotUnchanged(t, label+" rollback", collection, before, after); err != nil {
			return err
		}
		if alternate != "" {
			if err := strictDigestWriteExpectMissing(ctx, t, cl, label+" alternate absent", alternate); err != nil {
				return err
			}
		}
		if !valid {
			return fmt.Errorf("%s returned HTTP %d", label, resp.Status)
		}
	}
	t.Notef("19f.13 POST altered=%d skipped=%d statuses=%v", counts.altered, counts.skipped, counts.statuses)
	applicable, err = strictDigestWritePOSTControl(ctx, t, cl, collection, []byte("valid-post-final-control"))
	if err != nil {
		return err
	}
	if !applicable {
		return fmt.Errorf("POST final valid control did not produce an observable member")
	}
	return nil
}

func strictDigestAlteredRun(ctx context.Context, t *harness.T) error {
	cl, applicable, err := strictDigestWriteDiscover(ctx, t)
	if err != nil || !applicable {
		return err
	}
	collection := davCol(t, "strict-digest-altered")
	if err := t.Fixtures.MKCOL(ctx, collection); err != nil {
		return err
	}
	counts, err := strictDigestWritePUT(ctx, t, cl, collection)
	t.Notef("19f.13 PUT altered=%d skipped=%d statuses=%v", counts.altered, counts.skipped, counts.statuses)
	if err != nil {
		return err
	}
	postCollection := davCol(t, "strict-digest-altered-post")
	if err := t.Fixtures.MKCOL(ctx, postCollection); err != nil {
		return err
	}
	if err := strictDigestWritePOST(ctx, t, cl, postCollection); err != nil {
		return err
	}
	return nil
}
