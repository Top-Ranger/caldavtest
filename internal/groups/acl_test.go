package groups

import (
	"context"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictACLPropertyProbe(body string) harness.Result {
	runner := harness.New(harness.Options{Features: &discovery.Features{}})
	runner.Register(harness.Group{Name: "acl-properties", Cases: []harness.Case{{
		ID: "acl-properties", Group: "acl-properties",
		Run: func(_ context.Context, t *harness.T) error {
			strictACLPropertyResponse(t, "/principals/alice/", []byte(body))
			return nil
		},
	}}})
	items := runner.Run(context.Background()).Snapshot()
	if len(items) != 1 {
		panic("ACL property probe did not return exactly one result")
	}
	return items[0]
}

func TestStrictACLPropertyResponse(t *testing.T) {
	properties := `<D:supported-privilege-set/><D:current-user-privilege-set/><D:principal-collection-set/>`
	for _, test := range []struct {
		name       string
		body       string
		wantStatus harness.Status
	}{
		{
			name:       "successful DAV properties",
			body:       `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/principals/alice/</D:href><D:propstat><D:prop>` + properties + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
			wantStatus: harness.StatusPass,
		},
		{
			name:       "wrong namespace",
			body:       `<D:multistatus xmlns:D="DAV:" xmlns:X="urn:example"><D:response><D:href>/principals/alice/</D:href><D:propstat><D:prop><X:supported-privilege-set/><D:current-user-privilege-set/><D:principal-collection-set/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
			wantStatus: harness.StatusFail,
		},
		{
			name:       "failed propstat",
			body:       `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/principals/alice/</D:href><D:propstat><D:prop>` + properties + `</D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`,
			wantStatus: harness.StatusFail,
		},
		{
			name:       "property names only in text",
			body:       `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/principals/alice/</D:href><D:propstat><D:prop><D:displayname>supported-privilege-set current-user-privilege-set principal-collection-set</D:displayname></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
			wantStatus: harness.StatusFail,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runStrictACLPropertyProbe(test.body)
			if result.Status != test.wantStatus {
				t.Fatalf("status = %s, want %s: %s", result.Status, test.wantStatus, result.Detail)
			}
		})
	}
}
