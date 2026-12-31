package groups

import (
	"context"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func strictLinkRelationListed(list, relation string) bool {
	for _, candidate := range strings.Split(list, " ") {
		if candidate != "" && strings.EqualFold(candidate, relation) {
			return true
		}
	}
	return false
}

func strictLinkCheckResponse(t *harness.T, label string, resp *client.Response) (int, int) {
	values := resp.Headers.Values("Link")
	if len(values) == 0 {
		return 0, 0
	}
	if resp.URL == nil || !resp.URL.IsAbs() {
		t.Errorf("%s: response has no absolute final URL for Link context", label)
		return 0, len(values)
	}
	links, err := client.ParseLinkHeaders(values, resp.URL)
	if err != nil {
		t.Errorf("%s: parse Link headers: %v", label, err)
		return 0, len(values)
	}
	for _, link := range links {
		if link.Context == nil || !link.Context.IsAbs() || link.Target == nil || !link.Target.IsAbs() {
			t.Errorf("%s: unresolved Link context/target", label)
			continue
		}
		targetReference, err := url.Parse(link.TargetReference)
		if err != nil {
			t.Errorf("%s: invalid target reference", label)
		} else if expected := resp.URL.ResolveReference(targetReference); link.Target.String() != expected.String() {
			t.Errorf("%s: target resolution mismatch", label)
		}
		expectedContext := resp.URL
		if anchors := link.Parameters["anchor"]; len(anchors) != 0 {
			anchor, err := url.Parse(anchors[0])
			if err != nil {
				t.Errorf("%s: invalid anchor", label)
			} else {
				expectedContext = resp.URL.ResolveReference(anchor)
			}
		}
		if link.Context.String() != expectedContext.String() {
			t.Errorf("%s: context resolution mismatch", label)
		}
		relations := link.Parameters["rel"]
		if len(relations) == 0 || !strictLinkRelationListed(relations[0], link.Relation) {
			t.Errorf("%s: relation is not in first rel value", label)
		}
		for name := range link.Parameters {
			if name != strings.ToLower(name) {
				t.Errorf("%s: parameter name %q was not normalized", label, name)
			}
		}
	}
	return len(links), len(values)
}

type strictLinkResponse struct {
	label    string
	response *client.Response
}

func strictLinkResponses(ctx context.Context, t *harness.T) ([]strictLinkResponse, error) {
	discovery := t.Client.Log()
	base := strictDefaultCalendarRequestPath(davBase(t))
	path := strings.TrimPrefix(base, "/")
	options, err := t.Fixtures.Options(ctx, path)
	if err != nil {
		return nil, err
	}
	_, propfind, err := t.Fixtures.Propfind(ctx, path, "0", false, "<D:current-user-principal/>")
	if err != nil {
		return nil, err
	}
	responses := make([]strictLinkResponse, 0, len(discovery)+2)
	for _, exchange := range discovery {
		response := exchange.Response
		responses = append(responses, strictLinkResponse{label: "discovery " + exchange.Request.Method, response: &response})
	}
	responses = append(responses, strictLinkResponse{label: "OPTIONS", response: options}, strictLinkResponse{label: "PROPFIND", response: propfind})
	return responses, nil
}

func strictLinkRun(ctx context.Context, t *harness.T) error {
	responses, err := strictLinkResponses(ctx, t)
	if err != nil {
		return err
	}
	links := 0
	headers := 0
	for _, response := range responses {
		parsed, count := strictLinkCheckResponse(t, response.label, response.response)
		links += parsed
		headers += count
	}
	if headers == 0 {
		return harness.NotApplicablef("19f.9 configured server returned no Link headers across %d responses", len(responses))
	}
	t.Notef("19f.9 parsed %d links from %d Link headers", links, headers)
	return nil
}

func strictLinkCheckMalformedResponse(t *harness.T, label string, resp *client.Response) (int, int) {
	values := resp.Headers.Values("Link")
	if len(values) == 0 {
		return 0, 0
	}
	if resp.URL == nil || !resp.URL.IsAbs() {
		t.Errorf("%s: response has no absolute final URL for Link context", label)
		return len(values), 1
	}
	if _, err := client.ParseLinkHeaders(values, resp.URL); err != nil {
		t.Errorf("%s: parse Link headers: %v", label, err)
		return len(values), 1
	}
	return len(values), 0
}

func strictLinkMalformedRun(ctx context.Context, t *harness.T) error {
	responses, err := strictLinkResponses(ctx, t)
	if err != nil {
		return err
	}
	headers := 0
	malformed := 0
	for _, response := range responses {
		count, invalid := strictLinkCheckMalformedResponse(t, response.label, response.response)
		headers += count
		malformed += invalid
	}
	if headers == 0 {
		return harness.NotApplicablef("19f.10 configured server returned no Link headers across %d responses", len(responses))
	}
	t.Notef("19f.10 checked %d Link headers; malformed responses=%d", headers, malformed)
	return nil
}

func registerStrictLink(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-link-headers",
		Cases: []harness.Case{
			{
				ID: "19f.9-link-header-semantics", Group: "strict-link-headers", Kind: harness.Positive,
				Run: strictLinkRun,
			},
			{
				ID: "19f.10-malformed-link-headers", Group: "strict-link-headers", Kind: harness.Negative,
				Run: strictLinkMalformedRun,
			},
		},
	})
}
