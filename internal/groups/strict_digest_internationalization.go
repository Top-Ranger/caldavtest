package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func strictDigestInternationalNonASCII(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] >= 0x80 {
			return true
		}
	}
	return false
}

func strictDigestInternationalForm(user string, hashUsername bool) string {
	if hashUsername {
		return "hashed"
	}
	if strictDigestInternationalNonASCII(user) {
		return "username*"
	}
	return "username"
}

func strictDigestInternationalAlternative(ctx context.Context, t *harness.T, cl *client.Client, request client.Request, mode, label, form string) error {
	authorization, err := cl.DigestAuthorizationForRequestUserhash(request, mode)
	if err != nil {
		return err
	}
	request.RawAuth = authorization
	response, err := cl.Do(ctx, request)
	if err != nil {
		return err
	}
	policy := "invalid"
	if response.Status >= 200 && response.Status < 300 {
		policy = "accepted"
	} else if response.Status >= 400 && response.Status < 500 {
		policy = "rejected"
	}
	t.Notef("19f.14 %s form=%s policy=%s status=%d", label, form, policy, response.Status)
	if policy == "invalid" {
		t.Errorf("19f.14 %s returned HTTP %d, want policy acceptance or appropriate 4xx rejection", label, response.Status)
		return fmt.Errorf("19f.14 %s returned HTTP %d", label, response.Status)
	}
	return nil
}

func strictDigestInternationalRun(ctx context.Context, t *harness.T) error {
	request := strictDigestRequest(t)
	anonymous, err := t.Client.Do(ctx, request)
	if err != nil {
		return err
	}
	if anonymous.Status != http.StatusUnauthorized {
		return harness.NotApplicablef("19f.14 no authentication challenge; unauthenticated PROPFIND status=%d", anonymous.Status)
	}
	charset, userhash, ok := client.DigestChallengeInternationalization(anonymous.Headers.Values("WWW-Authenticate"))
	if !ok {
		return harness.NotApplicablef("19f.14 no usable Digest challenge in %d WWW-Authenticate headers", len(anonymous.Headers.Values("WWW-Authenticate")))
	}
	if charset == "" && userhash == "" {
		return harness.NotApplicablef("19f.14 selected Digest challenge offers no UTF-8 charset or userhash variant")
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
	user, _ := t.Client.Credentials()
	hashUsername := strings.EqualFold(userhash, "true")
	form := strictDigestInternationalForm(user, hashUsername)
	t.Notef("19f.14 default form=%s charset=%q userhash=%q status=%d", form, charset, userhash, response.Status)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19f.14 default internationalized Digest request returned HTTP %d, want 207", response.Status)
		return nil
	}
	if response.DigestError() != "" {
		t.Errorf("19f.14 default internationalized Digest response validation failed: %s", response.DigestError())
		return nil
	}
	alternateForm := strictDigestInternationalForm(user, false)
	if err := strictDigestInternationalAlternative(ctx, t, digestClient, request, "false", "unhashed userhash=false", alternateForm); err != nil {
		return err
	}
	omittedForm := strictDigestInternationalForm(user, hashUsername)
	return strictDigestInternationalAlternative(ctx, t, digestClient, request, "omit", "missing userhash", omittedForm)
}
