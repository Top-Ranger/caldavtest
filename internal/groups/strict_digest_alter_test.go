package groups

import (
	"errors"
	"strings"
	"testing"
)

const strictDigestAlterRFCHeader = `Digest username="Mufasa", realm="http-auth@example.org", uri="/dir/index.html", algorithm=MD5, nonce="7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", nc=00000001, cnonce="f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ", qop=auth, response="8ca523f5e9506fed4657c9700eebdbec", opaque="FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS"`

func strictDigestAlterValues(t *testing.T, value string) map[string]string {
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

func TestStrictDigestAlterRFCReferenceAndReordering(t *testing.T) {
	values := strictDigestAlterValues(t, strictDigestAlterRFCHeader)
	for name, want := range map[string]string{
		"username": "Mufasa", "realm": "http-auth@example.org", "uri": "/dir/index.html", "algorithm": "MD5",
		"nonce": "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v", "nc": "00000001",
		"cnonce": "f2/wE4q74E6zIJEtWaHKaf5wv/H5QzzpXusqGemxURZJ", "qop": "auth",
		"response": "8ca523f5e9506fed4657c9700eebdbec", "opaque": "FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS",
	} {
		if values[name] != want {
			t.Errorf("%s = %q, want %q", name, values[name], want)
		}
	}
	reordered, err := strictDigestAlterAuthorization(strictDigestAlterRFCHeader, "reordered-valid", "")
	if err != nil {
		t.Fatal(err)
	}
	reorderedValues := strictDigestAlterValues(t, reordered)
	for name, want := range values {
		if reorderedValues[name] != want {
			t.Errorf("reordered %s = %q, want %q", name, reorderedValues[name], want)
		}
	}
	if strings.HasPrefix(reordered, "Digest username=") || !strings.HasPrefix(reordered, "Digest opaque=") {
		t.Errorf("parameter order was not reversed: %q", reordered)
	}
}

func TestStrictDigestAlterQuotedSemantics(t *testing.T) {
	original := `Digest realm="dav,example", nonce="n\"1", opaque="op\\a", algorithm=SHA-256, response="abc"`
	values := strictDigestAlterValues(t, original)
	if values["realm"] != "dav,example" || values["nonce"] != `n"1` || values["opaque"] != `op\a` {
		t.Fatalf("quoted values = %+v", values)
	}
	header, err := strictDigestParseAuthHeader(original)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip := strictDigestAlterValues(t, header.String())
	for name, want := range values {
		if roundTrip[name] != want {
			t.Errorf("round-trip %s = %q, want %q", name, roundTrip[name], want)
		}
	}
}

func TestStrictDigestAlterVariants(t *testing.T) {
	for _, alteration := range []string{"missing-username", "missing-nonce", "missing-uri", "missing-response", "missing-cnonce", "missing-nc", "missing-qop"} {
		t.Run(alteration, func(t *testing.T) {
			altered, err := strictDigestAlterAuthorization(strictDigestAlterRFCHeader, alteration, "")
			if err != nil {
				t.Fatal(err)
			}
			name := strings.TrimPrefix(alteration, "missing-")
			if _, exists := strictDigestAlterValues(t, altered)[name]; exists {
				t.Errorf("%s remains in %q", name, altered)
			}
		})
	}
	for _, profile := range []struct {
		alteration string
		name       string
		want       string
	}{
		{alteration: "altered-nonce", name: "nonce", want: "7ypf/xlj9XXwfDPEoM4URrv/xwf94BcCAzFZH4GiTo0v-altered"},
		{alteration: "altered-opaque", name: "opaque", want: "FQhe/qaU925kfnzjCev0ciny7QMkPqMAFRtzCUYo5tdS-altered"},
		{alteration: "altered-qop", name: "qop", want: "auth-int"},
		{alteration: "uri-mismatch", name: "uri", want: "/other"},
	} {
		t.Run(profile.alteration, func(t *testing.T) {
			alternate := ""
			if profile.alteration == "uri-mismatch" {
				alternate = "/other"
			}
			altered, err := strictDigestAlterAuthorization(strictDigestAlterRFCHeader, profile.alteration, alternate)
			if err != nil {
				t.Fatal(err)
			}
			if got := strictDigestAlterValues(t, altered)[profile.name]; got != profile.want {
				t.Errorf("%s = %q, want %q", profile.name, got, profile.want)
			}
		})
	}
	altered, err := strictDigestAlterAuthorization(strictDigestAlterRFCHeader, "invalid-response", "")
	if err != nil {
		t.Fatal(err)
	}
	response := strictDigestAlterValues(t, altered)["response"]
	if response == "8ca523f5e9506fed4657c9700eebdbec" || len(response) != 32 {
		t.Errorf("invalid response = %q", response)
	}
	malformed, err := strictDigestAlterAuthorization(strictDigestAlterRFCHeader, "malformed", "")
	if err != nil || malformed != `Digest username="unterminated` {
		t.Errorf("malformed = %q, %v", malformed, err)
	}
}

func TestStrictDigestAlterNotApplicable(t *testing.T) {
	legacy := `Digest username="alice", realm="dav@example.com", nonce="abc123nonce", uri="/dav/", algorithm=MD5, response="3323aa262360e6f1b1ad6e60eff3f0e0"`
	for _, alteration := range []string{"missing-cnonce", "missing-nc", "missing-qop", "uri-mismatch"} {
		if _, err := strictDigestAlterAuthorization(legacy, alteration, ""); !errors.Is(err, errStrictDigestAlterationNotApplicable) {
			t.Errorf("%s error = %v", alteration, err)
		}
	}
	if _, err := strictDigestAlterAuthorization(`Digest response=""`, "invalid-response", ""); err == nil {
		t.Error("empty response was accepted")
	}
}
