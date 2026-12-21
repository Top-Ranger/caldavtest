package groups

import (
	"context"
	"crypto/sha256"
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

type strictDigestSessionStep struct {
	scheme             string
	status             int
	nonce              string
	nc                 string
	opaque             string
	challenge          string
	authenticationInfo []string
	cnonceFrom         int
	newCnonce          bool
}

type strictDigestSessionExchange struct {
	scheme     string
	method     string
	path       string
	depth      string
	body       string
	parameters map[string]string
}

type strictDigestSessionFake struct {
	mu        sync.Mutex
	steps     []strictDigestSessionStep
	exchanges []strictDigestSessionExchange
}

func strictDigestSessionParameters(authorization string) map[string]string {
	if !strings.HasPrefix(authorization, "Digest ") {
		return nil
	}
	parameters := map[string]string{}
	for _, part := range strings.Split(strings.TrimPrefix(authorization, "Digest "), ",") {
		name, value, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
			value = value[1 : len(value)-1]
		}
		parameters[strings.ToLower(strings.TrimSpace(name))] = value
	}
	return parameters
}

func (f *strictDigestSessionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	index := len(f.exchanges)
	f.exchanges = append(f.exchanges, strictDigestSessionExchange{
		scheme: scheme, method: r.Method, path: r.URL.Path, depth: r.Header.Get("Depth"), body: string(body),
		parameters: strictDigestSessionParameters(authorization),
	})
	if index >= len(f.steps) {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	step := f.steps[index]
	if step.challenge != "" {
		w.Header().Set("WWW-Authenticate", step.challenge)
	}
	for _, value := range step.authenticationInfo {
		w.Header().Add("Authentication-Info", value)
	}
	if step.status == http.StatusMultiStatus {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	}
	w.WriteHeader(step.status)
	if step.status == http.StatusMultiStatus {
		_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"/>`))
	}
}

func (f *strictDigestSessionFake) snapshot() []strictDigestSessionExchange {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]strictDigestSessionExchange{}, f.exchanges...)
}

func runStrictDigestSessionFakeCase(t *testing.T, fake *strictDigestSessionFake) ([]harness.Result, []strictDigestSessionExchange) {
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
		Client: clientValue, Features: features, Results: results, Seed: 36,
		FixturePrefixes: []string{"/cal/"},
	})
	registerStrictDigest(runner)
	runner.RunSelected(context.Background(), []string{"19f.12-digest-nonce-session"})
	return results.Snapshot(), fake.snapshot()
}

func strictDigestSessionChallenge(nonce, opaque string) string {
	return fmt.Sprintf(`Digest realm="dav@example.com", nonce="%s", algorithm=SHA-256, qop="auth", opaque="%s"`, nonce, opaque)
}

func strictDigestSessionPrefix(challenge string) []strictDigestSessionStep {
	return []strictDigestSessionStep{
		{scheme: "none", status: 401, challenge: challenge},
		{scheme: "basic", status: 401, challenge: challenge},
	}
}

func strictDigestSessionResponse(exchange strictDigestSessionExchange) string {
	hash := func(value string) string {
		sum := sha256.Sum256([]byte(value))
		return hex.EncodeToString(sum[:])
	}
	parameters := exchange.parameters
	ha1 := hash("alice:dav@example.com:secret")
	ha2 := hash(exchange.method + ":" + parameters["uri"])
	return hash(ha1 + ":" + parameters["nonce"] + ":" + parameters["nc"] + ":" + parameters["cnonce"] + ":auth:" + ha2)
}

func TestStrictDigestSessionEndToEnd(t *testing.T) {
	oldChallenge := strictDigestSessionChallenge("abc123nonce", "op1")
	newChallenge := strictDigestSessionChallenge("def456nonce", "op2")
	staleChallenge := newChallenge + ", stale=true"
	profiles := []struct {
		name       string
		steps      []strictDigestSessionStep
		want       harness.Status
		wantDetail string
	}{
		{
			name: "no challenge", steps: []strictDigestSessionStep{{scheme: "none", status: 207}},
			want: harness.StatusPass, wantDetail: "no authentication challenge",
		},
		{
			name: "Basic only", steps: []strictDigestSessionStep{{scheme: "none", status: 401, challenge: `Basic realm="dav"`}},
			want: harness.StatusPass, wantDetail: "no usable Digest challenge",
		},
		{
			name: "nonce count without rotation",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1"},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000002", opaque: "op1", cnonceFrom: 3},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000003", opaque: "op1", cnonceFrom: 3},
			),
			want: harness.StatusPass, wantDetail: "completed 3 authenticated PROPFINDs; Authentication-Info headers=0",
		},
		{
			name: "nextnonce rotation",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1", authenticationInfo: []string{`nextnonce="def456nonce"`}},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "def456nonce", nc: "00000001", opaque: "op1", newCnonce: true},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "def456nonce", nc: "00000002", opaque: "op1", cnonceFrom: 4},
			),
			want: harness.StatusPass, wantDetail: "completed 3 authenticated PROPFINDs; Authentication-Info headers=1",
		},
		{
			name: "initial stale retry",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 401, nonce: "abc123nonce", nc: "00000001", opaque: "op1", challenge: staleChallenge},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "def456nonce", nc: "00000001", opaque: "op2", newCnonce: true},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "def456nonce", nc: "00000002", opaque: "op2", cnonceFrom: 4},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "def456nonce", nc: "00000003", opaque: "op2", cnonceFrom: 4},
			),
			want: harness.StatusPass, wantDetail: "completed 3 authenticated PROPFINDs; Authentication-Info headers=0",
		},
		{
			name: "preemptive stale retry",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1"},
				strictDigestSessionStep{scheme: "digest", status: 401, nonce: "abc123nonce", nc: "00000002", opaque: "op1", challenge: staleChallenge},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "def456nonce", nc: "00000001", opaque: "op2", newCnonce: true},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "def456nonce", nc: "00000002", opaque: "op2", cnonceFrom: 5},
			),
			want: harness.StatusPass, wantDetail: "completed 3 authenticated PROPFINDs; Authentication-Info headers=0",
		},
		{
			name: "malformed nextnonce ignored",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1", authenticationInfo: []string{`nextnonce="unterminated`}},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000002", opaque: "op1", cnonceFrom: 3},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000003", opaque: "op1", cnonceFrom: 3},
			),
			want: harness.StatusPass, wantDetail: "Authentication-Info headers=1",
		},
		{
			name: "conflicting nextnonce ignored",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1", authenticationInfo: []string{`nextnonce="def456nonce"`, `nextnonce="another-nonce"`}},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000002", opaque: "op1", cnonceFrom: 3},
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000003", opaque: "op1", cnonceFrom: 3},
			),
			want: harness.StatusPass, wantDetail: "Authentication-Info headers=2",
		},
		{
			name: "stale false rejected",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1"},
				strictDigestSessionStep{scheme: "digest", status: 401, nonce: "abc123nonce", nc: "00000002", opaque: "op1", challenge: newChallenge + ", stale=false"},
			),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 2 status=401",
		},
		{
			name: "stale downgrade rejected",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 207, nonce: "abc123nonce", nc: "00000001", opaque: "op1"},
				strictDigestSessionStep{scheme: "digest", status: 401, nonce: "abc123nonce", nc: "00000002", opaque: "op1", challenge: `Digest realm="dav@example.com", nonce="def456nonce", algorithm=MD5, qop="auth", opaque="op2", stale=true`},
			),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 2 status=401",
		},
		{
			name: "initial digest rejected",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 401, nonce: "abc123nonce", nc: "00000001", opaque: "op1", challenge: newChallenge + ", stale=false"},
			),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1 status=401",
		},
		{
			name: "repeated stale bounded",
			steps: append(strictDigestSessionPrefix(oldChallenge),
				strictDigestSessionStep{scheme: "digest", status: 401, nonce: "abc123nonce", nc: "00000001", opaque: "op1", challenge: staleChallenge},
				strictDigestSessionStep{scheme: "digest", status: 401, nonce: "def456nonce", nc: "00000001", opaque: "op2", challenge: strictDigestSessionChallenge("another-nonce", "op3") + ", stale=true"},
			),
			want: harness.StatusFail, wantDetail: "authenticated PROPFIND 1 status=401",
		},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			fake := &strictDigestSessionFake{steps: profile.steps}
			items, exchanges := runStrictDigestSessionFakeCase(t, fake)
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("Digest session result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			if len(exchanges) != len(profile.steps) {
				t.Fatalf("exchanges = %d, want %d: %+v", len(exchanges), len(profile.steps), exchanges)
			}
			body := ""
			for i, exchange := range exchanges {
				step := profile.steps[i]
				if exchange.scheme != step.scheme {
					t.Errorf("exchange %d scheme = %q, want %q", i+1, exchange.scheme, step.scheme)
				}
				if exchange.method != "PROPFIND" || exchange.path != "/cal/" || exchange.depth != "0" {
					t.Errorf("exchange %d = %+v", i+1, exchange)
				}
				if exchange.body == "" {
					t.Errorf("exchange %d has an empty body", i+1)
				}
				if i == 0 {
					body = exchange.body
				} else if exchange.body != body {
					t.Errorf("exchange %d body was not replayed", i+1)
				}
				if exchange.scheme != "digest" {
					continue
				}
				parameters := exchange.parameters
				expected := map[string]string{
					"username": "alice", "realm": "dav@example.com", "uri": "/cal/", "algorithm": "SHA-256", "qop": "auth",
					"nonce": step.nonce, "nc": step.nc, "opaque": step.opaque,
				}
				for name, want := range expected {
					if parameters[name] != want {
						t.Errorf("exchange %d %s = %q, want %q", i+1, name, parameters[name], want)
					}
				}
				cnonce, err := hex.DecodeString(parameters["cnonce"])
				if err != nil || len(cnonce) != 16 {
					t.Errorf("exchange %d cnonce is not 16 random bytes: %q", i+1, parameters["cnonce"])
				}
				if got, want := parameters["response"], strictDigestSessionResponse(exchange); got != want {
					t.Errorf("exchange %d response = %q, want %q", i+1, got, want)
				}
				if step.cnonceFrom > 0 && parameters["cnonce"] != exchanges[step.cnonceFrom-1].parameters["cnonce"] {
					t.Errorf("exchange %d did not reuse cnonce from exchange %d", i+1, step.cnonceFrom)
				}
				if step.newCnonce && i > 0 && parameters["cnonce"] == exchanges[i-1].parameters["cnonce"] {
					t.Errorf("exchange %d did not rotate cnonce", i+1)
				}
			}
		})
	}
}
