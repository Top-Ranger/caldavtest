package groups

import (
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func strictDigestDualValues(t *testing.T, value string) map[string]string {
	t.Helper()
	header, err := strictDigestParseAuthHeader(value)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]string{}
	for _, parameter := range header.parameters {
		values[parameter.name] = parameter.value
	}
	return values
}

func TestStrictDigestDualAuthorizationVariants(t *testing.T) {
	base := `Digest username="alice", realm="dav@example.com", uri="/dav/", algorithm=SHA-256, nonce="abc123nonce", nc=00000001, cnonce="0123456789abcdef", qop=auth, response="abc", userhash=false`
	for _, variant := range strictDigestDualVariants {
		t.Run(variant.name, func(t *testing.T) {
			dual, err := strictDigestDualAuthorization(base, "alice", variant)
			if err != nil {
				t.Fatal(err)
			}
			values := strictDigestDualValues(t, dual)
			for name, want := range map[string]string{"username": "alice", "username*": "UTF-8''alice", "response": "abc", "userhash": "false", "nonce": "abc123nonce", "nc": "00000001"} {
				if values[name] != want {
					t.Errorf("%s = %q, want %q in %q", name, values[name], want, dual)
				}
			}
			switch variant.name {
			case "username-first":
				if !strings.HasPrefix(dual, `Digest username="alice", username*=UTF-8''alice, realm=`) {
					t.Errorf("username-first order = %q", dual)
				}
			case "star-first":
				if !strings.HasPrefix(dual, `Digest username*=UTF-8''alice, username="alice", realm=`) {
					t.Errorf("star-first order = %q", dual)
				}
			case "reordered-mixed-case":
				if !strings.HasPrefix(dual, `Digest USERNAME* = UTF-8''alice, Username = "alice", userhash=false, response="abc"`) {
					t.Errorf("mixed-case/reordered header = %q", dual)
				}
			}
		})
	}
}

func TestStrictDigestDualAuthorizationPreservesIdentityPolicy(t *testing.T) {
	hashed := `Digest username="793263caabb707a56211940d90411ea4a575adeccb7e360aeb624ed06ece9b0b", realm="api@example.org", uri="/doe.json", algorithm=SHA-512-256, nonce="5TsQWLVdgBdmrQ0XsxbDODV+57QdFR34I9HAbC/RVvkK", nc=00000001, cnonce="NTg6RKcb9boFIAS3KrFK9BGeh+iDa/sm6jUMp2wds69v", qop=auth, response="3798d4131c277846293534c3edc11bd8a5e4cdcbff78b05db9d95eeb1cec68a5", userhash=true`
	dual, err := strictDigestDualAuthorization(hashed, "Jäsøn Doe", strictDigestDualVariants[0])
	if err != nil {
		t.Fatal(err)
	}
	values := strictDigestDualValues(t, dual)
	if values["username"] != "793263caabb707a56211940d90411ea4a575adeccb7e360aeb624ed06ece9b0b" || values["username*"] != "UTF-8''J%C3%A4s%C3%B8n%20Doe" || values["userhash"] != "true" || values["response"] != "3798d4131c277846293534c3edc11bd8a5e4cdcbff78b05db9d95eeb1cec68a5" {
		t.Errorf("hashed dual values = %+v", values)
	}
	star := `Digest username*=UTF-8''J%C3%A4s%C3%B8n%20Doe, realm="api@example.org", uri="/doe.json", algorithm=SHA-512-256, nonce="5TsQWLVdgBdmrQ0XsxbDODV+57QdFR34I9HAbC/RVvkK", nc=00000001, cnonce="NTg6RKcb9boFIAS3KrFK9BGeh+iDa/sm6jUMp2wds69v", qop=auth, response="3798d4131c277846293534c3edc11bd8a5e4cdcbff78b05db9d95eeb1cec68a5", userhash=false`
	dual, err = strictDigestDualAuthorization(star, "Jäsøn Doe", strictDigestDualVariants[1])
	if err != nil {
		t.Fatal(err)
	}
	values = strictDigestDualValues(t, dual)
	if values["username"] != "Jäsøn Doe" || values["username*"] != "UTF-8''J%C3%A4s%C3%B8n%20Doe" || values["userhash"] != "false" || values["response"] != "3798d4131c277846293534c3edc11bd8a5e4cdcbff78b05db9d95eeb1cec68a5" {
		t.Errorf("username* dual values = %+v", values)
	}
}

func TestStrictDigestDualAuthorizationRejectsInvalidControls(t *testing.T) {
	for _, base := range []string{
		`Digest username="alice", username*=UTF-8''alice, response="abc"`,
		`Digest realm="dav", response="abc"`,
		`Digest username*=UTF-8''alice, response="abc", userhash=true`,
	} {
		if dual, err := strictDigestDualAuthorization(base, "alice", strictDigestDualVariants[0]); err == nil {
			t.Errorf("invalid control produced %q", dual)
		}
	}
	if dual, err := strictDigestDualAuthorization(`Digest username="alice", response="abc"`, string([]byte{0xff}), strictDigestDualVariants[0]); err == nil {
		t.Errorf("invalid UTF-8 produced %q", dual)
	}
}

func TestStrictDigestDualUser(t *testing.T) {
	if got, err := strictDigestDualUser("Ja\u0308søn Doe", "UTF-8"); err != nil || got != "Jäsøn Doe" {
		t.Errorf("UTF-8 user = %q, %v", got, err)
	}
	if got, err := strictDigestDualUser("Ja\u0308søn Doe", ""); err != nil || got != "Ja\u0308søn Doe" {
		t.Errorf("charset-absent user = %q, %v", got, err)
	}
	for _, profile := range []struct {
		user    string
		charset string
	}{
		{user: string([]byte{0xff})},
		{user: "alice:admin"},
		{user: "alice", charset: "ISO-8859-1"},
	} {
		if user, err := strictDigestDualUser(profile.user, profile.charset); err == nil {
			t.Errorf("invalid user %q/%q was accepted as %q", profile.user, profile.charset, user)
		}
	}
}

func TestStrictDigestDualProtectedData(t *testing.T) {
	for _, profile := range []struct {
		name      string
		body      string
		protected string
		want      bool
	}{
		{name: "empty", want: false},
		{name: "plain error", body: "bad request", want: false},
		{name: "empty multistatus", body: `<D:multistatus xmlns:D="DAV:"/>`, want: false},
		{name: "protected multistatus", body: `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/cal/</D:href></D:response></D:multistatus>`, want: true},
		{name: "baseline echo", body: "prefix baseline suffix", protected: "baseline", want: true},
	} {
		t.Run(profile.name, func(t *testing.T) {
			response := &client.Response{Body: []byte(profile.body)}
			if got := strictDigestDualProtectedData(response, []byte(profile.protected)); got != profile.want {
				t.Errorf("protected data = %t, want %t", got, profile.want)
			}
		})
	}
}

func strictDigestDualRequestCount(requests []strictDigestWriteFakeRequest) int {
	count := 0
	for _, request := range requests {
		if request.dual {
			count++
		}
	}
	return count
}

func TestStrictDigestDualEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name            string
		legacy          bool
		basicOnly       bool
		anonymousStatus int
		authInt         bool
		postSupported   bool
		postNoop        bool
		dualStatus      int
		want            harness.Status
		wantDetails     []string
		wantRequests    int
		wantDuals       int
	}{
		{name: "compliant PUT and POST", postSupported: true, wantDetails: []string{"PROPFIND username-first status=400 protected-data=false", "PUT probes=6 statuses=map[400:6]", "POST probes=3 statuses=map[400:3]"}, wantRequests: 77, wantDuals: 10},
		{name: "appropriate 401 rejection", postSupported: true, dualStatus: 401, wantDetails: []string{"PUT probes=6 statuses=map[401:6]", "POST probes=3 statuses=map[401:3]"}, wantRequests: 77, wantDuals: 10},
		{name: "legacy PUT only", legacy: true, postSupported: true, wantDetails: []string{"PUT probes=6 statuses=map[400:6]", "POST dual probes not exercised"}, wantRequests: 41, wantDuals: 7},
		{name: "auth int PUT and POST", authInt: true, postSupported: true, wantDetails: []string{"PUT probes=6 statuses=map[400:6]", "POST probes=3 statuses=map[400:3]"}, wantRequests: 77, wantDuals: 10},
		{name: "POST unsupported", wantDetails: []string{"POST control returned HTTP 405"}, wantRequests: 47, wantDuals: 7},
		{name: "POST no observable member", postSupported: true, postNoop: true, wantDetails: []string{"POST control produced no observable member"}, wantRequests: 47, wantDuals: 7},
		{name: "no Digest challenge", basicOnly: true, want: harness.StatusSkip, wantDetails: []string{"no usable Digest challenge"}, wantRequests: 1},
		{name: "anonymous access", anonymousStatus: 207, want: harness.StatusSkip, wantDetails: []string{"no authentication challenge"}, wantRequests: 1},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictDigestWriteFake()
			fake.legacy = profile.legacy
			fake.basicOnly = profile.basicOnly
			fake.anonymousStatus = profile.anonymousStatus
			fake.authInt = profile.authInt
			fake.postSupported = profile.postSupported
			fake.postNoop = profile.postNoop
			fake.dualStatus = profile.dualStatus
			items, requests, objects, collections := runStrictDigestWriteFakeCaseID(t, fake, "19f.14a-digest-duplicate-usernames")
			wanted := profile.want
			if wanted == "" {
				wanted = harness.StatusPass
			}
			if len(items) != 1 || items[0].Status != wanted {
				for _, request := range requests {
					t.Logf("request: %+v", request)
				}
				t.Fatalf("result = %+v, want %s", items, wanted)
			}
			for _, detail := range profile.wantDetails {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("detail = %q, want substring %q", items[0].Detail, detail)
				}
			}
			if len(requests) != profile.wantRequests {
				t.Errorf("requests = %d, want %d", len(requests), profile.wantRequests)
			}
			if got := strictDigestDualRequestCount(requests); got != profile.wantDuals {
				t.Errorf("dual requests = %d, want %d", got, profile.wantDuals)
			}
			if objects != 0 || collections != 1 {
				t.Errorf("residual objects/collections = %d/%d", objects, collections)
			}
			t.Logf("requests=%d detail=%s", len(requests), items[0].Detail)
		})
	}
}

func TestStrictDigestDualInvalidIdentity(t *testing.T) {
	fake := newStrictDigestWriteFake()
	fake.configuredUser = "alice:admin"
	items, requests, objects, collections := runStrictDigestWriteFakeCaseID(t, fake, "19f.14a-digest-duplicate-usernames")
	if len(items) != 1 || items[0].Status != harness.StatusSkip {
		t.Fatalf("result = %+v, want SKIP", items)
	}
	if !strings.Contains(items[0].Detail, "duplicate-username vector not exercised") {
		t.Fatalf("detail = %q", items[0].Detail)
	}
	if len(requests) < 2 {
		t.Fatalf("requests = %d, want valid-control interaction", len(requests))
	}
	if got := strictDigestDualRequestCount(requests); got != 0 {
		t.Fatalf("dual requests = %d, want 0", got)
	}
	if objects != 0 || collections != 1 {
		t.Fatalf("residual objects/collections = %d/%d", objects, collections)
	}
}

func TestStrictDigestDualFaults(t *testing.T) {
	for _, profile := range []struct {
		name              string
		postSupported     bool
		dualStatus        int
		dualMethod        string
		dualAccept        bool
		dualMutate        bool
		dualExistingOnly  bool
		dualProtected     bool
		postControlStatus int
		postControlMutate bool
		wanted            harness.Status
		wantDetails       []string
		wantRequests      int
		wantDuals         int
	}{
		{name: "PROPFIND authentication bypass", dualMethod: "PROPFIND", dualAccept: true, wantDetails: []string{"PROPFIND username-first returned HTTP 207", "returned protected data"}, wantRequests: 11, wantDuals: 1},
		{name: "PROPFIND wrong status", dualMethod: "PROPFIND", dualStatus: 500, wantDetails: []string{"PROPFIND username-first returned HTTP 500"}, wantRequests: 11, wantDuals: 1},
		{name: "PUT authentication bypass", dualMethod: http.MethodPut, dualAccept: true, wantDetails: []string{"PUT username-first create returned HTTP 201", "target exists after rejected create"}, wantRequests: 15, wantDuals: 2},
		{name: "PUT create mutation", dualMethod: http.MethodPut, dualStatus: 403, dualMutate: true, wantDetails: []string{"target exists after rejected create"}, wantRequests: 15, wantDuals: 2},
		{name: "PUT overwrite mutation", dualMethod: http.MethodPut, dualStatus: 403, dualMutate: true, dualExistingOnly: true, wantDetails: []string{"stored representation or ETag changed"}, wantRequests: 21, wantDuals: 3},
		{name: "PUT protected data", dualMethod: http.MethodPut, dualStatus: 401, dualProtected: true, wantDetails: []string{"PUT username-first create returned protected data"}, wantRequests: 15, wantDuals: 2},
		{name: "POST authentication bypass", postSupported: true, dualMethod: http.MethodPost, dualAccept: true, wantDetails: []string{"POST username-first returned HTTP 201", "changed collection state"}, wantRequests: 62, wantDuals: 8},
		{name: "POST mutation", postSupported: true, dualMethod: http.MethodPost, dualStatus: 403, dualMutate: true, wantDetails: []string{"POST username-first changed collection state"}, wantRequests: 60, wantDuals: 8},
		{name: "POST control unauthorized", postSupported: true, postControlStatus: 401, wanted: harness.StatusError, wantDetails: []string{"POST control returned HTTP 401"}, wantRequests: 48, wantDuals: 7},
		{name: "POST control hidden mutation", postSupported: true, postControlStatus: 403, postControlMutate: true, wanted: harness.StatusError, wantDetails: []string{"rejected POST control changed state"}, wantRequests: 50, wantDuals: 7},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictDigestWriteFake()
			fake.postSupported = profile.postSupported
			fake.dualStatus = profile.dualStatus
			fake.dualMethod = profile.dualMethod
			fake.dualAccept = profile.dualAccept
			fake.dualMutate = profile.dualMutate
			fake.dualExistingOnly = profile.dualExistingOnly
			fake.dualProtected = profile.dualProtected
			fake.postControlStatus = profile.postControlStatus
			fake.postControlMutate = profile.postControlMutate
			items, requests, objects, collections := runStrictDigestWriteFakeCaseID(t, fake, "19f.14a-digest-duplicate-usernames")
			wanted := profile.wanted
			if wanted == "" {
				wanted = harness.StatusFail
			}
			if len(items) != 1 || items[0].Status != wanted {
				t.Fatalf("result = %+v, want %s", items, wanted)
			}
			for _, detail := range profile.wantDetails {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("detail = %q, want substring %q", items[0].Detail, detail)
				}
			}
			if len(requests) != profile.wantRequests {
				t.Errorf("requests = %d, want %d", len(requests), profile.wantRequests)
			}
			if got := strictDigestDualRequestCount(requests); got != profile.wantDuals {
				t.Errorf("dual requests = %d, want %d", got, profile.wantDuals)
			}
			if objects != 0 || collections != 1 {
				t.Errorf("residual objects/collections = %d/%d", objects, collections)
			}
			t.Logf("requests=%d detail=%s", len(requests), items[0].Detail)
		})
	}
}
