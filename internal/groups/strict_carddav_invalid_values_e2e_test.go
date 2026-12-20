package groups

import (
	"bytes"
	"context"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictInvalidCardFake struct {
	*strictMalformedCardFake
	semanticNormalize bool
	mutateValid       bool
}

func strictInvalidCardWriteResponse(w http.ResponseWriter, recorder *httptest.ResponseRecorder) {
	for name, values := range recorder.Header() {
		w.Header()[name] = values
	}
	status := recorder.Code
	if status == 0 {
		status = 200
	}
	w.WriteHeader(status)
	_, _ = w.Write(recorder.Body.Bytes())
}

func strictInvalidCardResponseVersion(body []byte, accept string) string {
	if accept != "" {
		_, parameters, err := mime.ParseMediaType(accept)
		if err == nil && parameters["version"] != "" {
			return parameters["version"]
		}
	}
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "VERSION:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "VERSION:"))
		}
	}
	return "3.0"
}

func (f *strictInvalidCardFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimSuffix(r.URL.Path, "/")
	if r.Method == "GET" && f.semanticNormalize {
		recorder := httptest.NewRecorder()
		f.strictMalformedCardFake.ServeHTTP(recorder, r)
		if recorder.Code == 200 && r.Header.Get("Accept") != "" {
			body := recorder.Body.Bytes()
			version := strictInvalidCardResponseVersion(body, r.Header.Get("Accept"))
			body = strictBoundaryReferenceNormalize(body, version, "semantic")
			recorder.Body.Reset()
			_, _ = recorder.Body.Write(body)
		}
		strictInvalidCardWriteResponse(w, recorder)
		return
	}
	if r.Method == "PUT" && f.mutateValid {
		recorder := httptest.NewRecorder()
		f.strictMalformedCardFake.ServeHTTP(recorder, r)
		if recorder.Code >= 400 && recorder.Code < 600 {
			f.mu.Lock()
			if current, ok := f.objects[path]; ok {
				f.objects[path] = bytes.Replace(current, []byte("FN:Alice Example"), []byte("FN:Changed Example"), 1)
			}
			f.mu.Unlock()
		}
		strictInvalidCardWriteResponse(w, recorder)
		return
	}
	f.strictMalformedCardFake.ServeHTTP(w, r)
}

func strictInvalidCardIsAdaptive(body []byte) bool {
	properties := strictInvalidCardReferenceProperties(body)
	seen := map[string]bool{}
	for _, property := range properties {
		if property.base == "CALDAVTEST-UNREGISTERED" || property.base == "KIND" && property.value == "caldavtest-unregistered" {
			return true
		}
		key := property.name + "\x00" + property.value + "\x00" + property.params["TYPE"]
		if property.base == "TEL" {
			if seen[key] {
				return true
			}
			seen[key] = true
		}
	}
	return false
}

func runStrictInvalidCardFakeCase(t *testing.T, setups ...func(*strictInvalidCardFake)) (*strictInvalidCardFake, []harness.Result) {
	t.Helper()
	fake := &strictInvalidCardFake{strictMalformedCardFake: newStrictMalformedCardFake()}
	fake.validate = strictInvalidCardReferencePrecondition
	for _, setup := range setups {
		setup(fake)
	}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	cl, err := client.New(config.ClientConfig{Server: srv.URL, User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{
		DAVTokens: map[string]bool{"addressbook": true}, HasAddressbook: true,
		AddressbookHome: "/addressbooks/", AddressbookHomeSet: []string{"/addressbooks/"},
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Features: features, Results: results, Seed: 34, FixturePrefixes: []string{"/addressbooks/"}})
	registerStrictInvalidCardValues(runner)
	runner.RunSelected(context.Background(), []string{"19e.15-carddav-invalid-values"})
	return fake, results.Snapshot()
}

func TestStrictInvalidCardEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name       string
		setup      func(*strictInvalidCardFake)
		want       harness.Status
		wantPuts   int
		wantGets   int
		wantDetail string
	}{
		{name: "compliant", want: harness.StatusPass, wantPuts: 218, wantGets: 155, wantDetail: "recorded separately"},
		{name: "compliant 422 and actual status", setup: func(fake *strictInvalidCardFake) {
			fake.errorStatus = 422
		}, want: harness.StatusPass, wantPuts: 218, wantGets: 155, wantDetail: "HTTP 422"},
		{name: "semantic normalization", setup: func(fake *strictInvalidCardFake) {
			fake.semanticNormalize = true
		}, want: harness.StatusPass, wantPuts: 218, wantGets: 155},
		{name: "vCard 3 only", setup: func(fake *strictInvalidCardFake) {
			fake.versions = map[string]bool{"3.0": true}
		}, want: harness.StatusPass, wantPuts: 50, wantGets: 36},
		{name: "vCard 4 only", setup: func(fake *strictInvalidCardFake) {
			fake.versions = map[string]bool{"4.0": true}
		}, want: harness.StatusPass, wantPuts: 168, wantGets: 119},
		{name: "absent advertisement defaults to vCard 3", setup: func(fake *strictInvalidCardFake) {
			fake.propertyPresent = false
		}, want: harness.StatusPass, wantPuts: 50, wantGets: 36},
		{name: "adaptive rejection remains separate", setup: func(fake *strictInvalidCardFake) {
			fake.validate = func(body []byte, version string) string {
				if strictInvalidCardIsAdaptive(body) {
					return "valid-address-data"
				}
				return strictInvalidCardReferencePrecondition(body, version)
			}
		}, want: harness.StatusPass, wantPuts: 218, wantGets: 155, wantDetail: "recorded separately"},
		{name: "accepted invalid writes fail", setup: func(fake *strictInvalidCardFake) {
			fake.acceptInvalid = true
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "target GET returned HTTP 200"},
		{name: "stored invalid writes fail", setup: func(fake *strictInvalidCardFake) {
			fake.storeInvalid = true
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "target GET returned HTTP 200"},
		{name: "semantic overwrite mutation fails", setup: func(fake *strictInvalidCardFake) {
			fake.mutateValid = true
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "semantic properties differ"},
		{name: "wrong precondition fails", setup: func(fake *strictInvalidCardFake) {
			fake.errorPrecondition = "supported-address-data"
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "valid-address-data"},
		{name: "missing precondition fails", setup: func(fake *strictInvalidCardFake) {
			fake.omitPrecondition = true
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "missing direct child"},
		{name: "wrong status fails", setup: func(fake *strictInvalidCardFake) {
			fake.errorStatus = 200
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "want a 4xx/5xx rejection"},
		{name: "valid control rejection fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = func([]byte, string) string { return "valid-address-data" }
		}, want: harness.StatusFail, wantPuts: 1, wantDetail: "valid control control-v30-minimal"},
		{name: "selective required version acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("required/version")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v30-missing-version"},
		{name: "selective required FN acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("required/fn")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v30-missing-fn"},
		{name: "selective required N acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("required/n")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v30-missing-n"},
		{name: "selective cardinality acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("cardinality")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v40-duplicate-version"},
		{name: "selective structure acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("structure")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v30-n-four-fields"},
		{name: "selective parameter acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("parameter")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v30-language-parameter"},
		{name: "selective temporal acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("temporal")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v30-bday-type-mismatch"},
		{name: "selective KIND acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("kind")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v40-kind-empty"},
		{name: "selective GENDER acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("gender")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v40-gender-sex"},
		{name: "selective value acceptance fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = strictInvalidCardReferenceAccept("value")
		}, want: harness.StatusFail, wantPuts: 218, wantGets: 155, wantDetail: "v30-class-token"},
		{name: "overbroad multiple instance rejection fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = func(body []byte, version string) string {
				if len(strictBoundaryReferencePropertiesNamed(strictInvalidCardReferenceProperties(body), "NICKNAME")) != 0 {
					return "valid-address-data"
				}
				return strictInvalidCardReferencePrecondition(body, version)
			}
		}, want: harness.StatusFail, wantPuts: 2, wantGets: 1, wantDetail: "valid control control-v30-cardinality"},
		{name: "overbroad X extension rejection fails", setup: func(fake *strictInvalidCardFake) {
			fake.validate = func(body []byte, version string) string {
				if bytes.Contains(body, []byte("X-CALDAVTEST-TEXT")) {
					return "valid-address-data"
				}
				return strictInvalidCardReferencePrecondition(body, version)
			}
		}, want: harness.StatusFail, wantPuts: 5, wantGets: 4, wantDetail: "valid control control-v30-extensions"},
	} {
		t.Run(profile.name, func(t *testing.T) {
			var setups []func(*strictInvalidCardFake)
			if profile.setup != nil {
				setups = append(setups, profile.setup)
			}
			fake, items := runStrictInvalidCardFakeCase(t, setups...)
			if len(items) != 1 || items[0].Status != profile.want || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("invalid-value result = %+v, want %s containing %q", items, profile.want, profile.wantDetail)
			}
			if strings.Contains(items[0].Detail, "teardown") || strings.Contains(items[0].Detail, "cleanup") {
				t.Errorf("cleanup errors reported: %s", items[0].Detail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.puts != profile.wantPuts || fake.gets != profile.wantGets {
				t.Errorf("PUT/GET = %d/%d, want %d/%d", fake.puts, fake.gets, profile.wantPuts, profile.wantGets)
			}
			if len(fake.addressbooks) != 0 || len(fake.objects) != 0 {
				t.Errorf("invalid-value fixtures leaked: addressbooks=%v objects=%v", fake.addressbooks, fake.objects)
			}
		})
	}
}
