package groups

import (
	"fmt"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

type strictLinkMalformedVector struct {
	name  string
	value string
}

func strictLinkMalformedVectors() []strictLinkMalformedVector {
	return []strictLinkMalformedVector{
		{name: "missing rel", value: `<x>`},
		{name: "empty rel", value: `<x>; rel=""`},
		{name: "leading relation space", value: `<x>; rel=" alternate"`},
		{name: "relative extension", value: `<x>; rel="example/rel"`},
		{name: "unclosed target", value: `<x; rel=self`},
		{name: "nested target", value: `<<x>>; rel=self`},
		{name: "unexpected close", value: `x>; rel=self`},
		{name: "unclosed quote", value: `<x>; rel="self`},
		{name: "trailing escape", value: `<x>; rel="self\`},
		{name: "bad parameter name", value: `<x>; rel=self; bad@=x`},
		{name: "missing parameter name", value: `<x>; rel=self; =x`},
		{name: "missing parameter value", value: `<x>; rel=self; x=`},
		{name: "invalid token value", value: `<x>; rel=self; x=two words`},
		{name: "trailing junk", value: `<x>; rel=self junk`},
		{name: "bad target escape", value: `<%zz>; rel=self`},
		{name: "raw target space", value: `<a b>; rel=self`},
		{name: "raw target quote", value: `<a"b>; rel=self`},
		{name: "raw target unicode", value: `<ä>; rel=self`},
		{name: "bad anchor", value: `<x>; rel=self; anchor="%zz"`},
	}
}

func TestStrictMalformedLinkHeaderEndToEnd(t *testing.T) {
	type profile struct {
		name       string
		options    []string
		propfind   []string
		preface    []string
		want       harness.Status
		wantDetail string
		headers    int
		malformed  int
		requests   int
	}
	profiles := []profile{
		{name: "no emitted headers", want: harness.StatusSkip, wantDetail: "configured server returned no Link headers across 2 responses", requests: 2},
		{name: "valid repeated headers", options: []string{strictLinkValidHeaderA, strictLinkValidHeaderB}, want: harness.StatusPass, headers: 2, requests: 2},
		{name: "prior discovery log malformed", preface: []string{`<x>`}, want: harness.StatusFail, wantDetail: "missing rel parameter", headers: 1, malformed: 1, requests: 3},
		{name: "PROPFIND malformed", options: []string{strictLinkValidHeaderA}, propfind: []string{`<x>; rel="self`}, want: harness.StatusFail, wantDetail: "unterminated quoted-string", headers: 2, malformed: 1, requests: 2},
		{name: "mixed valid and malformed headers", options: []string{strictLinkValidHeaderA, `<x>`}, want: harness.StatusFail, wantDetail: "missing rel parameter", headers: 2, malformed: 1, requests: 2},
	}
	for _, vector := range strictLinkMalformedVectors() {
		profiles = append(profiles, profile{name: "vector " + vector.name, options: []string{vector.value}, want: harness.StatusFail, wantDetail: "parse Link headers", headers: 1, malformed: 1, requests: 2})
	}
	if len(profiles) != 24 {
		t.Fatalf("profile count = %d, want 24", len(profiles))
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			fake := &strictLinkFake{options: profile.options, propfind: profile.propfind, preface: profile.preface}
			items := runStrictLinkFakeCase(t, fake, "19f.10-malformed-link-headers")
			note := fmt.Sprintf("19f.10 checked %d Link headers; malformed responses=%d", profile.headers, profile.malformed)
			if profile.want == harness.StatusSkip {
				note = profile.wantDetail
			}
			if len(items) != 1 || items[0].Status != profile.want || !strings.Contains(items[0].Detail, note) || profile.wantDetail != "" && !strings.Contains(items[0].Detail, profile.wantDetail) {
				t.Fatalf("malformed Link result = %+v, want %s containing %q and %q", items, profile.want, note, profile.wantDetail)
			}
			requests, unexpected := fake.requestSnapshot()
			if len(requests) != profile.requests {
				t.Errorf("requests = %q, want %d", requests, profile.requests)
			}
			if len(unexpected) != 0 {
				t.Errorf("unexpected requests = %q", unexpected)
			}
		})
	}
}
