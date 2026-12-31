package groups

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/harness"
)

func strictDigestWrongCredentialValue(configured, namespace, label string) string {
	digest := sha256.Sum256([]byte(namespace + "\x00" + label))
	value := "caldavtest-invalid-" + hex.EncodeToString(digest[:8])
	if value == configured {
		value += "-x"
	}
	return value
}

func strictDigestWrongCheck(t *harness.T, label string, response *client.Response) bool {
	challenges := response.Headers.Values("WWW-Authenticate")
	validChallenge := client.DigestChallengeValid(challenges)
	protected := strictDigestDualProtectedData(response, nil)
	t.Notef("19f.15 %s status=%d challenges=%d valid=%t protected-data=%t", label, response.Status, len(challenges), validChallenge, protected)
	valid := true
	if response.Status != http.StatusUnauthorized {
		t.Errorf("19f.15 %s returned HTTP %d, want 401", label, response.Status)
		valid = false
	}
	if !validChallenge {
		t.Errorf("19f.15 %s returned no valid Digest WWW-Authenticate challenge", label)
		valid = false
	}
	if protected {
		t.Errorf("19f.15 %s returned protected data", label)
		valid = false
	}
	return valid
}

func strictDigestWrongRun(ctx context.Context, t *harness.T) error {
	request := strictDigestRequest(t)
	anonymous, err := t.Client.Do(ctx, request)
	if err != nil {
		return err
	}
	if anonymous.Status != http.StatusUnauthorized {
		return harness.NotApplicablef("19f.15 no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
	}
	if !client.DigestChallengeSupported(anonymous.Headers.Values("WWW-Authenticate")) {
		return harness.NotApplicablef("19f.15 no usable Digest challenge in %d WWW-Authenticate headers", len(anonymous.Headers.Values("WWW-Authenticate")))
	}
	configuredUser, configuredPass := t.Client.Credentials()
	profiles := []struct {
		name string
		user string
		pass string
	}{
		{
			name: "wrong-password",
			user: configuredUser,
			pass: strictDigestWrongCredentialValue(configuredPass, t.Fixtures.Namespace, "wrong-password"),
		},
		{
			name: "unknown-user",
			user: strictDigestWrongCredentialValue(configuredUser, t.Fixtures.Namespace, "unknown-user"),
			pass: strictDigestWrongCredentialValue(configuredPass, t.Fixtures.Namespace, "unknown-user-password"),
		},
	}
	for _, profile := range profiles {
		wrongClient, err := client.New(config.ClientConfig{
			Server: t.Client.Base(), User: profile.user, Password: profile.pass, Auth: "digest",
			Insecure: t.Client.Insecure(), Timeout: 30 * time.Second,
		})
		if err != nil {
			return err
		}
		request.NoAuth = false
		response, err := wrongClient.Do(ctx, request)
		if err != nil {
			return err
		}
		if !strictDigestWrongCheck(t, profile.name, response) {
			return fmt.Errorf("19f.15 %s was not rejected correctly", profile.name)
		}
	}
	return nil
}
