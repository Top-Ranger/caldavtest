package groups

import (
	"context"
	"net/http"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/harness"
)

func strictDigestRequest(t *harness.T) client.Request {
	return client.Request{
		Method: "PROPFIND",
		Path:   strictDefaultCalendarRequestPath(davBase(t)),
		Body:   propfindProps("<D:current-user-principal/>"),
		Headers: map[string]string{
			"Depth": "0",
		},
		NoAuth: true,
	}
}

func strictDigestClient(t *harness.T) (*client.Client, error) {
	user, pass := t.Client.Credentials()
	return client.New(config.ClientConfig{
		Server:   t.Client.Base(),
		User:     user,
		Password: pass,
		Auth:     "digest",
		Insecure: t.Client.Insecure(),
		Timeout:  30 * time.Second,
	})
}

func strictDigestRun(ctx context.Context, t *harness.T) error {
	request := strictDigestRequest(t)
	anonymous, err := t.Client.Do(ctx, request)
	if err != nil {
		return err
	}
	if anonymous.Status != http.StatusUnauthorized {
		t.Notef("19f.11 no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
		return nil
	}
	challenges := anonymous.Headers.Values("WWW-Authenticate")
	if !client.DigestChallengeSupported(challenges) {
		t.Notef("19f.11 no usable Digest challenge in %d WWW-Authenticate headers", len(challenges))
		return nil
	}
	digestClient, err := strictDigestClient(t)
	if err != nil {
		return err
	}
	request.NoAuth = false
	response, err := digestClient.Do(ctx, request)
	if err != nil {
		return err
	}
	if response.Status == http.StatusUnauthorized {
		t.Errorf("19f.11 Digest negotiation was rejected after a supported challenge")
		return nil
	}
	t.Notef("19f.11 Digest negotiation completed with status=%d", response.Status)
	return nil
}

func strictDigestSessionRun(ctx context.Context, t *harness.T) error {
	request := strictDigestRequest(t)
	anonymous, err := t.Client.Do(ctx, request)
	if err != nil {
		return err
	}
	if anonymous.Status != http.StatusUnauthorized {
		t.Notef("19f.12 no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
		return nil
	}
	challenges := anonymous.Headers.Values("WWW-Authenticate")
	if !client.DigestChallengeSupported(challenges) {
		t.Notef("19f.12 no usable Digest challenge in %d WWW-Authenticate headers", len(challenges))
		return nil
	}
	digestClient, err := strictDigestClient(t)
	if err != nil {
		return err
	}
	request.NoAuth = false
	authenticationInfo := 0
	for attempt := 1; attempt <= 3; attempt++ {
		response, err := digestClient.Do(ctx, request)
		if err != nil {
			return err
		}
		authenticationInfo += len(response.Headers.Values("Authentication-Info"))
		if response.Status != http.StatusMultiStatus {
			t.Errorf("19f.12 authenticated PROPFIND %d status=%d, want 207", attempt, response.Status)
			return nil
		}
	}
	t.Notef("19f.12 completed 3 authenticated PROPFINDs; Authentication-Info headers=%d", authenticationInfo)
	return nil
}

func registerStrictDigest(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-digest",
		Cases: []harness.Case{
			{
				ID: "19f.11-digest-algorithm-negotiation", Group: "strict-digest", Kind: harness.Positive,
				Run: strictDigestRun,
			},
			{
				ID: "19f.12-digest-nonce-session", Group: "strict-digest", Kind: harness.Positive,
				Run: strictDigestSessionRun,
			},
		},
	})
}
