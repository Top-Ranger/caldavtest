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

const strictDigestSessionMultistatus = `<D:multistatus xmlns:D="DAV:"/>`

type strictDigestSessionStep struct {
	scheme                 string
	status                 int
	nonce                  string
	nc                     string
	opaque                 string
	challenge              string
	authenticationInfo     []string
	authenticationInfoMode string
	trailerMode            string
	cnonceFrom             int
	newCnonce              bool
	qop                    string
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
	if step.authenticationInfoMode != "" {
		w.Header().Add("Authentication-Info", strictDigestSessionAuthenticationInfo(f.exchanges[index], step.authenticationInfoMode))
	}
	if step.status == http.StatusMultiStatus {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	}
	if step.trailerMode != "" {
		w.Header().Set("Trailer", "Authentication-Info")
	}
	w.WriteHeader(step.status)
	if step.status == http.StatusMultiStatus {
		_, _ = w.Write([]byte(strictDigestSessionMultistatus))
	}
	if step.trailerMode != "" {
		w.Header().Add("Authentication-Info", strictDigestSessionAuthenticationInfo(f.exchanges[index], step.trailerMode))
	}
}

func (f *strictDigestSessionFake) snapshot() []strictDigestSessionExchange {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]strictDigestSessionExchange{}, f.exchanges...)
}

func runStrictDigestFakeCaseID(t *testing.T, fake *strictDigestSessionFake, id string) ([]harness.Result, []strictDigestSessionExchange) {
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
	runner.RunSelected(context.Background(), []string{id})
	return results.Snapshot(), fake.snapshot()
}

func runStrictDigestSessionFakeCase(t *testing.T, fake *strictDigestSessionFake) ([]harness.Result, []strictDigestSessionExchange) {
	t.Helper()
	return runStrictDigestFakeCaseID(t, fake, "19f.12-digest-nonce-session")
}

func strictDigestSessionChallengeQop(nonce, opaque, qop string) string {
	if qop == "" {
		return fmt.Sprintf(`Digest realm="dav@example.com", nonce="%s", algorithm=SHA-256, opaque="%s"`, nonce, opaque)
	}
	return fmt.Sprintf(`Digest realm="dav@example.com", nonce="%s", algorithm=SHA-256, qop="%s", opaque="%s"`, nonce, qop, opaque)
}

func strictDigestSessionChallenge(nonce, opaque string) string {
	return strictDigestSessionChallengeQop(nonce, opaque, "auth")
}

func strictDigestSessionPrefix(challenge string) []strictDigestSessionStep {
	return []strictDigestSessionStep{
		{scheme: "none", status: 401, challenge: challenge},
		{scheme: "basic", status: 401, challenge: challenge},
	}
}

func strictDigestSessionHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func strictDigestSessionResponse(exchange strictDigestSessionExchange) string {
	parameters := exchange.parameters
	ha1 := strictDigestSessionHash("alice:dav@example.com:secret")
	a2 := exchange.method + ":" + parameters["uri"]
	qop := parameters["qop"]
	if qop == "auth-int" {
		a2 += ":" + strictDigestSessionHash(exchange.body)
	}
	ha2 := strictDigestSessionHash(a2)
	if qop == "" {
		return strictDigestSessionHash(ha1 + ":" + parameters["nonce"] + ":" + ha2)
	}
	return strictDigestSessionHash(ha1 + ":" + parameters["nonce"] + ":" + parameters["nc"] + ":" + parameters["cnonce"] + ":" + qop + ":" + ha2)
}

func strictDigestSessionAuthenticationInfo(exchange strictDigestSessionExchange, mode string) string {
	parameters := exchange.parameters
	qop := parameters["qop"]
	ha1 := strictDigestSessionHash("alice:dav@example.com:secret")
	a2 := ":" + parameters["uri"]
	if qop == "auth-int" {
		a2 += ":" + strictDigestSessionHash(strictDigestSessionMultistatus)
	}
	ha2 := strictDigestSessionHash(a2)
	rspauth := ""
	if qop == "" {
		rspauth = strictDigestSessionHash(ha1 + ":" + parameters["nonce"] + ":" + ha2)
	} else {
		rspauth = strictDigestSessionHash(ha1 + ":" + parameters["nonce"] + ":" + parameters["nc"] + ":" + parameters["cnonce"] + ":" + qop + ":" + ha2)
	}
	cnonce := parameters["cnonce"]
	nc := parameters["nc"]
	valid := fmt.Sprintf(`rspauth="%s", cnonce="%s", nc=%s, qop=%s`, rspauth, cnonce, nc, qop)
	switch mode {
	case "valid-nextnonce":
		return valid + `, nextnonce="def456nonce"`
	case "uppercase":
		return fmt.Sprintf(`RSPAUTH="%s", CNONCE="%s", NC=%s, QOP=%s`, strings.ToUpper(rspauth), cnonce, strings.ToUpper(nc), strings.ToUpper(qop))
	case "nextnonce-only":
		return `nextnonce="def456nonce"`
	case "missing-rspauth":
		return fmt.Sprintf(`cnonce="%s", nc=%s, qop=%s`, cnonce, nc, qop)
	case "missing-cnonce":
		return fmt.Sprintf(`rspauth="%s", nc=%s, qop=%s`, rspauth, nc, qop)
	case "missing-nc":
		return fmt.Sprintf(`rspauth="%s", cnonce="%s", qop=%s`, rspauth, cnonce, qop)
	case "bad-cnonce":
		return fmt.Sprintf(`rspauth="%s", cnonce="invalid-cnonce", nc=%s, qop=%s`, rspauth, nc, qop)
	case "bad-nc":
		badNC := "00000002"
		if nc == badNC {
			badNC = "00000001"
		}
		return fmt.Sprintf(`rspauth="%s", cnonce="%s", nc=%s, qop=%s`, rspauth, cnonce, badNC, qop)
	case "short-nc":
		return fmt.Sprintf(`rspauth="%s", cnonce="%s", nc=1, qop=%s`, rspauth, cnonce, qop)
	case "bad-rspauth":
		return fmt.Sprintf(`rspauth="%064d", cnonce="%s", nc=%s, qop=%s`, 0, cnonce, nc, qop)
	case "warning-qop":
		otherQop := "auth-int"
		if qop == "auth-int" {
			otherQop = "auth"
		}
		return fmt.Sprintf(`rspauth="%s", cnonce="%s", nc=%s, qop=%s`, rspauth, cnonce, nc, otherQop)
	case "omit-qop":
		return fmt.Sprintf(`rspauth="%s", cnonce="%s", nc=%s`, rspauth, cnonce, nc)
	case "unknown-qop":
		return fmt.Sprintf(`rspauth="%s", cnonce="%s", nc=%s, qop=auth-conf`, rspauth, cnonce, nc)
	case "malformed":
		return `rspauth="unterminated`
	case "duplicate":
		return valid + fmt.Sprintf(`, cnonce="%s"`, cnonce)
	default:
		return valid
	}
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
			want: harness.StatusSkip, wantDetail: "no authentication challenge",
		},
		{
			name: "Basic only", steps: []strictDigestSessionStep{{scheme: "none", status: 401, challenge: `Basic realm="dav"`}},
			want: harness.StatusSkip, wantDetail: "no usable Digest challenge",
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
