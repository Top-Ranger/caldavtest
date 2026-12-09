package client

import (
	"strings"
	"testing"
)

func TestDigestAuthorization(t *testing.T) {
	challenge := `Digest realm="dav@example.com", nonce="abc123nonce", qop="auth,auth-int", opaque="op"`
	hdr := digestAuthorization("GET", "/dav/", "alice", "secret", challenge)
	for _, want := range []string{
		`Digest username="alice"`,
		`realm="dav@example.com"`,
		`nonce="abc123nonce"`,
		`uri="/dav/"`,
		`qop=auth`,
		`nc=00000001`,
		`response="`,
		`opaque="op"`,
	} {
		if !strings.Contains(hdr, want) {
			t.Errorf("digest header missing %q:\n%s", want, hdr)
		}
	}
}

func TestDigestAuthorizationBadChallenge(t *testing.T) {
	if hdr := digestAuthorization("GET", "/", "u", "p", "Basic realm=\"x\""); hdr != "" {
		t.Errorf("expected empty header for non-digest challenge, got %q", hdr)
	}
}
