package client

import (
	"net/url"
	"testing"
)

func TestParseLinkHeadersRejectsMalformedInput(t *testing.T) {
	contextURL, _ := url.Parse("https://example.test/dav/cal/")
	for _, probe := range []struct {
		name  string
		value string
	}{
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
	} {
		t.Run(probe.name, func(t *testing.T) {
			if links, err := ParseLinkHeaders([]string{probe.value}, contextURL); err == nil {
				t.Fatalf("malformed header passed with links %+v", links)
			}
		})
	}
	if _, err := ParseLinkHeaders([]string{`<x>; rel=self`}, nil); err == nil {
		t.Error("nil context passed")
	}
	relative, _ := url.Parse("/relative")
	if _, err := ParseLinkHeaders([]string{`<x>; rel=self`}, relative); err == nil {
		t.Error("relative context passed")
	}
}
