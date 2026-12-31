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
		return harness.NotApplicablef("19f.11 no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
	}
	challenges := anonymous.Headers.Values("WWW-Authenticate")
	if !client.DigestChallengeSupported(challenges) {
		return harness.NotApplicablef("19f.11 no usable Digest challenge in %d WWW-Authenticate headers", len(challenges))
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
		return harness.NotApplicablef("19f.12 no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
	}
	challenges := anonymous.Headers.Values("WWW-Authenticate")
	if !client.DigestChallengeSupported(challenges) {
		return harness.NotApplicablef("19f.12 no usable Digest challenge in %d WWW-Authenticate headers", len(challenges))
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
		authenticationInfo += len(response.AuthenticationInfoValues())
		if response.Status != http.StatusMultiStatus {
			t.Errorf("19f.12 authenticated PROPFIND %d status=%d, want 207", attempt, response.Status)
			return nil
		}
	}
	t.Notef("19f.12 completed 3 authenticated PROPFINDs; Authentication-Info headers=%d", authenticationInfo)
	return nil
}

func strictDigestAuthenticationInfoRun(ctx context.Context, t *harness.T) error {
	request := strictDigestRequest(t)
	anonymous, err := t.Client.Do(ctx, request)
	if err != nil {
		return err
	}
	if anonymous.Status != http.StatusUnauthorized {
		return harness.NotApplicablef("19f.12a no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
	}
	challenges := anonymous.Headers.Values("WWW-Authenticate")
	if !client.DigestChallengeSupported(challenges) {
		return harness.NotApplicablef("19f.12a no usable Digest challenge in %d WWW-Authenticate headers", len(challenges))
	}
	digestClient, err := strictDigestClient(t)
	if err != nil {
		return err
	}
	request.NoAuth = false
	authenticationInfo := 0
	warnings := 0
	for attempt := 1; attempt <= 2; attempt++ {
		response, err := digestClient.Do(ctx, request)
		if err != nil {
			return err
		}
		if response.Status != http.StatusMultiStatus {
			t.Errorf("19f.12a authenticated PROPFIND %d status=%d, want 207", attempt, response.Status)
			return nil
		}
		authenticationInfo += len(response.AuthenticationInfoValues())
		if validationError := response.DigestError(); validationError != "" {
			t.Errorf("19f.12a authenticated PROPFIND %d: %s", attempt, validationError)
			return nil
		}
		if warning := response.DigestWarning(); warning != "" {
			warnings++
			t.Notef("19f.12a SHOULD: authenticated PROPFIND %d %s", attempt, warning)
		}
	}
	if authenticationInfo == 0 {
		t.Notef("19f.12a optional Authentication-Info not emitted across 2 authenticated PROPFINDs")
		return nil
	}
	t.Notef("19f.12a validated %d Authentication-Info headers across 2 authenticated PROPFINDs; qop warnings=%d", authenticationInfo, warnings)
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
			{
				ID: "19f.12a-digest-authentication-info", Group: "strict-digest", Kind: harness.Positive,
				Run: strictDigestAuthenticationInfoRun,
			},
			{
				ID: "19f.13-digest-altered-write-fields", Group: "strict-digest", Kind: harness.Negative,
				Run: strictDigestAlteredRun,
			},
			{
				ID: "19f.13a-digest-authorization-replay", Group: "strict-digest", Kind: harness.Negative,
				Run: strictDigestReplayRun,
			},
			{
				ID: "19f.14-digest-internationalization", Group: "strict-digest", Kind: harness.Positive,
				Run: strictDigestInternationalRun,
			},
			{
				ID: "19f.14a-digest-duplicate-usernames", Group: "strict-digest", Kind: harness.Negative,
				Run: strictDigestDualRun,
			},
			{
				ID: "19f.15-digest-wrong-credentials", Group: "strict-digest", Kind: harness.Negative,
				Run: strictDigestWrongRun,
			},
		},
	})
}
