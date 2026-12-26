package client

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"caldavtest/internal/config"
)

type digestScriptStep struct {
	scheme             string
	status             int
	algorithm          string
	nonce              string
	cnonce             string
	nc                 string
	opaque             string
	response           string
	challenge          string
	authenticationInfo []string
	requestBody        string
	responseBody       string
	trailerAuthInfo    []string
	qop                string
}

func digestScriptServer(t *testing.T, steps []digestScriptStep) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index := int(requests.Add(1)) - 1
		if index >= len(steps) {
			t.Errorf("unexpected request %d: %s %s", index+1, r.Method, r.URL.Path)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		step := steps[index]
		body, _ := io.ReadAll(r.Body)
		if string(body) != step.requestBody {
			t.Errorf("request %d body = %q, want %q", index+1, body, step.requestBody)
		}
		if r.Method != http.MethodGet || r.URL.Path != "/dav/" {
			t.Errorf("request %d = %s %s", index+1, r.Method, r.URL.Path)
		}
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
		if scheme != step.scheme {
			t.Errorf("request %d scheme = %q, want %q", index+1, scheme, step.scheme)
		}
		if scheme == "digest" {
			parameters, err := parseDigestParameters(strings.TrimSpace(strings.TrimPrefix(authorization, "Digest ")))
			if err != nil {
				t.Errorf("request %d Authorization: %v", index+1, err)
			} else {
				algorithm := step.algorithm
				if algorithm == "" {
					algorithm = "SHA-256"
				}
				expected := map[string]string{
					"username":  "alice",
					"realm":     "dav@example.com",
					"uri":       "/dav/",
					"algorithm": algorithm,
					"nonce":     step.nonce,
					"cnonce":    step.cnonce,
					"nc":        step.nc,
					"opaque":    step.opaque,
					"response":  step.response,
				}
				qop := step.qop
				if qop == "" {
					qop = "auth"
				}
				if qop != "-" {
					expected["qop"] = qop
				} else if parameters["qop"] != "" {
					t.Errorf("request %d qop = %q, want absent", index+1, parameters["qop"])
				}
				for name, want := range expected {
					if want != "" && parameters[name] != want {
						t.Errorf("request %d %s = %q, want %q", index+1, name, parameters[name], want)
					}
				}
			}
		}
		if step.challenge != "" {
			w.Header().Set("WWW-Authenticate", step.challenge)
		}
		for _, value := range step.authenticationInfo {
			w.Header().Add("Authentication-Info", value)
		}
		if len(step.trailerAuthInfo) != 0 {
			w.Header().Set("Trailer", "Authentication-Info")
		}
		w.WriteHeader(step.status)
		if step.responseBody != "" {
			_, _ = w.Write([]byte(step.responseBody))
		}
		for _, value := range step.trailerAuthInfo {
			w.Header().Add("Authentication-Info", value)
		}
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

func digestSessionClient(t *testing.T, serverURL string, cnonces ...string) *Client {
	t.Helper()
	client, err := New(config.ClientConfig{Server: serverURL + "/dav/", User: "alice", Password: "secret", Auth: "digest", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	position := 0
	client.digestCnonce = func() (string, error) {
		if position >= len(cnonces) {
			return "", fmt.Errorf("unexpected cnonce request")
		}
		value := cnonces[position]
		position++
		return value, nil
	}
	return client
}

func digestSessionDo(t *testing.T, client *Client, wantStatus int) {
	t.Helper()
	response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != wantStatus {
		t.Fatalf("status = %d, want %d", response.Status, wantStatus)
	}
}

func TestDigestAuthorizationNonceCountVectors(t *testing.T) {
	challenge, err := parseDigestChallenge(`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`)
	if err != nil {
		t.Fatal(err)
	}
	for _, probe := range []struct {
		count    uint32
		nc       string
		response string
	}{
		{count: 2, nc: "00000002", response: "6964e0c87503ea8db099908b3de14a2ca5409db6b1097723bb168da251f4bff3"},
		{count: ^uint32(0), nc: "ffffffff", response: "e90442fcec0bb51ed2b5ef719ae7bac9c7b9b5c0b6de833df44814c0121ad3b7"},
	} {
		header, ok := digestAuthorizationForChallengeCount("GET", "/dav/", "alice", "secret", challenge, "0123456789abcdef", probe.count, nil)
		if !ok {
			t.Fatalf("count %d was rejected", probe.count)
		}
		if !strings.Contains(header, "nc="+probe.nc) || !strings.Contains(header, `response="`+probe.response+`"`) {
			t.Errorf("count %d header = %q", probe.count, header)
		}
	}
	if _, ok := digestAuthorizationForChallengeCount("GET", "/dav/", "alice", "secret", challenge, "0123456789abcdef", 0, nil); ok {
		t.Error("nonce count zero was accepted")
	}
}

func TestDigestSessionAlgorithmPrimeVectors(t *testing.T) {
	nextChallenge, err := parseDigestChallenge(`Digest realm="dav@example.com", nonce="def456nonce", algorithm=SHA-256-sess, qop="auth", opaque="op1"`)
	if err != nil {
		t.Fatal(err)
	}
	for _, probe := range []struct {
		count    uint32
		response string
	}{
		{count: 1, response: "3562abc352518aab1f31dffcf270f7ad0a61ebc02f91e373a216ff79177bf618"},
		{count: 2, response: "8fac4fc54b9058c773cd701b6b0529c947ef3f46ff3482631cfaf0f2556ac9db"},
	} {
		header, ok := digestAuthorizationForChallengeSessionCount("GET", "/dav/", "alice", "secret", nextChallenge, "fedcba9876543210", probe.count, "abc123nonce", "0123456789abcdef", nil)
		if !ok || !strings.Contains(header, `response="`+probe.response+`"`) {
			t.Errorf("preserved-prime count %d header = %q, ok=%v", probe.count, header, ok)
		}
	}
	staleChallenge, err := parseDigestChallenge(`Digest realm="dav@example.com", nonce="stale666nonce", algorithm=SHA-256-sess, qop="auth", opaque="op2"`)
	if err != nil {
		t.Fatal(err)
	}
	header, ok := digestAuthorizationForChallengeSessionCount("GET", "/dav/", "alice", "secret", staleChallenge, "fedcba9876543210", 1, "stale666nonce", "fedcba9876543210", nil)
	if !ok || !strings.Contains(header, `response="e24ed01299fd0c26c1edb55a483ecde2abc07633be683be846ae73e0ce5e3253"`) {
		t.Errorf("new-prime header = %q, ok=%v", header, ok)
	}
}

func TestDigestSessionAlgorithmNextNonce(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256-sess, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 200, algorithm: "SHA-256-sess", nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "c05260a682d1e870c3cbf2be7f5a41065bf92794fe9e86be54a9dca27a92cd66", authenticationInfo: []string{`nextnonce="def456nonce"`}},
		{scheme: "digest", status: 204, algorithm: "SHA-256-sess", nonce: "def456nonce", cnonce: "fedcba9876543210", nc: "00000001", opaque: "op1", response: "3562abc352518aab1f31dffcf270f7ad0a61ebc02f91e373a216ff79177bf618"},
		{scheme: "digest", status: 204, algorithm: "SHA-256-sess", nonce: "def456nonce", cnonce: "fedcba9876543210", nc: "00000002", opaque: "op1", response: "8fac4fc54b9058c773cd701b6b0529c947ef3f46ff3482631cfaf0f2556ac9db"},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210")
	digestSessionDo(t, client, 200)
	digestSessionDo(t, client, 204)
	digestSessionDo(t, client, 204)
	if got := requests.Load(); got != 4 {
		t.Fatalf("requests = %d, want 4", got)
	}
}

func TestDigestSessionNextNonceAndNonceCount(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 200, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", authenticationInfo: []string{`nextnonce = "def456nonce"`}},
		{scheme: "digest", status: 204, nonce: "def456nonce", cnonce: "fedcba9876543210", nc: "00000001", opaque: "op1", response: "c3507fd8b086fa975162fa94215b44fcfef7a64fb84a0ae66ec1563b210bd2ad"},
		{scheme: "digest", status: 204, nonce: "def456nonce", cnonce: "fedcba9876543210", nc: "00000002", opaque: "op1", response: "fbf3d7d9cc3925c30942c0ad5f95a0ec167b7f54242aa5b5e5b595f770a8d3bf"},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210")
	digestSessionDo(t, client, 200)
	digestSessionDo(t, client, 204)
	digestSessionDo(t, client, 204)
	if got := requests.Load(); got != 4 {
		t.Fatalf("requests = %d, want 4", got)
	}
}

func TestDigestSessionIncrementsWithoutNextNonce(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 204, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56"},
		{scheme: "digest", status: 204, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000002", opaque: "op1", response: "6964e0c87503ea8db099908b3de14a2ca5409db6b1097723bb168da251f4bff3"},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef")
	digestSessionDo(t, client, 204)
	digestSessionDo(t, client, 204)
	if got := requests.Load(); got != 3 {
		t.Fatalf("requests = %d, want 3", got)
	}
}

func TestDigestSessionStaleRetry(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 401, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", challenge: `Digest realm="dav@example.com", nonce="stale666nonce", algorithm=SHA-256, qop="auth", opaque="op2", stale=TRUE`},
		{scheme: "digest", status: 204, nonce: "stale666nonce", cnonce: "fedcba9876543210", nc: "00000001", opaque: "op2", response: "86ceb95c07384f9f22c758cb73c719e8eb29c8a9a271b0942247c47984975f65"},
		{scheme: "digest", status: 204, nonce: "stale666nonce", cnonce: "fedcba9876543210", nc: "00000002", opaque: "op2", response: "ed0fcc2ffdc95852da88247b0d2e8002321407d3140524f4faa05bd114f9393a"},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210")
	digestSessionDo(t, client, 204)
	digestSessionDo(t, client, 204)
	if got := requests.Load(); got != 4 {
		t.Fatalf("requests = %d, want 4", got)
	}
}

func TestDigestSessionPreemptiveStaleRetry(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 204, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56"},
		{scheme: "digest", status: 401, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000002", opaque: "op1", response: "6964e0c87503ea8db099908b3de14a2ca5409db6b1097723bb168da251f4bff3", challenge: `Digest realm="dav@example.com", nonce="stale666nonce", algorithm=SHA-256, qop="auth", opaque="op2", stale=true`},
		{scheme: "digest", status: 204, nonce: "stale666nonce", cnonce: "fedcba9876543210", nc: "00000001", opaque: "op2", response: "86ceb95c07384f9f22c758cb73c719e8eb29c8a9a271b0942247c47984975f65"},
		{scheme: "digest", status: 204, nonce: "stale666nonce", cnonce: "fedcba9876543210", nc: "00000002", opaque: "op2", response: "ed0fcc2ffdc95852da88247b0d2e8002321407d3140524f4faa05bd114f9393a"},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210")
	digestSessionDo(t, client, 204)
	digestSessionDo(t, client, 204)
	digestSessionDo(t, client, 204)
	if got := requests.Load(); got != 5 {
		t.Fatalf("requests = %d, want 5", got)
	}
}

func TestDigestSessionRejectsInvalidStaleRetry(t *testing.T) {
	for _, profile := range []struct {
		name      string
		challenge string
	}{
		{name: "stale false", challenge: `Digest realm="dav@example.com", nonce="def456nonce", algorithm=SHA-256, qop="auth", stale=false`},
		{name: "stale with same nonce", challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", stale=true`},
		{name: "algorithm downgrade", challenge: `Digest realm="dav@example.com", nonce="def456nonce", algorithm=MD5, qop="auth", stale=true`},
		{name: "realm change", challenge: `Digest realm="other@example.com", nonce="def456nonce", algorithm=SHA-256, qop="auth", stale=true`},
	} {
		t.Run(profile.name, func(t *testing.T) {
			server, requests := digestScriptServer(t, []digestScriptStep{
				{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
				{scheme: "digest", status: 401, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", challenge: profile.challenge},
			})
			client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210")
			digestSessionDo(t, client, 401)
			if got := requests.Load(); got != 2 {
				t.Fatalf("requests = %d, want 2", got)
			}
		})
	}
}

func TestDigestSessionRejectedAuthorizationInvalidatesSession(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 401, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", challenge: `Digest realm="dav@example.com", nonce="def456nonce", algorithm=SHA-256, qop="auth", opaque="op1", stale=false`},
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="def456nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 204, nonce: "def456nonce", cnonce: "fedcba9876543210", nc: "00000001", opaque: "op1", response: "c3507fd8b086fa975162fa94215b44fcfef7a64fb84a0ae66ec1563b210bd2ad"},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210")
	digestSessionDo(t, client, 401)
	digestSessionDo(t, client, 204)
	if got := requests.Load(); got != 4 {
		t.Fatalf("requests = %d, want 4", got)
	}
}

func TestDigestSessionStaleRetryIsBounded(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 401, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", challenge: `Digest realm="dav@example.com", nonce="stale666nonce", algorithm=SHA-256, qop="auth", opaque="op2", stale=true`},
		{scheme: "digest", status: 401, nonce: "stale666nonce", cnonce: "fedcba9876543210", nc: "00000001", opaque: "op2", response: "86ceb95c07384f9f22c758cb73c719e8eb29c8a9a271b0942247c47984975f65", challenge: `Digest realm="dav@example.com", nonce="another-nonce", algorithm=SHA-256, qop="auth", stale=true`},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210", "00000000000000000000000000000000")
	digestSessionDo(t, client, 401)
	if got := requests.Load(); got != 3 {
		t.Fatalf("requests = %d, want 3", got)
	}
}

func TestDigestSessionIgnoresInvalidNextNonce(t *testing.T) {
	for _, profile := range []struct {
		name               string
		authenticationInfo []string
	}{
		{name: "malformed", authenticationInfo: []string{`nextnonce="unterminated`}},
		{name: "conflicting", authenticationInfo: []string{`nextnonce="def456nonce"`, `nextnonce="another-nonce"`}},
		{name: "empty", authenticationInfo: []string{`nextnonce=""`}},
		{name: "same nonce", authenticationInfo: []string{`nextnonce="abc123nonce"`}},
	} {
		t.Run(profile.name, func(t *testing.T) {
			server, requests := digestScriptServer(t, []digestScriptStep{
				{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
				{scheme: "digest", status: 204, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", authenticationInfo: profile.authenticationInfo},
				{scheme: "digest", status: 204, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000002", opaque: "op1", response: "6964e0c87503ea8db099908b3de14a2ca5409db6b1097723bb168da251f4bff3"},
			})
			client := digestSessionClient(t, server.URL, "0123456789abcdef")
			digestSessionDo(t, client, 204)
			digestSessionDo(t, client, 204)
			if got := requests.Load(); got != 3 {
				t.Fatalf("requests = %d, want 3", got)
			}
		})
	}
}

func TestDigestSessionNonceCountOverflow(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 204, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56"},
		{scheme: "digest", status: 204, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "ffffffff", opaque: "op1", response: "e90442fcec0bb51ed2b5ef719ae7bac9c7b9b5c0b6de833df44814c0121ad3b7"},
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef")
	digestSessionDo(t, client, 204)
	client.digestMu.Lock()
	next := *client.digest
	next.nonceCount = ^uint32(0) - 1
	client.digest = &next
	client.digestMu.Unlock()
	digestSessionDo(t, client, 204)
	digestSessionDo(t, client, 401)
	if got := requests.Load(); got != 4 {
		t.Fatalf("requests = %d, want 4", got)
	}
}

func TestDigestSessionConcurrentNonceCounts(t *testing.T) {
	var requests atomic.Int32
	nonceCounts := make(chan string, 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestNumber := requests.Add(1)
		authorization := r.Header.Get("Authorization")
		if requestNumber == 1 {
			if !strings.HasPrefix(authorization, "Basic ") {
				t.Errorf("initial Authorization = %q", authorization)
			}
			w.Header().Set("WWW-Authenticate", `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !strings.HasPrefix(authorization, "Digest ") {
			t.Errorf("request %d Authorization = %q", requestNumber, authorization)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		parameters, err := parseDigestParameters(strings.TrimSpace(strings.TrimPrefix(authorization, "Digest ")))
		if err != nil {
			t.Errorf("request %d Authorization: %v", requestNumber, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if parameters["nonce"] != "abc123nonce" || parameters["cnonce"] != "0123456789abcdef" || parameters["opaque"] != "op1" {
			t.Errorf("request %d parameters = %v", requestNumber, parameters)
		}
		if requestNumber == 2 && parameters["nc"] != "00000001" {
			t.Errorf("initial nc = %q", parameters["nc"])
		}
		if requestNumber > 2 {
			nonceCounts <- parameters["nc"]
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client := digestSessionClient(t, server.URL, "0123456789abcdef")
	digestSessionDo(t, client, 204)
	var wait sync.WaitGroup
	errors := make(chan error, 32)
	for i := 0; i < 8; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"})
			if err != nil {
				errors <- err
				return
			}
			if response.Status != http.StatusNoContent {
				errors <- fmt.Errorf("status = %d", response.Status)
			}
		}()
	}
	wait.Wait()
	close(errors)
	close(nonceCounts)
	for err := range errors {
		t.Error(err)
	}
	var got []string
	for nc := range nonceCounts {
		got = append(got, nc)
	}
	sort.Strings(got)
	want := []string{"00000002", "00000003", "00000004", "00000005", "00000006", "00000007", "00000008", "00000009"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("nonce counts = %q, want %q", got, want)
	}
	if requests.Load() != 10 {
		t.Errorf("requests = %d, want 10", requests.Load())
	}
}
