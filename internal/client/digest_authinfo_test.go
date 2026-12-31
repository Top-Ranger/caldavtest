package client

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

const digestAuthInfoChallenge = `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`
const digestAuthInfoValid = `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", cnonce="0123456789abcdef", nc=00000001, qop=auth`

func testDigestAuthInfoHeader(t *testing.T, header, wantError, wantWarning string) {
	t.Helper()
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: digestAuthInfoChallenge},
		{scheme: "digest", status: 200, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", authenticationInfo: []string{header}},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef")
	response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != 200 {
		t.Fatalf("status = %d, want 200", response.Status)
	}
	if wantError == "" && response.DigestError() != "" || wantError != "" && !strings.Contains(response.DigestError(), wantError) {
		t.Errorf("DigestError = %q, want %q", response.DigestError(), wantError)
	}
	if wantWarning == "" && response.DigestWarning() != "" || wantWarning != "" && !strings.Contains(response.DigestWarning(), wantWarning) {
		t.Errorf("DigestWarning = %q, want %q", response.DigestWarning(), wantWarning)
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("requests = %d, want 2", got)
	}
}

func TestDigestAuthenticationInfoValidAuth(t *testing.T) {
	t.Run("auth", func(t *testing.T) {
		testDigestAuthInfoHeader(t, digestAuthInfoValid, "", "")
	})
	t.Run("uppercase names and hexadecimal", func(t *testing.T) {
		testDigestAuthInfoHeader(t, `RSPAUTH="3737BD3E6374AB313BA2CA573C1E6E182ECC03382F229C4EC14DFF79C1360B8C", CNONCE="0123456789abcdef", NC=00000001, QOP=AUTH`, "", "")
	})
}

func TestDigestAuthenticationInfoNC2(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: digestAuthInfoChallenge},
		{scheme: "digest", status: 204, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56"},
		{scheme: "digest", status: 200, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000002", opaque: "op1", response: "6964e0c87503ea8db099908b3de14a2ca5409db6b1097723bb168da251f4bff3", authenticationInfo: []string{`rspauth="83f684b9f39e22af7e05b00f8a5996b44668de451db3011df0ab8aa314e50ca4", cnonce="0123456789abcdef", nc=00000002, qop=auth`}},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef")
	for _, wantStatus := range []int{204, 200} {
		response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"})
		if err != nil {
			t.Fatal(err)
		}
		if response.Status != wantStatus || response.DigestError() != "" || response.DigestWarning() != "" {
			t.Errorf("response status/error/warning = %d/%q/%q", response.Status, response.DigestError(), response.DigestWarning())
		}
	}
	if got := requests.Load(); got != 3 {
		t.Errorf("requests = %d, want 3", got)
	}
}

func TestDigestAuthenticationInfoAuthInt(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth-int", opaque="op1"`, requestBody: "request"},
		{scheme: "digest", status: 200, qop: "auth-int", nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "a24fbaef951d47d5a31f0d019a8f05d79a6ec5a838f7d1963b4ea961a410a228", authenticationInfo: []string{`rspauth="0e8f48846eaf87ce5c8a6f6851c67b513fa55e9b6220c3542ac25c1f5e2f4508", cnonce="0123456789abcdef", nc=00000001, qop=auth-int`}, requestBody: "request", responseBody: "reply"},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef")
	response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/", Body: []byte("request")})
	if err != nil {
		t.Fatal(err)
	}
	if response.Status != 200 || string(response.Body) != "reply" || response.DigestError() != "" || response.DigestWarning() != "" {
		t.Errorf("response = %d %q %q %q", response.Status, response.Body, response.DigestError(), response.DigestWarning())
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("requests = %d, want 2", got)
	}
}

func TestDigestAuthenticationInfoSessionPrime(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256-sess, qop="auth", opaque="op1"`},
		{scheme: "digest", status: 200, algorithm: "SHA-256-sess", nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "c05260a682d1e870c3cbf2be7f5a41065bf92794fe9e86be54a9dca27a92cd66", authenticationInfo: []string{`rspauth="eef2e3a0b93e52520dbf90f7aa579406fee912c45abf5b32e9f8bf15017d8fdf", cnonce="0123456789abcdef", nc=00000001, qop=auth, nextnonce="def456nonce"`}},
		{scheme: "digest", status: 200, algorithm: "SHA-256-sess", nonce: "def456nonce", cnonce: "fedcba9876543210", nc: "00000001", opaque: "op1", response: "3562abc352518aab1f31dffcf270f7ad0a61ebc02f91e373a216ff79177bf618", authenticationInfo: []string{`rspauth="6a8dcad3e511d43f1e8de41ef884429c9273ff431887046a9f5320315b2bd06b", cnonce="fedcba9876543210", nc=00000001, qop=auth`}},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210")
	for i := 0; i < 2; i++ {
		response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"})
		if err != nil {
			t.Fatal(err)
		}
		if response.Status != 200 || response.DigestError() != "" || response.DigestWarning() != "" {
			t.Errorf("response %d status/error/warning = %d/%q/%q", i+1, response.Status, response.DigestError(), response.DigestWarning())
		}
	}
	if got := requests.Load(); got != 3 {
		t.Errorf("requests = %d, want 3", got)
	}
}

func TestDigestAuthenticationInfoLegacy(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=MD5, opaque="op1"`},
		{scheme: "digest", status: 200, algorithm: "MD5", qop: "-", nonce: "abc123nonce", opaque: "op1", response: "3323aa262360e6f1b1ad6e60eff3f0e0", authenticationInfo: []string{`rspauth="acc6738c0d53303ad17f444e36c84e67", nextnonce="def456nonce"`}},
		{scheme: "digest", status: 204, algorithm: "MD5", qop: "-", nonce: "def456nonce", opaque: "op1", response: "326d9f2894645b6f8ff572bf1320c78a"},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210")
	for _, wantStatus := range []int{200, 204} {
		response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"})
		if err != nil {
			t.Fatal(err)
		}
		if response.Status != wantStatus || response.DigestError() != "" || response.DigestWarning() != "" {
			t.Errorf("response status/error/warning = %d/%q/%q", response.Status, response.DigestError(), response.DigestWarning())
		}
	}
	if got := requests.Load(); got != 3 {
		t.Errorf("requests = %d, want 3", got)
	}
}

func TestDigestAuthenticationInfoRepeatedFields(t *testing.T) {
	for _, profile := range []struct {
		name   string
		values []string
	}{
		{name: "split parameters", values: []string{`nc=00000001, rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c"`, `qop=auth, cnonce="0123456789abcdef"`}},
		{name: "reordered fields and OWS", values: []string{` QOP = auth , CNONCE = "0123456789abcdef" `, ` RSPAUTH = "3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c" , NC = 00000001 `}},
	} {
		t.Run(profile.name, func(t *testing.T) {
			server, requests := digestScriptServer(t, []digestScriptStep{
				{scheme: "basic", status: 401, challenge: digestAuthInfoChallenge},
				{scheme: "digest", status: 200, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", authenticationInfo: profile.values},
			})
			client := digestSessionClient(t, server.URL, "0123456789abcdef")
			response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"})
			if err != nil {
				t.Fatal(err)
			}
			if response.DigestError() != "" || response.DigestWarning() != "" || len(response.AuthenticationInfoValues()) != 2 {
				t.Errorf("error/warning/values = %q/%q/%d", response.DigestError(), response.DigestWarning(), len(response.AuthenticationInfoValues()))
			}
			if got := requests.Load(); got != 2 {
				t.Errorf("requests = %d, want 2", got)
			}
		})
	}
}

func TestDigestAuthenticationInfoInvalidTrailer(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: digestAuthInfoChallenge},
		{scheme: "digest", status: 200, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", trailerAuthInfo: []string{`rspauth="0000000000000000000000000000000000000000000000000000000000000000", cnonce="0123456789abcdef", nc=00000001, qop=auth`}},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef")
	response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(response.DigestError(), "rspauth mismatch") || len(response.AuthenticationInfoValues()) != 1 {
		t.Errorf("error/values = %q/%d", response.DigestError(), len(response.AuthenticationInfoValues()))
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("requests = %d, want 2", got)
	}
}

func TestDigestAuthenticationInfoNextNonceTrailer(t *testing.T) {
	server, requests := digestScriptServer(t, []digestScriptStep{
		{scheme: "basic", status: 401, challenge: digestAuthInfoChallenge},
		{scheme: "digest", status: 200, nonce: "abc123nonce", cnonce: "0123456789abcdef", nc: "00000001", opaque: "op1", response: "7f3b517af83896dfac9edfedd4cfd3cfd8b2ef31f180fad6040385d7ecf50a56", trailerAuthInfo: []string{digestAuthInfoValid + `, nextnonce="def456nonce"`}},
		{scheme: "digest", status: 204, nonce: "def456nonce", cnonce: "fedcba9876543210", nc: "00000001", opaque: "op1", response: "c3507fd8b086fa975162fa94215b44fcfef7a64fb84a0ae66ec1563b210bd2ad"},
	})
	client := digestSessionClient(t, server.URL, "0123456789abcdef", "fedcba9876543210")
	for _, wantStatus := range []int{200, 204} {
		response, err := client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/"})
		if err != nil {
			t.Fatal(err)
		}
		if response.Status != wantStatus || response.DigestError() != "" || response.DigestWarning() != "" {
			t.Errorf("response status/error/warning = %d/%q/%q", response.Status, response.DigestError(), response.DigestWarning())
		}
	}
	if got := requests.Load(); got != 3 {
		t.Errorf("requests = %d, want 3", got)
	}
}

func TestDigestAuthenticationInfoRequiredParameters(t *testing.T) {
	for _, profile := range []struct {
		name        string
		header      string
		wantError   string
		wantWarning string
	}{
		{name: "nextnonce only", header: `nextnonce="def456nonce"`, wantError: "missing rspauth", wantWarning: "response qop does not match"},
		{name: "missing rspauth", header: `cnonce="0123456789abcdef", nc=00000001, qop=auth`, wantError: "missing rspauth"},
		{name: "missing cnonce", header: `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", nc=00000001, qop=auth`, wantError: "missing cnonce"},
		{name: "missing nc", header: `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", cnonce="0123456789abcdef", qop=auth`, wantError: "missing nc"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			testDigestAuthInfoHeader(t, profile.header, profile.wantError, profile.wantWarning)
		})
	}
}

func TestDigestAuthenticationInfoAgreementFaults(t *testing.T) {
	for _, profile := range []struct {
		name      string
		header    string
		wantError string
	}{
		{name: "malformed", header: `rspauth="unterminated`, wantError: "malformed parameters"},
		{name: "duplicate", header: digestAuthInfoValid + `, rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c"`, wantError: "malformed parameters"},
		{name: "cnonce mismatch", header: `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", cnonce="fedcba9876543210", nc=00000001, qop=auth`, wantError: "cnonce mismatch"},
		{name: "nc mismatch", header: `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", cnonce="0123456789abcdef", nc=00000002, qop=auth`, wantError: "nc mismatch"},
		{name: "short nc", header: `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", cnonce="0123456789abcdef", nc=1, qop=auth`, wantError: "invalid nc"},
		{name: "nonhex nc", header: `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", cnonce="0123456789abcdef", nc=0000000g, qop=auth`, wantError: "invalid nc"},
		{name: "rspauth mismatch", header: `rspauth="0000000000000000000000000000000000000000000000000000000000000000", cnonce="0123456789abcdef", nc=00000001, qop=auth`, wantError: "rspauth mismatch"},
		{name: "invalid rspauth hex", header: `rspauth="xyz", cnonce="0123456789abcdef", nc=00000001, qop=auth`, wantError: "rspauth mismatch"},
		{name: "unknown response qop", header: `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", cnonce="0123456789abcdef", nc=00000001, qop=auth-conf`, wantError: "invalid response qop"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			testDigestAuthInfoHeader(t, profile.header, profile.wantError, "")
		})
	}
}

func TestDigestAuthenticationInfoQopWarnings(t *testing.T) {
	for _, profile := range []struct {
		name   string
		header string
	}{
		{name: "different qop", header: `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", cnonce="0123456789abcdef", nc=00000001, qop=auth-int`},
		{name: "omitted qop", header: `rspauth="3737bd3e6374ab313ba2ca573c1e6e182ecc03382f229c4ec14dff79c1360b8c", cnonce="0123456789abcdef", nc=00000001`},
	} {
		t.Run(profile.name, func(t *testing.T) {
			testDigestAuthInfoHeader(t, profile.header, "", "response qop does not match request qop")
		})
	}
}
