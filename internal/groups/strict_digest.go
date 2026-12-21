package groups

import (
	"context"
	"net/http"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/harness"
)

func strictDigestRun(ctx context.Context, t *harness.T) error {
	path := strictDefaultCalendarRequestPath(davBase(t))
	request := client.Request{
		Method: "PROPFIND",
		Path:   path,
		Body:   propfindProps("<D:current-user-principal/>"),
		Headers: map[string]string{
			"Depth": "0",
		},
		NoAuth: true,
	}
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
	user, pass := t.Client.Credentials()
	digestClient, err := client.New(config.ClientConfig{
		Server:   t.Client.Base(),
		User:     user,
		Password: pass,
		Auth:     "digest",
		Insecure: t.Client.Insecure(),
		Timeout:  30 * time.Second,
	})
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

func registerStrictDigest(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-digest",
		Cases: []harness.Case{
			{
				ID: "19f.11-digest-algorithm-negotiation", Group: "strict-digest", Kind: harness.Positive,
				Run: strictDigestRun,
			},
		},
	})
}
