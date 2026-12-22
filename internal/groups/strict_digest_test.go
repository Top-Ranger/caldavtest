package groups

import (
	"context"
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

type strictDigestExchange struct {
	method        string
	path          string
	scheme        string
	depth         string
	body          string
	authorization string
}

type strictDigestFake struct {
	mu              sync.Mutex
	challenges      []string
	anonymousStatus int
	retryStatus     int
	exchanges       []strictDigestExchange
}

func (f *strictDigestFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
	exchange := strictDigestExchange{method: r.Method, path: r.URL.Path, scheme: scheme, depth: r.Header.Get("Depth"), body: string(body)}
	if scheme == "digest" {
		exchange.authorization = authorization
	}
	f.mu.Lock()
	f.exchanges = append(f.exchanges, exchange)
	f.mu.Unlock()
	status := http.StatusUnauthorized
	if scheme == "none" && f.anonymousStatus != 0 {
		status = f.anonymousStatus
	} else if scheme == "digest" {
		status = http.StatusMultiStatus
		if f.retryStatus != 0 {
			status = f.retryStatus
		}
	}
	if status == http.StatusUnauthorized {
		for _, challenge := range f.challenges {
			w.Header().Add("WWW-Authenticate", challenge)
		}
	}
	if status == 207 {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	}
	w.WriteHeader(status)
	if status == 207 {
		_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"/>`))
	}
}

func (f *strictDigestFake) snapshot() []strictDigestExchange {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]strictDigestExchange{}, f.exchanges...)
}

func runStrictDigestFakeCase(t *testing.T, fake *strictDigestFake) ([]harness.Result, []strictDigestExchange) {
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
		Client: clientValue, Features: features, Results: results, Seed: 35,
		FixturePrefixes: []string{"/cal/"},
	})
	registerStrictDigest(runner)
	runner.RunSelected(context.Background(), []string{"19f.11-digest-algorithm-negotiation"})
	return results.Snapshot(), fake.snapshot()
}

func TestStrictDigestEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name            string
		challenges      []string
		anonymousStatus int
		retryStatus     int
		want            harness.Status
		wantDetail      string
		wantSchemes     []string
		wantAlgorithm   string
		wantQop         string
	}{
		{
			name: "anonymous access needs no negotiation", anonymousStatus: 207,
			want: harness.StatusSkip, wantDetail: "no authentication challenge", wantSchemes: []string{"none"},
		},
		{
			name: "Basic only", challenges: []string{`Basic realm="dav"`},
			want: harness.StatusSkip, wantDetail: "no usable Digest challenge", wantSchemes: []string{"none"},
		},
		{
			name: "unsupported algorithm", challenges: []string{`Digest realm="dav", nonce="n", algorithm=unknown, qop="auth"`},
			want: harness.StatusSkip, wantDetail: "no usable Digest challenge", wantSchemes: []string{"none"},
		},
		{
			name: "malformed Digest", challenges: []string{`Digest realm="unterminated, nonce="n", algorithm=MD5`},
			want: harness.StatusSkip, wantDetail: "no usable Digest challenge", wantSchemes: []string{"none"},
		},
		{
			name: "userhash preferred without downgrade", challenges: []string{
				`Digest realm="preferred", nonce="n1", algorithm=SHA-256, qop="auth", userhash=true`,
				`Digest realm="weaker", nonce="n2", algorithm=MD5, qop="auth"`,
			},
			want: harness.StatusPass, wantDetail: "Digest negotiation completed with status=207", wantSchemes: []string{"none", "basic", "digest"}, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
		{
			name: "MD5", challenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=MD5, qop="auth"`},
			want: harness.StatusPass, wantDetail: "Digest negotiation completed with status=207", wantSchemes: []string{"none", "basic", "digest"}, wantAlgorithm: "MD5", wantQop: "auth",
		},
		{
			name: "SHA 256 sess", challenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256-sess, qop="auth"`},
			want: harness.StatusPass, wantDetail: "Digest negotiation completed with status=207", wantSchemes: []string{"none", "basic", "digest"}, wantAlgorithm: "SHA-256-sess", wantQop: "auth",
		},
		{
			name: "SHA 512 256", challenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-512-256, qop="auth"`},
			want: harness.StatusPass, wantDetail: "Digest negotiation completed with status=207", wantSchemes: []string{"none", "basic", "digest"}, wantAlgorithm: "SHA-512-256", wantQop: "auth",
		},
		{
			name: "repeated headers prefer first supported", challenges: []string{
				`Digest realm="unsupported", nonce="n0", algorithm=unknown, qop="auth"`,
				`Digest realm="preferred", nonce="n1", algorithm=SHA-256, qop="auth"`,
				`Digest realm="weaker", nonce="n2", algorithm=MD5, qop="auth"`,
			},
			want: harness.StatusPass, wantDetail: "Digest negotiation completed with status=207", wantSchemes: []string{"none", "basic", "digest"}, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
		{
			name: "combined challenges and quoted comma", challenges: []string{`Digest realm="unsupported", nonce="n0", algorithm=unknown, Digest realm="preferred, realm", nonce="n1", algorithm=SHA-256, qop="auth", Digest realm="weaker", nonce="n2", algorithm=MD5`},
			want: harness.StatusPass, wantDetail: "Digest negotiation completed with status=207", wantSchemes: []string{"none", "basic", "digest"}, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
		{
			name: "auth int replays body", challenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth-int"`},
			want: harness.StatusPass, wantDetail: "Digest negotiation completed with status=207", wantSchemes: []string{"none", "basic", "digest"}, wantAlgorithm: "SHA-256", wantQop: "auth-int",
		},
		{
			name: "supported challenge rejected", challenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth"`}, retryStatus: 401,
			want: harness.StatusFail, wantDetail: "Digest negotiation was rejected", wantSchemes: []string{"none", "basic", "digest"}, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
		{
			name: "rejection does not downgrade", challenges: []string{
				`Digest realm="preferred", nonce="n1", algorithm=SHA-256, qop="auth"`,
				`Digest realm="weaker", nonce="n2", algorithm=MD5, qop="auth"`,
			}, retryStatus: 401,
			want: harness.StatusFail, wantDetail: "Digest negotiation was rejected", wantSchemes: []string{"none", "basic", "digest"}, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := &strictDigestFake{challenges: profile.challenges, anonymousStatus: profile.anonymousStatus, retryStatus: profile.retryStatus}
			items, exchanges := runStrictDigestFakeCase(t, fake)
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("Digest result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			if len(exchanges) != len(profile.wantSchemes) {
				t.Fatalf("exchanges = %+v, want schemes %q", exchanges, profile.wantSchemes)
			}
			body := ""
			for i, exchange := range exchanges {
				if exchange.scheme != profile.wantSchemes[i] {
					t.Errorf("exchange %d scheme = %q, want %q", i, exchange.scheme, profile.wantSchemes[i])
				}
				if exchange.method != "PROPFIND" || exchange.path != "/cal/" || exchange.depth != "0" {
					t.Errorf("exchange %d = %+v", i, exchange)
				}
				if exchange.body == "" {
					t.Errorf("exchange %d has empty PROPFIND body", i)
				}
				if i == 0 {
					body = exchange.body
				} else if exchange.body != body {
					t.Errorf("exchange %d body was not replayed exactly", i)
				}
			}
			if profile.wantAlgorithm == "" {
				return
			}
			authorization := exchanges[len(exchanges)-1].authorization
			if !strings.Contains(authorization, "algorithm="+profile.wantAlgorithm) || !strings.Contains(authorization, "qop="+profile.wantQop) {
				t.Errorf("Digest Authorization = %q, want algorithm=%s qop=%s", authorization, profile.wantAlgorithm, profile.wantQop)
			}
		})
	}
}
