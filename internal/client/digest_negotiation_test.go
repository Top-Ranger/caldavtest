package client

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"caldavtest/internal/config"
)

func TestDigestAuthorizationIndependentVectors(t *testing.T) {
	const (
		user   = "alice"
		realm  = "dav@example.com"
		pass   = "secret"
		nonce  = "abc123nonce"
		cnonce = "0123456789abcdef"
	)
	for _, probe := range []struct {
		name      string
		algorithm string
		qop       string
		body      []byte
		response  string
	}{
		{name: "default MD5", qop: "auth", response: "6089fb03f7060bbe38b5f5c763a32343"},
		{name: "MD5", algorithm: "MD5", qop: "auth", response: "6089fb03f7060bbe38b5f5c763a32343"},
		{name: "MD5 sess", algorithm: "MD5-sess", qop: "auth", response: "6f1591ff497aec980a9ec12b081e1a70"},
		{name: "SHA 256", algorithm: "SHA-256", qop: "auth", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56"},
		{name: "SHA 256 alias", algorithm: "SHA2-256", qop: "auth", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56"},
		{name: "SHA 256 sess", algorithm: "SHA-256-sess", qop: "auth", response: "c05260a682d1e870c3cbf2be7f5a41065bf92794fe9e86be54a9dca27a92cd66"},
		{name: "SHA 256 sess alias", algorithm: "SHA2-256-sess", qop: "auth", response: "c05260a682d1e870c3cbf2be7f5a41065bf92794fe9e86be54a9dca27a92cd66"},
		{name: "SHA 512 256", algorithm: "SHA-512-256", qop: "auth", response: "a24fcd07588d7ae7f33a6615ef5d4f5fa54b724ce809a1867a3f5cfa27c6e1df"},
		{name: "SHA 512 256 slash alias", algorithm: "SHA-512/256", qop: "auth", response: "a24fcd07588d7ae7f33a6615ef5d4f5fa54b724ce809a1867a3f5cfa27c6e1df"},
		{name: "SHA 512 256 SHA2 alias", algorithm: "SHA2-512/256", qop: "auth", response: "a24fcd07588d7ae7f33a6615ef5d4f5fa54b724ce809a1867a3f5cfa27c6e1df"},
		{name: "SHA 512 256 sess", algorithm: "SHA-512-256-sess", qop: "auth", response: "c54cba9f1b09a1a63ad066f600b094e53f2c33757bd828ec9cf735f80ba82990"},
		{name: "SHA 512 256 sess alias", algorithm: "SHA2-512-256-sess", qop: "auth", response: "c54cba9f1b09a1a63ad066f600b094e53f2c33757bd828ec9cf735f80ba82990"},
		{name: "SHA 256 auth int", algorithm: "SHA-256", qop: "auth-int", body: []byte("body"), response: "ec7094be0567f931a8d2f97049220f8838c4f48f95085dd688d710fb704fd813"},
		{name: "legacy MD5", algorithm: "MD5", response: "3323aa262360e6f1b1ad6e60eff3f0e0"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			algorithm := probe.algorithm
			if algorithm == "" {
				algorithm = "MD5"
			}
			algorithmParameter := algorithm
			if strings.Contains(algorithm, "/") {
				algorithmParameter = `"` + algorithm + `"`
			}
			challenge := fmt.Sprintf(`Digest realm=%q, nonce=%q, algorithm=%s`, realm, nonce, algorithmParameter)
			if probe.qop != "" {
				challenge += fmt.Sprintf(`, qop=%q`, probe.qop)
			}
			if probe.algorithm == "" {
				challenge = fmt.Sprintf(`Digest realm=%q, nonce=%q, qop=%q`, realm, nonce, probe.qop)
			}
			parsed, err := parseDigestChallenge(challenge)
			if err != nil {
				t.Fatal(err)
			}
			header, ok := digestAuthorizationForChallenge("GET", "/dav/", user, pass, parsed, cnonce, probe.body)
			if !ok {
				t.Fatal("authorization was not built")
			}
			if !strings.Contains(header, `response="`+probe.response+`"`) {
				t.Fatalf("header = %q, want response %s", header, probe.response)
			}
			algorithmHeader := algorithm
			if strings.Contains(algorithm, "/") {
				algorithmHeader = `"` + algorithm + `"`
			}
			if !strings.Contains(header, "algorithm="+algorithmHeader) {
				t.Errorf("header = %q, want algorithm %s", header, algorithmHeader)
			}
			if probe.qop == "" && strings.Contains(header, "qop=") {
				t.Errorf("legacy header contains qop: %q", header)
			}
		})
	}
}

func TestDigestAuthorizationExactHeader(t *testing.T) {
	challenge, err := parseDigestChallenge(`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth-int, auth", opaque="op\"a", userhash=false`)
	if err != nil {
		t.Fatal(err)
	}
	header, ok := digestAuthorizationForChallenge("GET", "/dav/", "alice", "secret", challenge, "0123456789abcdef", nil)
	if !ok {
		t.Fatal("authorization was not built")
	}
	want := `Digest username="alice", realm="dav@example.com", uri="/dav/", algorithm=SHA-256, nonce="abc123nonce", nc=00000001, cnonce="0123456789abcdef", qop=auth, response="7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", opaque="op\"a", userhash=false`
	if header != want {
		t.Fatalf("header:\n%s\nwant:\n%s", header, want)
	}
}

func TestDigestAuthorizationCaseWhitespaceAndQopOrder(t *testing.T) {
	challenge, err := parseDigestChallenge("  Digest   REALM = \"dav@example.com\" , NONCE = \"abc123nonce\" , ALGORITHM = sha-256 , QOP = \"AUTH-INT, AUTH\" , CHARSET = UTF-8  ")
	if err != nil {
		t.Fatal(err)
	}
	header, ok := digestAuthorizationForChallenge("GET", "/dav/", "alice", "secret", challenge, "0123456789abcdef", nil)
	if !ok {
		t.Fatal("authorization was not built")
	}
	for _, want := range []string{"algorithm=sha-256", "qop=auth", `response="7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56"`} {
		if !strings.Contains(header, want) {
			t.Errorf("header = %q, want %q", header, want)
		}
	}
}

func TestDigestAuthorizationRFC7616Vectors(t *testing.T) {
	const cnonce = "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ"
	for _, probe := range []struct {
		algorithm string
		response  string
	}{
		{algorithm: "MD5", response: "8ca523f5e9506fed4657c9700eebdbec"},
		{algorithm: "SHA-256", response: "753927fa0e85d155564e2e272a28d1802ca10daf4496794697cf8db5856cb6c1"},
	} {
		t.Run(probe.algorithm, func(t *testing.T) {
			challenge, err := parseDigestChallenge(`Digest realm="http-auth@example.org", qop="auth, auth-int", algorithm=` + probe.algorithm + `, nonce="7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", opaque="FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS"`)
			if err != nil {
				t.Fatal(err)
			}
			header, ok := digestAuthorizationForChallenge("GET", "/dir/index.html", "Mufasa", "Circle of Life", challenge, cnonce, nil)
			if !ok {
				t.Fatal("authorization was not built")
			}
			if !strings.Contains(header, `response="`+probe.response+`"`) {
				t.Fatalf("header = %q, want response %s", header, probe.response)
			}
		})
	}
}

func TestParseDigestChallengesSemanticForms(t *testing.T) {
	values := []string{
		`Basic realm="simple", Digest realm="first, realm", nonce="n\"1", algorithm=SHA-256, qop="auth, auth-int"`,
		`Digest realm=second, nonce=n2, algorithm=MD5, qop=auth`,
	}
	challenges := parseDigestChallenges(values)
	if len(challenges) != 2 {
		t.Fatalf("parsed %d challenges: %+v", len(challenges), challenges)
	}
	if challenges[0].parameters["realm"] != "first, realm" || challenges[0].parameters["nonce"] != `n"1` || challenges[0].algorithm != "SHA-256" {
		t.Errorf("first challenge = %+v", challenges[0])
	}
	if challenges[1].parameters["realm"] != "second" || challenges[1].algorithm != "MD5" {
		t.Errorf("second challenge = %+v", challenges[1])
	}
	combined := parseDigestChallenges([]string{`Digest realm=unsupported, nonce=n0, algorithm=unknown, Digest realm=supported, nonce=n1, algorithm=SHA-512-256`})
	if len(combined) != 2 || combined[0].newHash != nil || combined[1].newHash == nil || combined[1].parameters["realm"] != "supported" {
		t.Fatalf("combined challenges = %+v", combined)
	}
}

func TestParseDigestChallengesRejectsMalformed(t *testing.T) {
	for _, value := range []string{
		`Digest realm="unterminated, nonce="n", algorithm=MD5`,
		`Digest realm="trailing\", nonce="n"`,
		`Digest realm=one, realm=two, nonce=n`,
		`Digest realm=missing-nonce`,
		`Digest realm=x, nonce=n, algorithm=""`,
		`Digest realm=x, nonce=n, broken=`,
		`Basic realm=x`,
	} {
		t.Run(value, func(t *testing.T) {
			if challenges := parseDigestChallenges([]string{value}); len(challenges) != 0 {
				t.Fatalf("accepted malformed challenge: %+v", challenges)
			}
		})
	}
}

func TestDigestChallengeValid(t *testing.T) {
	for _, profile := range []struct {
		name   string
		values []string
		want   bool
	}{
		{name: "supported", values: []string{`Digest realm="dav", nonce="n", algorithm=SHA-256, qop="auth"`}, want: true},
		{name: "unsupported algorithm", values: []string{`Digest realm="dav", nonce="n", algorithm=unknown, qop="auth"`}, want: true},
		{name: "unsupported qop", values: []string{`Digest realm="dav", nonce="n", algorithm=SHA-256, qop="auth-conf"`}, want: true},
		{name: "UTF-8 and false userhash", values: []string{`Digest realm="dav", nonce="n", charset=UTF-8, userhash=false`}, want: true},
		{name: "valid challenge among others", values: []string{`Basic realm="dav"`, `Digest realm="unterminated`, `Digest realm="dav", nonce="n", algorithm=unknown`}, want: true},
		{name: "malformed", values: []string{`Digest realm="unterminated`}, want: false},
		{name: "Basic only", values: []string{`Basic realm="dav"`}, want: false},
		{name: "missing nonce", values: []string{`Digest realm="dav"`}, want: false},
		{name: "invalid userhash", values: []string{`Digest realm="dav", nonce="n", userhash=invalid`}, want: false},
		{name: "non UTF-8 charset", values: []string{`Digest realm="dav", nonce="n", charset=ISO-8859-1`}, want: false},
	} {
		t.Run(profile.name, func(t *testing.T) {
			if got := DigestChallengeValid(profile.values); got != profile.want {
				t.Fatalf("DigestChallengeValid() = %t, want %t", got, profile.want)
			}
		})
	}
}

type digestLoopbackProfile struct {
	name          string
	algorithm     string
	challenges    []string
	method        string
	body          []byte
	wantRequests  int32
	wantStatus    int
	wantAlgorithm string
	wantQop       string
	wantNoQop     bool
	rejectRetry   bool
}

func TestDigestNoAuthDoesNotRetry(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if authorization := r.Header.Get("Authorization"); authorization != "" {
			t.Errorf("Authorization = %q", authorization)
		}
		w.Header().Set("WWW-Authenticate", `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	client, err := New(config.ClientConfig{Server: server.URL, User: "alice", Password: "secret", Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/", NoAuth: true})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != http.StatusUnauthorized || requests.Load() != 1 {
		t.Fatalf("status=requests %d/%d, want 401/1", response.Status, requests.Load())
	}
}

func TestDigestLoopbackNegotiation(t *testing.T) {
	profiles := []digestLoopbackProfile{}
	for _, algorithm := range []string{"MD5", "MD5-sess", "SHA-256", "SHA-256-sess", "SHA-512-256", "SHA-512-256-sess"} {
		profiles = append(profiles, digestLoopbackProfile{
			name: algorithm, algorithm: algorithm,
			challenges:    []string{fmt.Sprintf(`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=%s, qop="auth"`, algorithm)},
			wantRequests:  2,
			wantStatus:    http.StatusNoContent,
			wantAlgorithm: algorithm,
			wantQop:       "auth",
		})
	}
	profiles = append(profiles,
		digestLoopbackProfile{
			name: "repeated headers prefer first supported",
			challenges: []string{
				`Digest realm="unsupported", nonce="n0", algorithm=unknown, qop="auth"`,
				`Digest realm="preferred", nonce="n1", algorithm=SHA-256, qop="auth"`,
				`Digest realm="weaker", nonce="n2", algorithm=MD5, qop="auth"`,
			},
			wantRequests: 2, wantStatus: http.StatusNoContent, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
		digestLoopbackProfile{
			name:         "combined challenges and quoted comma",
			challenges:   []string{`Digest realm="unsupported", nonce="n0", algorithm=unknown, Digest realm="preferred, realm", nonce="n1", algorithm=SHA-256, qop="auth", Digest realm="weaker", nonce="n2", algorithm=MD5`},
			wantRequests: 2, wantStatus: http.StatusNoContent, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
		digestLoopbackProfile{
			name: "unsupported qop skipped",
			challenges: []string{
				`Digest realm="unsupported", nonce="n0", algorithm=SHA-256, qop="auth-conf"`,
				`Digest realm="supported", nonce="n1", algorithm=MD5, qop="auth"`,
			},
			wantRequests: 2, wantStatus: http.StatusNoContent, wantAlgorithm: "MD5", wantQop: "auth",
		},
		digestLoopbackProfile{
			name:       "auth int body",
			challenges: []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth-int"`},
			method:     http.MethodPost, body: []byte("body"),
			wantRequests: 2, wantStatus: http.StatusNoContent, wantAlgorithm: "SHA-256", wantQop: "auth-int",
		},
		digestLoopbackProfile{
			name:         "legacy without qop",
			challenges:   []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=MD5`},
			wantRequests: 2, wantStatus: http.StatusNoContent, wantAlgorithm: "MD5", wantNoQop: true,
		},
		digestLoopbackProfile{
			name: "no downgrade after retry rejected",
			challenges: []string{
				`Digest realm="preferred", nonce="n1", algorithm=SHA-256, qop="auth"`,
				`Digest realm="weaker", nonce="n2", algorithm=MD5, qop="auth"`,
			},
			wantRequests: 2, wantStatus: http.StatusUnauthorized, wantAlgorithm: "SHA-256", wantQop: "auth", rejectRetry: true,
		},
		digestLoopbackProfile{
			name:         "unsupported algorithm only",
			challenges:   []string{`Digest realm="unsupported", nonce="n0", algorithm=unknown, qop="auth"`},
			wantRequests: 1,
			wantStatus:   http.StatusUnauthorized,
		},
		digestLoopbackProfile{
			name:         "malformed challenge only",
			challenges:   []string{`Digest realm="unterminated, nonce="n", algorithm=MD5`},
			wantRequests: 1,
			wantStatus:   http.StatusUnauthorized,
		},
		digestLoopbackProfile{
			name: "malformed header does not hide later valid header",
			challenges: []string{
				`Digest realm="unterminated, nonce="n", algorithm=MD5`,
				`Digest realm="valid", nonce="n1", algorithm=SHA-256, qop="auth"`,
			},
			wantRequests: 2, wantStatus: http.StatusNoContent, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
		digestLoopbackProfile{
			name:         "UTF-8 charset accepted",
			challenges:   []string{`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", charset=UTF-8`},
			wantRequests: 2, wantStatus: http.StatusNoContent, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
		digestLoopbackProfile{
			name: "userhash preferred without downgrade",
			challenges: []string{
				`Digest realm="preferred", nonce="n1", algorithm=SHA-256, qop="auth", userhash=true`,
				`Digest realm="weaker", nonce="n2", algorithm=MD5, qop="auth"`,
			},
			wantRequests: 2, wantStatus: http.StatusNoContent, wantAlgorithm: "SHA-256", wantQop: "auth",
		},
		digestLoopbackProfile{
			name: "invalid userhash does not downgrade",
			challenges: []string{
				`Digest realm="preferred", nonce="n1", algorithm=SHA-256, qop="auth", userhash=invalid`,
				`Digest realm="weaker", nonce="n2", algorithm=MD5, qop="auth"`,
			},
			wantRequests: 1, wantStatus: http.StatusUnauthorized,
		},
		digestLoopbackProfile{
			name: "charset does not downgrade",
			challenges: []string{
				`Digest realm="preferred", nonce="n1", algorithm=SHA-256, qop="auth", charset=ISO-8859-1`,
				`Digest realm="weaker", nonce="n2", algorithm=MD5, qop="auth"`,
			},
			wantRequests: 1, wantStatus: http.StatusUnauthorized,
		},
	)
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requestNumber := requests.Add(1)
				if requestNumber == 1 {
					for _, challenge := range profile.challenges {
						w.Header().Add("WWW-Authenticate", challenge)
					}
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				authorization := r.Header.Get("Authorization")
				if !strings.HasPrefix(authorization, "Digest ") {
					t.Errorf("retry Authorization = %q", authorization)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if profile.wantAlgorithm != "" && !strings.Contains(authorization, "algorithm="+profile.wantAlgorithm) {
					t.Errorf("retry Authorization = %q, want algorithm %s", authorization, profile.wantAlgorithm)
				}
				if profile.wantQop != "" && !strings.Contains(authorization, "qop="+profile.wantQop) {
					t.Errorf("retry Authorization = %q, want qop %s", authorization, profile.wantQop)
				}
				if profile.wantNoQop && strings.Contains(authorization, "qop=") {
					t.Errorf("legacy retry Authorization = %q", authorization)
				}
				if profile.rejectRetry {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer server.Close()
			method := profile.method
			if method == "" {
				method = http.MethodGet
			}
			client, err := New(config.ClientConfig{Server: server.URL + "/dav/", User: "alice", Password: "secret", Auth: "digest", Timeout: 5 * time.Second})
			if err != nil {
				t.Fatal(err)
			}
			response, err := client.Do(context.Background(), Request{Method: method, Path: "/", Body: profile.body})
			if err != nil {
				t.Fatal(err)
			}
			if response.Status != profile.wantStatus {
				t.Errorf("status = %d, want %d", response.Status, profile.wantStatus)
			}
			if got := requests.Load(); got != profile.wantRequests {
				t.Errorf("requests = %d, want %d", got, profile.wantRequests)
			}
		})
	}
}
