package groups

import (
	"bytes"
	"context"
	"fmt"
	"net/http"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictDigestReplayCounts struct {
	accepted int
	rejected int
	skipped  int
	statuses map[int]int
}

func (c *strictDigestReplayCounts) record(status int) string {
	if c.statuses == nil {
		c.statuses = map[int]int{}
	}
	c.statuses[status]++
	switch {
	case status >= 200 && status < 300:
		c.accepted++
		return "accepted"
	case status >= 400 && status < 500:
		c.rejected++
		return "rejected"
	default:
		return "invalid"
	}
}

func strictDigestReplayDiscover(ctx context.Context, t *harness.T) (*client.Client, bool, error) {
	request := strictDigestRequest(t)
	anonymous, err := t.Client.Do(ctx, request)
	if err != nil {
		return nil, false, err
	}
	if anonymous.Status != http.StatusUnauthorized {
		return nil, false, harness.NotApplicablef("19f.13a no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
	}
	challenges := anonymous.Headers.Values("WWW-Authenticate")
	if !client.DigestChallengeSupported(challenges) {
		return nil, false, harness.NotApplicablef("19f.13a no usable Digest challenge in %d WWW-Authenticate headers", len(challenges))
	}
	digestClient, err := strictDigestClient(t)
	if err != nil {
		return nil, false, err
	}
	return digestClient, true, nil
}

func strictDigestReplayAuthorization(cl *client.Client, req client.Request) (string, error) {
	authorization := cl.DigestAuthorizationForRequest(req)
	if authorization == "" {
		return "", fmt.Errorf("no Digest session for %s %s", req.Method, req.Path)
	}
	return authorization, nil
}

func strictDigestReplayPUT(ctx context.Context, t *harness.T, cl *client.Client, collection, qop string) (*strictDigestReplayCounts, error) {
	counts := &strictDigestReplayCounts{}
	for _, variant := range []struct {
		name    string
		changed bool
	}{
		{name: "exact"},
		{name: "changed-body", changed: true},
	} {
		if variant.changed && qop == "auth-int" {
			counts.skipped++
			continue
		}
		label := "19f.13a PUT " + variant.name
		path := fixtures.JoinPath(collection, "replay-"+variant.name+".txt")
		t.Fixtures.Track(path)
		originalBody := []byte("original-" + variant.name)
		original := strictDigestWriteRequest(http.MethodPut, path, originalBody)
		authorization, err := strictDigestReplayAuthorization(cl, original)
		if err != nil {
			return counts, err
		}
		original.RawAuth = authorization
		originalResponse, err := cl.Do(ctx, original)
		if err != nil {
			return counts, err
		}
		if originalResponse.Status < 200 || originalResponse.Status >= 300 {
			return counts, fmt.Errorf("%s original valid request returned HTTP %d", label, originalResponse.Status)
		}
		baseline, err := strictDigestWriteGET(ctx, cl, path)
		if err != nil {
			return counts, err
		}
		if baseline.Status != http.StatusOK || !bytes.Equal(baseline.Body, originalBody) {
			t.Errorf("%s original valid request was not stored", label)
			return counts, fmt.Errorf("%s original valid request was not stored", label)
		}
		replayBody := originalBody
		if variant.changed {
			replayBody = []byte("counterfeit-" + variant.name)
		}
		replay := strictDigestWriteRequest(http.MethodPut, path, replayBody)
		replay.RawAuth = authorization
		response, err := cl.Do(ctx, replay)
		if err != nil {
			return counts, err
		}
		policy := counts.record(response.Status)
		t.Notef("%s replay %s with HTTP %d", label, policy, response.Status)
		stored, err := strictDigestWriteGET(ctx, cl, path)
		if err != nil {
			return counts, err
		}
		if stored.Status != http.StatusOK {
			t.Errorf("%s replay target returned HTTP %d", label, stored.Status)
			return counts, fmt.Errorf("%s replay target returned HTTP %d", label, stored.Status)
		}
		switch policy {
		case "accepted":
			if variant.changed && bytes.Equal(stored.Body, baseline.Body) && stored.Headers.Get("ETag") == baseline.Headers.Get("ETag") {
				t.Notef("%s accepted replay left the representation unchanged", label)
				break
			}
			if !bytes.Equal(stored.Body, replayBody) {
				t.Errorf("%s accepted replay stored an unexpected representation", label)
				return counts, fmt.Errorf("%s accepted replay stored an unexpected representation", label)
			}
		case "rejected":
			if !bytes.Equal(stored.Body, baseline.Body) || stored.Headers.Get("ETag") != baseline.Headers.Get("ETag") {
				t.Errorf("%s rejected replay changed the stored representation or ETag", label)
				return counts, fmt.Errorf("%s rejected replay changed the baseline", label)
			}
		default:
			t.Errorf("%s replay returned HTTP %d, want 2xx policy acceptance or appropriate 4xx rejection", label, response.Status)
			return counts, fmt.Errorf("%s replay returned HTTP %d", label, response.Status)
		}
	}
	return counts, nil
}

func strictDigestReplayTrackLocation(t *harness.T, response *client.Response) {
	if location := response.Headers.Get("Location"); location != "" {
		t.Fixtures.Track(strictDefaultCalendarRequestPath(location))
	}
}

func strictDigestReplayPOSTControl(ctx context.Context, t *harness.T, cl *client.Client, collection string, body []byte, final bool) (bool, error) {
	collectionHref := strictDigestWriteCollectionHref(collection)
	before, err := strictDigestWriteSnapshot(ctx, cl, collection)
	if err != nil {
		return false, err
	}
	response, err := cl.Do(ctx, strictDigestWriteRequest(http.MethodPost, collectionHref, body))
	if err != nil {
		return false, err
	}
	strictDigestReplayTrackLocation(t, response)
	after, err := strictDigestWriteSnapshot(ctx, cl, collection)
	if err != nil {
		return false, err
	}
	added, changed, removed := strictDigestWriteChanges(before, after)
	strictDigestWriteTrackMembers(t, collection, added)
	if response.Status < 200 || response.Status >= 300 {
		if len(added) != 0 || len(changed) != 0 || len(removed) != 0 {
			return false, fmt.Errorf("19f.13a rejected POST control changed state: added=%q changed=%q removed=%q", added, changed, removed)
		}
		if response.Status == http.StatusUnauthorized || response.Status >= 500 {
			return false, fmt.Errorf("19f.13a POST control returned HTTP %d", response.Status)
		}
		t.Notef("19f.13a POST control returned HTTP %d; POST replay not exercised", response.Status)
		return false, nil
	}
	if len(changed) != 0 || len(removed) != 0 {
		return false, fmt.Errorf("19f.13a POST control changed existing members: changed=%q removed=%q", changed, removed)
	}
	if len(added) == 0 {
		if final {
			return false, fmt.Errorf("19f.13a final POST control produced no observable member")
		}
		t.Notef("19f.13a POST control produced no observable member; POST replay not exercised")
		return false, nil
	}
	if len(added) != 1 || !bytes.Equal(after[added[0]].body, body) {
		return false, fmt.Errorf("19f.13a POST control did not add exactly one expected member: added=%q", added)
	}
	return true, nil
}

func strictDigestReplayExpectPOSTState(t *harness.T, label, policy string, members map[string]strictDigestWriteMember, added, changed, removed []string, replayBody []byte) error {
	if policy == "rejected" {
		if len(added) != 0 || len(changed) != 0 || len(removed) != 0 {
			t.Errorf("%s rejected replay changed collection state: added=%q changed=%q removed=%q", label, added, changed, removed)
			return fmt.Errorf("%s rejected replay changed collection state", label)
		}
		return nil
	}
	if policy == "accepted" {
		if len(added) == 0 && len(changed) == 0 && len(removed) == 0 {
			t.Notef("%s accepted replay left the collection unchanged", label)
			return nil
		}
		if len(added) != 1 || len(changed) != 0 || len(removed) != 0 || !bytes.Equal(members[added[0]].body, replayBody) {
			t.Errorf("%s accepted replay had unexpected collection state: added=%q changed=%q removed=%q", label, added, changed, removed)
			return fmt.Errorf("%s accepted replay had unexpected collection state", label)
		}
		return nil
	}
	return fmt.Errorf("%s replay returned an invalid policy status", label)
}

func strictDigestReplayPOST(ctx context.Context, t *harness.T, cl *client.Client, collection, qop string) (*strictDigestReplayCounts, bool, error) {
	counts := &strictDigestReplayCounts{}
	applicable, err := strictDigestReplayPOSTControl(ctx, t, cl, collection, []byte("valid-post-control"), false)
	if err != nil || !applicable {
		return counts, false, err
	}
	collectionHref := strictDigestWriteCollectionHref(collection)
	for _, variant := range []struct {
		name    string
		changed bool
	}{
		{name: "exact"},
		{name: "changed-body", changed: true},
	} {
		if variant.changed && qop == "auth-int" {
			counts.skipped++
			continue
		}
		label := "19f.13a POST " + variant.name
		beforeOriginal, err := strictDigestWriteSnapshot(ctx, cl, collection)
		if err != nil {
			return counts, true, err
		}
		originalBody := []byte("original-post-" + variant.name)
		original := strictDigestWriteRequest(http.MethodPost, collectionHref, originalBody)
		authorization, err := strictDigestReplayAuthorization(cl, original)
		if err != nil {
			return counts, true, err
		}
		original.RawAuth = authorization
		originalResponse, err := cl.Do(ctx, original)
		if err != nil {
			return counts, true, err
		}
		strictDigestReplayTrackLocation(t, originalResponse)
		afterOriginal, err := strictDigestWriteSnapshot(ctx, cl, collection)
		if err != nil {
			return counts, true, err
		}
		added, changed, removed := strictDigestWriteChanges(beforeOriginal, afterOriginal)
		strictDigestWriteTrackMembers(t, collection, added)
		if originalResponse.Status < 200 || originalResponse.Status >= 300 || len(added) != 1 || len(changed) != 0 || len(removed) != 0 {
			t.Errorf("%s original valid request had status %d and collection changes added=%q changed=%q removed=%q", label, originalResponse.Status, added, changed, removed)
			return counts, true, fmt.Errorf("%s original valid request was not observable", label)
		}
		if !bytes.Equal(afterOriginal[added[0]].body, originalBody) {
			t.Errorf("%s original valid request stored an unexpected member body", label)
			return counts, true, fmt.Errorf("%s original valid request stored an unexpected member body", label)
		}
		replayBody := originalBody
		if variant.changed {
			replayBody = []byte("counterfeit-post-" + variant.name)
		}
		replay := strictDigestWriteRequest(http.MethodPost, collectionHref, replayBody)
		replay.RawAuth = authorization
		response, err := cl.Do(ctx, replay)
		if err != nil {
			return counts, true, err
		}
		strictDigestReplayTrackLocation(t, response)
		policy := counts.record(response.Status)
		t.Notef("%s replay %s with HTTP %d", label, policy, response.Status)
		afterReplay, err := strictDigestWriteSnapshot(ctx, cl, collection)
		if err != nil {
			return counts, true, err
		}
		added, changed, removed = strictDigestWriteChanges(afterOriginal, afterReplay)
		strictDigestWriteTrackMembers(t, collection, added)
		if policy == "invalid" {
			t.Errorf("%s replay returned HTTP %d, want 2xx policy acceptance or appropriate 4xx rejection", label, response.Status)
		}
		if err := strictDigestReplayExpectPOSTState(t, label, policy, afterReplay, added, changed, removed, replayBody); err != nil {
			if policy == "invalid" {
				return counts, true, fmt.Errorf("%s replay returned HTTP %d", label, response.Status)
			}
			return counts, true, err
		}
	}
	applicable, err = strictDigestReplayPOSTControl(ctx, t, cl, collection, []byte("valid-post-final-control"), true)
	if err != nil {
		return counts, true, err
	}
	if !applicable {
		return counts, true, fmt.Errorf("19f.13a final POST control was not applicable")
	}
	return counts, true, nil
}

func strictDigestReplayRun(ctx context.Context, t *harness.T) error {
	cl, applicable, err := strictDigestReplayDiscover(ctx, t)
	if err != nil || !applicable {
		return err
	}
	collection := davCol(t, "strict-digest-replay")
	if err := t.Fixtures.MKCOL(ctx, collection); err != nil {
		return err
	}
	controlPath := fixtures.JoinPath(collection, "valid-control.txt")
	t.Fixtures.Track(controlPath)
	if err := strictDigestWriteValidPUT(ctx, cl, controlPath, []byte("valid-control")); err != nil {
		return err
	}
	qop, session := cl.DigestAuthorizationFeatures()
	hasNonceCount := qop != "" || session
	if !hasNonceCount {
		t.Notef("19f.13a legacy session has no nonce count; old-authorization PUT replay remains applicable")
	}
	putCounts, err := strictDigestReplayPUT(ctx, t, cl, collection, qop)
	t.Notef("19f.13a PUT accepted=%d rejected=%d skipped=%d statuses=%v", putCounts.accepted, putCounts.rejected, putCounts.skipped, putCounts.statuses)
	if err != nil {
		return err
	}
	if !hasNonceCount {
		t.Notef("19f.13a POST replay not exercised without a nonce count to distinguish fresh controls from replays")
		return nil
	}
	postCollection := davCol(t, "strict-digest-replay-post")
	if err := t.Fixtures.MKCOL(ctx, postCollection); err != nil {
		return err
	}
	postCounts, exercised, err := strictDigestReplayPOST(ctx, t, cl, postCollection, qop)
	if exercised || err != nil {
		t.Notef("19f.13a POST accepted=%d rejected=%d skipped=%d statuses=%v", postCounts.accepted, postCounts.rejected, postCounts.skipped, postCounts.statuses)
	}
	return err
}
