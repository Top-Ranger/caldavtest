package groups

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictDigestWrongFake struct {
	mu                  sync.Mutex
	challenges          []string
	anonymousStatus     int
	basicStatus         int
	digestStatus        int
	digestChallenges    []string
	omitDigestChallenge bool
	staleFirst          bool
	staleAlways         bool
	protectedDigestBody bool
	exchanges           []strictDigestExchange
	digestUsers         []string
	configuredResponses int
	digestRequests      int
}

func strictDigestWrongHash(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func (f *strictDigestWrongFake) configuredResponse(r *http.Request, parameters map[string]string) bool {
	if parameters["username"] != "alice" || parameters["qop"] != "auth" {
		return false
	}
	ha1 := strictDigestWrongHash("alice:dav@example.com:secret")
	ha2 := strictDigestWrongHash(r.Method + ":" + parameters["uri"])
	expected := strictDigestWrongHash(ha1 + ":" + parameters["nonce"] + ":" + parameters["nc"] + ":" + parameters["cnonce"] + ":auth:" + ha2)
	return subtle.ConstantTimeCompare([]byte(parameters["response"]), []byte(expected)) == 1
}

func (f *strictDigestWrongFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	authorization := r.Header.Get("Authorization")
	scheme := "none"
	switch {
	case strings.HasPrefix(authorization, "Basic "):
		scheme = "basic"
	case strings.HasPrefix(authorization, "Digest "):
		scheme = "digest"
	case authorization != "":
		scheme = "other"
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	exchange := strictDigestExchange{method: r.Method, path: r.URL.Path, scheme: scheme, depth: r.Header.Get("Depth"), body: string(body)}
	status := http.StatusUnauthorized
	challenges := f.challenges
	if scheme == "digest" {
		parameters := strictDigestSessionParameters(authorization)
		exchange.authorization = authorization
		f.digestUsers = append(f.digestUsers, parameters["username"])
		if f.configuredResponse(r, parameters) {
			f.configuredResponses++
		}
		index := f.digestRequests
		f.digestRequests++
		if f.digestStatus != 0 {
			status = f.digestStatus
		}
		if f.digestChallenges != nil {
			challenges = f.digestChallenges
		}
		if f.omitDigestChallenge {
			challenges = nil
		}
		if f.staleFirst && index == 0 {
			challenges = []string{`Digest realm="dav@example.com", nonce="def456nonce", algorithm=SHA-256, qop="auth", stale=true`}
		}
		if f.staleAlways {
			challenges = []string{fmt.Sprintf(`Digest realm="dav@example.com", nonce="nonce-%d", algorithm=SHA-256, qop="auth", stale=true`, index)}
		}
	} else if scheme == "none" && f.anonymousStatus != 0 {
		status = f.anonymousStatus
	} else if scheme == "basic" && f.basicStatus != 0 {
		status = f.basicStatus
	}
	f.exchanges = append(f.exchanges, exchange)
	if status == http.StatusUnauthorized {
		for _, challenge := range challenges {
			w.Header().Add("WWW-Authenticate", challenge)
		}
	}
	if status == http.StatusMultiStatus || scheme == "digest" && status == http.StatusUnauthorized && f.protectedDigestBody {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/cal/</D:href></D:response></D:multistatus>`))
		return
	}
	w.WriteHeader(status)
}

func (f *strictDigestWrongFake) snapshot() ([]strictDigestExchange, []string, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]strictDigestExchange{}, f.exchanges...), append([]string{}, f.digestUsers...), f.configuredResponses, f.digestRequests
}

func runStrictDigestWrongFakeCase(t *testing.T, fake *strictDigestWrongFake) ([]harness.Result, []strictDigestExchange, []string, int, int) {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	clientValue, err := client.New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Auth: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{CalendarHome: "/cal/", HasCalendar: true}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: clientValue, Features: features, Results: results, Seed: 45,
		FixturePrefixes: []string{"/cal/"},
	})
	registerStrictDigest(runner)
	runner.RunSelected(context.Background(), []string{"19f.15-digest-wrong-credentials"})
	exchanges, users, configured, digestRequests := fake.snapshot()
	return results.Snapshot(), exchanges, users, configured, digestRequests
}

const strictDigestWrongChallenge = `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth"`

func TestStrictDigestWrongCredentialValue(t *testing.T) {
	first := strictDigestWrongCredentialValue("secret", "run-namespace", "wrong-password")
	if first == "secret" || !strings.HasPrefix(first, "caldavtest-invalid-") {
		t.Fatal("invalid value matched the configured password or lacked the invalid prefix")
	}
	if again := strictDigestWrongCredentialValue("secret", "run-namespace", "wrong-password"); again != first {
		t.Error("value is not deterministic")
	}
	if other := strictDigestWrongCredentialValue("secret", "run-namespace", "unknown-user"); other == first {
		t.Error("labels produced the same value")
	}
	if suffixed := strictDigestWrongCredentialValue(first, "run-namespace", "wrong-password"); suffixed != first+"-x" {
		t.Error("collision safeguard did not append the suffix")
	}
}

func TestStrictDigestWrongCredentials(t *testing.T) {
	for _, profile := range []struct {
		name                string
		challenges          []string
		anonymousStatus     int
		basicStatus         int
		digestStatus        int
		digestChallenges    []string
		omitDigestChallenge bool
		staleFirst          bool
		staleAlways         bool
		protectedDigestBody bool
		want                harness.Status
		wantDetails         []string
		wantRequests        int
		wantSchemes         string
		wantDigestRequests  int
		wantConfiguredUsers int
	}{
		{
			name: "compliant wrong password and unknown user", challenges: []string{strictDigestWrongChallenge},
			wantDetails:  []string{"wrong-password status=401", "unknown-user status=401", "valid=true protected-data=false"},
			wantRequests: 5, wantSchemes: "none,basic,digest,basic,digest", wantDigestRequests: 2, wantConfiguredUsers: 1,
		},
		{
			name: "bounded stale retry", challenges: []string{strictDigestWrongChallenge}, staleFirst: true,
			wantDetails:  []string{"wrong-password status=401", "unknown-user status=401"},
			wantRequests: 6, wantSchemes: "none,basic,digest,digest,basic,digest", wantDigestRequests: 3, wantConfiguredUsers: 2,
		},
		{
			name: "repeated stale retries remain bounded", challenges: []string{strictDigestWrongChallenge}, staleAlways: true,
			wantDetails:  []string{"wrong-password status=401", "unknown-user status=401"},
			wantRequests: 7, wantSchemes: "none,basic,digest,digest,basic,digest,digest", wantDigestRequests: 4, wantConfiguredUsers: 2,
		},
		{
			name: "Basic only is not applicable", challenges: []string{`Basic realm="dav"`},
			want: harness.StatusSkip, wantDetails: []string{"no usable Digest challenge"}, wantRequests: 1, wantSchemes: "none",
		},
		{
			name: "anonymous access is not applicable", challenges: []string{strictDigestWrongChallenge}, anonymousStatus: 207,
			want: harness.StatusSkip, wantDetails: []string{"no authentication challenge"}, wantRequests: 1, wantSchemes: "none",
		},
		{
			name: "unsupported initial algorithm is not applicable", challenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=unknown, qop="auth"`},
			want: harness.StatusSkip, wantDetails: []string{"no usable Digest challenge"}, wantRequests: 1, wantSchemes: "none",
		},
		{
			name: "Digest credentials accepted", challenges: []string{strictDigestWrongChallenge}, digestStatus: 207,
			want: harness.StatusFail, wantDetails: []string{"wrong-password returned HTTP 207, want 401", "returned protected data"},
			wantRequests: 3, wantSchemes: "none,basic,digest", wantDigestRequests: 1, wantConfiguredUsers: 1,
		},
		{
			name: "Basic credentials accepted", challenges: []string{strictDigestWrongChallenge}, basicStatus: 207,
			want: harness.StatusFail, wantDetails: []string{"wrong-password returned HTTP 207, want 401"},
			wantRequests: 2, wantSchemes: "none,basic",
		},
		{
			name: "wrong rejection status", challenges: []string{strictDigestWrongChallenge}, digestStatus: 403,
			want: harness.StatusFail, wantDetails: []string{"wrong-password returned HTTP 403, want 401"},
			wantRequests: 3, wantSchemes: "none,basic,digest", wantDigestRequests: 1, wantConfiguredUsers: 1,
		},
		{
			name: "missing final challenge", challenges: []string{strictDigestWrongChallenge}, omitDigestChallenge: true,
			want: harness.StatusFail, wantDetails: []string{"wrong-password returned no valid Digest WWW-Authenticate challenge"},
			wantRequests: 3, wantSchemes: "none,basic,digest", wantDigestRequests: 1, wantConfiguredUsers: 1,
		},
		{
			name: "malformed final challenge", challenges: []string{strictDigestWrongChallenge}, digestChallenges: []string{`Digest realm="unterminated`},
			want: harness.StatusFail, wantDetails: []string{"wrong-password returned no valid Digest WWW-Authenticate challenge"},
			wantRequests: 3, wantSchemes: "none,basic,digest", wantDigestRequests: 1, wantConfiguredUsers: 1,
		},
		{
			name: "unsupported final challenge remains valid", challenges: []string{strictDigestWrongChallenge}, digestChallenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=unknown, qop="auth"`},
			wantDetails:  []string{"wrong-password status=401", "unknown-user status=401", "valid=true protected-data=false"},
			wantRequests: 5, wantSchemes: "none,basic,digest,basic,digest", wantDigestRequests: 2, wantConfiguredUsers: 1,
		},
		{
			name: "invalid final userhash", challenges: []string{strictDigestWrongChallenge}, digestChallenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", userhash=invalid`},
			want: harness.StatusFail, wantDetails: []string{"wrong-password returned no valid Digest WWW-Authenticate challenge"},
			wantRequests: 3, wantSchemes: "none,basic,digest", wantDigestRequests: 1, wantConfiguredUsers: 1,
		},
		{
			name: "non UTF-8 final charset", challenges: []string{strictDigestWrongChallenge}, digestChallenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", charset=ISO-8859-1`},
			want: harness.StatusFail, wantDetails: []string{"wrong-password returned no valid Digest WWW-Authenticate challenge"},
			wantRequests: 3, wantSchemes: "none,basic,digest", wantDigestRequests: 1, wantConfiguredUsers: 1,
		},
		{
			name: "protected error response", challenges: []string{strictDigestWrongChallenge}, protectedDigestBody: true,
			want: harness.StatusFail, wantDetails: []string{"wrong-password returned protected data"},
			wantRequests: 3, wantSchemes: "none,basic,digest", wantDigestRequests: 1, wantConfiguredUsers: 1,
		},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := &strictDigestWrongFake{
				challenges: profile.challenges, anonymousStatus: profile.anonymousStatus,
				basicStatus: profile.basicStatus, digestStatus: profile.digestStatus,
				digestChallenges: profile.digestChallenges, omitDigestChallenge: profile.omitDigestChallenge,
				staleFirst: profile.staleFirst, staleAlways: profile.staleAlways, protectedDigestBody: profile.protectedDigestBody,
			}
			items, exchanges, users, configured, digestRequests := runStrictDigestWrongFakeCase(t, fake)
			wanted := profile.want
			if wanted == "" {
				wanted = harness.StatusPass
			}
			if len(items) != 1 || items[0].Status != wanted {
				t.Fatalf("result = %+v, want %s", items, wanted)
			}
			for _, detail := range profile.wantDetails {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("detail = %q, want substring %q", items[0].Detail, detail)
				}
			}
			if len(exchanges) != profile.wantRequests {
				t.Errorf("requests = %d, want %d", len(exchanges), profile.wantRequests)
			}
			if digestRequests != profile.wantDigestRequests || len(users) != profile.wantDigestRequests {
				t.Errorf("Digest requests/users = %d/%d, want %d", digestRequests, len(users), profile.wantDigestRequests)
			}
			if configured != 0 {
				t.Errorf("configured password responses = %d, want 0", configured)
			}
			for i, user := range users {
				if i < profile.wantConfiguredUsers {
					if user != "alice" {
						t.Errorf("Digest user %d was not the configured user", i)
					}
				} else if user == "alice" || !strings.HasPrefix(user, "caldavtest-invalid-") {
					t.Errorf("Digest user %d was not a distinct invalid user", i)
				}
			}
			schemes := strings.Split(profile.wantSchemes, ",")
			if len(schemes) != len(exchanges) {
				t.Errorf("scheme count = %d, want %d", len(exchanges), len(schemes))
			}
			expectedBody := string(propfindProps("<D:current-user-principal/>"))
			for i, exchange := range exchanges {
				if exchange.method != "PROPFIND" || exchange.path != "/cal/" || exchange.depth != "0" || exchange.body != expectedBody {
					t.Errorf("exchange %d did not match the exact PROPFIND method/path/depth/body", i)
				}
				if i >= len(schemes) || exchange.scheme != schemes[i] {
					t.Errorf("exchange %d had an unexpected authentication scheme", i)
				}
			}
			t.Logf("requests=%d users=%d detail=%s", len(exchanges), len(users), items[0].Detail)
		})
	}
}
