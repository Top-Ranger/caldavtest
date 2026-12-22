package client

import (
	"strings"
	"testing"
)

const digestInternationalRFCChallenge = `Digest realm="api@example.org", qop="auth", algorithm=SHA-512-256, nonce="5TsQWLVdgBdmrQ0XsxbDODV+57QdFR34I9HAbC/RVvkK", opaque="HRPCssKJSGjCrkzDg8OhwpzCiGPChXYjwrI2QmXDnsOS", charset=UTF-8, userhash=true`

const digestInternationalRFCResponse = "3798d4131c277846293534c3edc11bd8a5e4cdcbff78b05db9d95eeb1cec68a5"

const digestInternationalRFCUsernameHash = "793263caabb707a56211940d90411ea4a575adeccb7e360aeb624ed06ece9b0b"

func TestDigestAuthorizationRFC7616InternationalizationReportedErrata4897(t *testing.T) {
	challenge, err := parseDigestChallenge(digestInternationalRFCChallenge)
	if err != nil {
		t.Fatal(err)
	}
	cnonce := "NTg6RKcb9boFIAS3KrFK9BGeh+iDa/sm6jUMp2wds69v"
	wantHashed := `Digest username="` + digestInternationalRFCUsernameHash + `", realm="api@example.org", uri="/doe.json", algorithm=SHA-512-256, nonce="5TsQWLVdgBdmrQ0XsxbDODV+57QdFR34I9HAbC/RVvkK", nc=00000001, cnonce="NTg6RKcb9boFIAS3KrFK9BGeh+iDa/sm6jUMp2wds69v", qop=auth, response="` + digestInternationalRFCResponse + `", opaque="HRPCssKJSGjCrkzDg8OhwpzCiGPChXYjwrI2QmXDnsOS", userhash=true`
	for _, user := range []string{"Jäsøn Doe", "Ja\u0308søn Doe"} {
		header, ok := digestAuthorizationForChallenge("GET", "/doe.json", user, "Secret, or not?", challenge, cnonce, nil)
		if !ok {
			t.Fatal("hashed authorization was not built")
		}
		if header != wantHashed {
			t.Errorf("user %q header:\n%s\nwant:\n%s", user, header, wantHashed)
		}
	}
	wantUnhashed := `Digest username*=UTF-8''J%C3%A4s%C3%B8n%20Doe, realm="api@example.org", uri="/doe.json", algorithm=SHA-512-256, nonce="5TsQWLVdgBdmrQ0XsxbDODV+57QdFR34I9HAbC/RVvkK", nc=00000001, cnonce="NTg6RKcb9boFIAS3KrFK9BGeh+iDa/sm6jUMp2wds69v", qop=auth, response="` + digestInternationalRFCResponse + `", opaque="HRPCssKJSGjCrkzDg8OhwpzCiGPChXYjwrI2QmXDnsOS", userhash=false`
	header, ok := digestAuthorizationForChallengeSessionCountUserhash("GET", "/doe.json", "Ja\u0308søn Doe", "Secret, or not?", challenge, cnonce, 1, challenge.parameters["nonce"], cnonce, nil, digestUserhashFalse)
	if !ok {
		t.Fatal("username* authorization was not built")
	}
	if header != wantUnhashed {
		t.Errorf("username* header:\n%s\nwant:\n%s", header, wantUnhashed)
	}
	header, ok = digestAuthorizationForChallengeSessionCountUserhash("GET", "/doe.json", "Jäsøn Doe", "Secret, or not?", challenge, cnonce, 1, challenge.parameters["nonce"], cnonce, nil, digestUserhashOmit)
	if !ok {
		t.Fatal("omitted-userhash authorization was not built")
	}
	if !strings.Contains(header, `username="`+digestInternationalRFCUsernameHash+`"`) || strings.Contains(header, "userhash=") || !strings.Contains(header, `response="`+digestInternationalRFCResponse+`"`) {
		t.Errorf("omitted-userhash header = %q", header)
	}
}

func TestDigestInternationalizationNormalizesPassword(t *testing.T) {
	challenge, err := parseDigestChallenge(`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", charset=UTF-8, userhash=false`)
	if err != nil {
		t.Fatal(err)
	}
	header, ok := digestAuthorizationForChallenge("GET", "/dav/", "Ja\u0308søn Doe", "Cafe\u0301", challenge, "0123456789abcdef", nil)
	if !ok {
		t.Fatal("authorization was not built")
	}
	for _, want := range []string{`username*=UTF-8''J%C3%A4s%C3%B8n%20Doe`, `response="5493993557a257c7d47b3c6e2196b0f19f8e9aaf6bb998667ffa140a59c46a07"`, "userhash=false"} {
		if !strings.Contains(header, want) {
			t.Errorf("header = %q, want substring %q", header, want)
		}
	}
}

func TestDigestInternationalizationRspauthUsesNormalizedCredentials(t *testing.T) {
	challenge, err := parseDigestChallenge(`Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", charset=UTF-8, userhash=false`)
	if err != nil {
		t.Fatal(err)
	}
	client := &Client{user: "Ja\u0308søn Doe", pass: "Cafe\u0301"}
	authorization := digestRequestAuthorization{
		nonce: "abc123nonce", uri: "/dav/", qop: "auth",
		session: digestSession{challenge: challenge, realm: "dav@example.com", cnonce: "0123456789abcdef", nonceCount: 1},
	}
	if got, want := client.expectedDigestRspauth(authorization, nil), "0423050534d944b55d167d29925fc25c3d14074899a8f737ca10156d27a8454b"; got != want {
		t.Errorf("rspauth = %q, want %q", got, want)
	}
}

func TestDigestInternationalizationRejectsInvalidUTF8(t *testing.T) {
	challenge, err := parseDigestChallenge(digestInternationalRFCChallenge)
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []struct {
		user string
		pass string
	}{
		{user: string([]byte{0xff}), pass: "Secret, or not?"},
		{user: "Jäsøn Doe", pass: string([]byte{0xff})},
	} {
		if header, ok := digestAuthorizationForChallenge("GET", "/doe.json", profile.user, profile.pass, challenge, "NTg6RKcb9boFIAS3KrFK9BGeh+iDa/sm6jUMp2wds69v", nil); ok {
			t.Errorf("invalid UTF-8 produced header %q", header)
		}
	}
}

func TestDigestExtValue(t *testing.T) {
	for _, profile := range []struct {
		value string
		want  string
	}{
		{value: "Jäsøn Doe", want: "J%C3%A4s%C3%B8n%20Doe"},
		{value: "AZaz09!#$&+-.^_`|~", want: "AZaz09!#$&+-.^_`|~"},
		{value: "a b%ç", want: "a%20b%25%C3%A7"},
		{value: "", want: ""},
	} {
		if got := digestExtValue(profile.value); got != profile.want {
			t.Errorf("digestExtValue(%q) = %q, want %q", profile.value, got, profile.want)
		}
	}
}

func TestDigestChallengeInternationalization(t *testing.T) {
	charset, userhash, ok := DigestChallengeInternationalization([]string{digestInternationalRFCChallenge})
	if !ok || !strings.EqualFold(charset, "UTF-8") || userhash != "true" {
		t.Fatalf("features = %q/%q/%v", charset, userhash, ok)
	}
	if _, _, ok := DigestChallengeInternationalization([]string{`Digest realm="dav", nonce="n", algorithm=SHA-256, qop="auth", userhash=invalid`}); ok {
		t.Error("invalid userhash challenge was supported")
	}
}

func TestDigestAuthorizationInternationalization(t *testing.T) {
	client := &Client{}
	if _, _, ok := client.DigestAuthorizationInternationalization(); ok {
		t.Error("empty session reported internationalization features")
	}
	client.digest = &digestSession{challenge: digestChallenge{parameters: map[string]string{"charset": "UTF-8", "userhash": "true"}}}
	charset, userhash, ok := client.DigestAuthorizationInternationalization()
	if !ok || charset != "UTF-8" || userhash != "true" {
		t.Errorf("session features = %q/%q/%v", charset, userhash, ok)
	}
}
