package groups

import (
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"hash"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictDigestInternationalFake struct {
	strictDigestFake
	user             string
	pass             string
	expectedPass     string
	realm            string
	nonce            string
	algorithm        string
	charset          string
	userhash         string
	defaultStatus    int
	falseStatus      int
	omitStatus       int
	modes            []string
	validationErrors []string
}

func strictDigestInternationalHash(newHash func() hash.Hash, value string) string {
	hashValue := newHash()
	_, _ = hashValue.Write([]byte(value))
	return hex.EncodeToString(hashValue.Sum(nil))
}

func strictDigestInternationalExtValue(value string) string {
	var result strings.Builder
	for i := 0; i < len(value); i++ {
		current := value[i]
		if current >= 'a' && current <= 'z' || current >= 'A' && current <= 'Z' || current >= '0' && current <= '9' || strings.ContainsRune("!#$&+-.^_`|~", rune(current)) {
			result.WriteByte(current)
			continue
		}
		fmt.Fprintf(&result, "%%%02X", current)
	}
	return result.String()
}

func strictDigestInternationalValues(header *strictDigestAuthHeader) map[string]string {
	values := map[string]string{}
	for _, parameter := range header.parameters {
		values[parameter.name] = parameter.value
	}
	return values
}

func strictDigestInternationalStatus(status int) int {
	if status == 0 {
		return http.StatusMultiStatus
	}
	return status
}

func (f *strictDigestInternationalFake) validate(request *http.Request, authorization string) (string, int) {
	header, err := strictDigestParseAuthHeader(authorization)
	if err != nil {
		f.validationErrors = append(f.validationErrors, err.Error())
		return "invalid", http.StatusBadRequest
	}
	values := strictDigestInternationalValues(header)
	offeredHash := strings.EqualFold(f.userhash, "true")
	mode := "default"
	if len(f.modes) == 1 {
		mode = "false"
	} else if len(f.modes) >= 2 {
		mode = "omit"
	}
	status := strictDigestInternationalStatus(f.defaultStatus)
	if mode == "false" {
		status = strictDigestInternationalStatus(f.falseStatus)
	} else if mode == "omit" {
		status = strictDigestInternationalStatus(f.omitStatus)
	}
	valid := true
	check := func(condition bool, format string, arguments ...any) {
		if !condition {
			valid = false
			f.validationErrors = append(f.validationErrors, fmt.Sprintf(format, arguments...))
		}
	}
	check(values["realm"] == f.realm, "realm = %q", values["realm"])
	check(values["nonce"] == f.nonce, "nonce = %q", values["nonce"])
	check(values["algorithm"] == f.algorithm, "algorithm = %q", values["algorithm"])
	check(values["uri"] == request.URL.RequestURI(), "uri = %q", values["uri"])
	check(values["qop"] == "auth", "qop = %q", values["qop"])
	newHash := sha256.New
	if f.algorithm == "SHA-512-256" {
		newHash = sha512.New512_256
	}
	user, pass := f.user, f.pass
	if f.expectedPass != "" {
		pass = f.expectedPass
	}
	if f.charset != "" {
		user, pass = norm.NFC.String(user), norm.NFC.String(pass)
	}
	hashed := offeredHash && mode != "false"
	expectedUsername := user
	if hashed {
		expectedUsername = strictDigestInternationalHash(newHash, user+":"+f.realm)
	}
	usernameStar := !hashed && strictDigestInternationalNonASCII(user)
	if usernameStar {
		check(values["username*"] == "UTF-8''"+strictDigestInternationalExtValue(user) && values["username"] == "", "username forms = %q/%q", values["username"], values["username*"])
	} else {
		check(values["username"] == expectedUsername && values["username*"] == "", "username forms = %q/%q, want %q", values["username"], values["username*"], expectedUsername)
	}
	expectedUserhash := f.userhash
	switch mode {
	case "false":
		expectedUserhash = "false"
	case "omit":
		expectedUserhash = ""
	}
	check(values["userhash"] == expectedUserhash, "userhash = %q, want %q", values["userhash"], expectedUserhash)
	ha1 := strictDigestInternationalHash(newHash, user+":"+f.realm+":"+pass)
	ha2 := strictDigestInternationalHash(newHash, request.Method+":"+values["uri"])
	expectedResponse := strictDigestInternationalHash(newHash, ha1+":"+f.nonce+":"+values["nc"]+":"+values["cnonce"]+":auth:"+ha2)
	check(subtle.ConstantTimeCompare([]byte(values["response"]), []byte(expectedResponse)) == 1, "response = %q, want %q", values["response"], expectedResponse)
	if !valid {
		return mode, http.StatusBadRequest
	}
	return mode, status
}

func (f *strictDigestInternationalFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	authorization := r.Header.Get("Authorization")
	if strings.HasPrefix(authorization, "Digest ") {
		mode, status := f.validate(r, authorization)
		f.modes = append(f.modes, mode)
		f.retryStatus = status
	}
	f.strictDigestFake.ServeHTTP(w, r)
}

func runStrictDigestInternationalFakeCase(t *testing.T, fake *strictDigestInternationalFake) ([]harness.Result, []strictDigestExchange) {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	clientValue, err := client.New(config.ClientConfig{Server: server.URL, User: fake.user, Password: fake.pass, Auth: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{CalendarHome: "/cal/", HasCalendar: true}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: clientValue, Features: features, Results: results, Seed: 41,
		FixturePrefixes: []string{"/cal/"},
	})
	registerStrictDigest(runner)
	runner.RunSelected(context.Background(), []string{"19f.14-digest-internationalization"})
	return results.Snapshot(), fake.snapshot()
}

const strictDigestInternationalRFCChallenge = `Digest realm="api@example.org", qop="auth", algorithm=SHA-512-256, nonce="5TsQWLVdgBdmrQ0XsxbDODV+57QdFR34I9HAbC/RVvkK", opaque="HRPCssKJSGjCrkzDg8OhwpzCiGPChXYjwrI2QmXDnsOS", charset=UTF-8, userhash=true`

const strictDigestInternationalRFCNonce = "5TsQWLVdgBdmrQ0XsxbDODV+57QdFR34I9HAbC/RVvkK"

func TestStrictDigestInternationalization(t *testing.T) {
	for _, profile := range []struct {
		name                string
		challenge           string
		user                string
		pass                string
		expectedPass        string
		realm               string
		nonce               string
		algorithm           string
		charset             string
		userhash            string
		anonymousStatus     int
		defaultStatus       int
		falseStatus         int
		omitStatus          int
		want                harness.Status
		wantDetails         []string
		wantRequests        int
		wantModes           []string
		wantValidationError int
	}{
		{
			name: "RFC hashed and alternatives accepted", challenge: strictDigestInternationalRFCChallenge,
			user: "Ja\u0308søn Doe", pass: "Secret, or not?", realm: "api@example.org", nonce: strictDigestInternationalRFCNonce, algorithm: "SHA-512-256", charset: "UTF-8", userhash: "true",
			wantDetails:  []string{"default form=hashed", "unhashed userhash=false form=username* policy=accepted status=207", "missing userhash form=hashed policy=accepted status=207"},
			wantRequests: 5, wantModes: []string{"default", "false", "omit"},
		},
		{
			name: "RFC alternatives rejected", challenge: strictDigestInternationalRFCChallenge,
			user: "Jäsøn Doe", pass: "Secret, or not?", realm: "api@example.org", nonce: strictDigestInternationalRFCNonce, algorithm: "SHA-512-256", charset: "UTF-8", userhash: "true", falseStatus: 401, omitStatus: 403,
			wantDetails:  []string{"unhashed userhash=false form=username* policy=rejected status=401", "missing userhash form=hashed policy=rejected status=403"},
			wantRequests: 5, wantModes: []string{"default", "false", "omit"},
		},
		{
			name: "UTF-8 username star default", challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", charset=UTF-8`,
			user: "Ja\u0308søn Doe", pass: "Cafe\u0301", realm: "dav@example.com", nonce: "abc123nonce", algorithm: "SHA-256", charset: "UTF-8",
			wantDetails:  []string{"default form=username* charset=\"UTF-8\" userhash=\"\" status=207", "unhashed userhash=false form=username* policy=accepted status=207", "missing userhash form=username* policy=accepted status=207"},
			wantRequests: 5, wantModes: []string{"default", "false", "omit"},
		},
		{
			name: "explicit userhash false", challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", charset=UTF-8, userhash=false`,
			user: "Jäsøn Doe", pass: "Café", realm: "dav@example.com", nonce: "abc123nonce", algorithm: "SHA-256", charset: "UTF-8", userhash: "false", falseStatus: 401, omitStatus: 403,
			wantDetails:  []string{"default form=username*", "userhash=\"false\" status=207", "unhashed userhash=false form=username* policy=rejected status=401", "missing userhash form=username* policy=rejected status=403"},
			wantRequests: 5, wantModes: []string{"default", "false", "omit"},
		},
		{
			name: "ASCII userhash alternatives", challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", userhash=true`,
			user: "alice", pass: "secret", realm: "dav@example.com", nonce: "abc123nonce", algorithm: "SHA-256", userhash: "true",
			wantDetails:  []string{"default form=hashed", "unhashed userhash=false form=username policy=accepted", "missing userhash form=hashed policy=accepted"},
			wantRequests: 5, wantModes: []string{"default", "false", "omit"},
		},
		{
			name: "plain Digest not internationalized", challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth"`,
			user: "alice", pass: "secret", realm: "dav@example.com", nonce: "abc123nonce", algorithm: "SHA-256",
			want: harness.StatusSkip, wantDetails: []string{"offers no UTF-8 charset or userhash variant"}, wantRequests: 1,
		},
		{
			name: "Basic only", challenge: `Basic realm="dav"`, user: "alice", pass: "secret",
			want: harness.StatusSkip, wantDetails: []string{"no usable Digest challenge"}, wantRequests: 1,
		},
		{
			name: "anonymous access", anonymousStatus: 207, user: "alice", pass: "secret",
			want: harness.StatusSkip, wantDetails: []string{"no authentication challenge"}, wantRequests: 1,
		},
		{
			name: "default rejected", challenge: strictDigestInternationalRFCChallenge,
			user: "Jäsøn Doe", pass: "Secret, or not?", realm: "api@example.org", nonce: strictDigestInternationalRFCNonce, algorithm: "SHA-512-256", charset: "UTF-8", userhash: "true", defaultStatus: 401,
			want: harness.StatusFail, wantDetails: []string{"default internationalized Digest request returned HTTP 401, want 207"},
			wantRequests: 3, wantModes: []string{"default"},
		},
		{
			name: "unhashed alternative server error", challenge: strictDigestInternationalRFCChallenge,
			user: "Jäsøn Doe", pass: "Secret, or not?", realm: "api@example.org", nonce: strictDigestInternationalRFCNonce, algorithm: "SHA-512-256", charset: "UTF-8", userhash: "true", falseStatus: 500,
			want: harness.StatusFail, wantDetails: []string{"unhashed userhash=false returned HTTP 500"},
			wantRequests: 4, wantModes: []string{"default", "false"},
		},
		{
			name: "omitted userhash server error", challenge: strictDigestInternationalRFCChallenge,
			user: "Jäsøn Doe", pass: "Secret, or not?", realm: "api@example.org", nonce: strictDigestInternationalRFCNonce, algorithm: "SHA-512-256", charset: "UTF-8", userhash: "true", omitStatus: 500,
			want: harness.StatusFail, wantDetails: []string{"missing userhash returned HTTP 500"},
			wantRequests: 5, wantModes: []string{"default", "false", "omit"},
		},
		{
			name: "invalid userhash remains deferred", challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", userhash=invalid`,
			user: "alice", pass: "secret", realm: "dav@example.com", nonce: "abc123nonce", algorithm: "SHA-256", userhash: "invalid",
			want: harness.StatusSkip, wantDetails: []string{"no usable Digest challenge"}, wantRequests: 1,
		},
		{
			name: "non UTF-8 remains deferred", challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", charset=ISO-8859-1`,
			user: "alice", pass: "secret", realm: "dav@example.com", nonce: "abc123nonce", algorithm: "SHA-256", charset: "ISO-8859-1",
			want: harness.StatusSkip, wantDetails: []string{"no usable Digest challenge"}, wantRequests: 1,
		},
		{
			name: "invalid default response", challenge: strictDigestInternationalRFCChallenge,
			user: "Jäsøn Doe", pass: "wrong", expectedPass: "Secret, or not?", realm: "api@example.org", nonce: strictDigestInternationalRFCNonce, algorithm: "SHA-512-256", charset: "UTF-8", userhash: "true",
			want: harness.StatusFail, wantDetails: []string{"default internationalized Digest request returned HTTP 400, want 207"},
			wantRequests: 3, wantModes: []string{"default"}, wantValidationError: 1,
		},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := &strictDigestInternationalFake{
				user: profile.user, pass: profile.pass, expectedPass: profile.expectedPass, realm: profile.realm, nonce: profile.nonce,
				algorithm: profile.algorithm, charset: profile.charset, userhash: profile.userhash,
				defaultStatus: profile.defaultStatus, falseStatus: profile.falseStatus, omitStatus: profile.omitStatus,
			}
			fake.challenges = []string{profile.challenge}
			fake.anonymousStatus = profile.anonymousStatus
			items, exchanges := runStrictDigestInternationalFakeCase(t, fake)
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
			if got := strings.Join(fake.modes, ","); got != strings.Join(profile.wantModes, ",") {
				t.Errorf("Digest modes = %q, want %q", got, strings.Join(profile.wantModes, ","))
			}
			if len(fake.validationErrors) != profile.wantValidationError {
				t.Errorf("validation errors = %q, want %d", fake.validationErrors, profile.wantValidationError)
			}
			for _, exchange := range exchanges {
				if exchange.method != "PROPFIND" || exchange.path != "/cal/" || exchange.depth != "0" || exchange.body == "" {
					t.Errorf("exchange = %+v", exchange)
				}
			}
			t.Logf("requests=%d modes=%v detail=%s", len(exchanges), fake.modes, items[0].Detail)
		})
	}
}
