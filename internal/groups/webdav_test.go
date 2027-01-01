package groups

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func runStrictWebDAVLastModifiedProbe(status int, value string, wantOK bool) harness.Result {
	runner := harness.New(harness.Options{Features: &discovery.Features{}})
	runner.Register(harness.Group{Name: "webdav-last-modified", Cases: []harness.Case{{
		ID: "webdav-last-modified", Group: "webdav-last-modified",
		Run: func(_ context.Context, t *harness.T) error {
			headers := http.Header{}
			if value != "" {
				headers.Set("Last-Modified", value)
			}
			_, ok := strictWebDAVLastModified(t, "probe GET", &client.Response{Status: status, Headers: headers})
			if ok != wantOK {
				t.Errorf("Last-Modified acceptance = %t, want %t", ok, wantOK)
			}
			return nil
		},
	}}})
	items := runner.Run(context.Background()).Snapshot()
	if len(items) != 1 {
		panic("Last-Modified probe did not return exactly one result")
	}
	return items[0]
}

func TestStrictWebDAVLastModified(t *testing.T) {
	for _, test := range []struct {
		name       string
		status     int
		value      string
		wantOK     bool
		wantStatus harness.Status
		wantDetail string
	}{
		{name: "valid", status: 200, value: "Wed, 21 Oct 2015 07:28:00 GMT", wantOK: true, wantStatus: harness.StatusPass},
		{name: "missing is should level", status: 200, wantStatus: harness.StatusPass, wantDetail: "SHOULD"},
		{name: "invalid emitted date", status: 200, value: "not-a-date", wantStatus: harness.StatusFail, wantDetail: "invalid"},
		{name: "get failure remains mandatory", status: 404, value: "Wed, 21 Oct 2015 07:28:00 GMT", wantStatus: harness.StatusFail, wantDetail: "status 404"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := runStrictWebDAVLastModifiedProbe(test.status, test.value, test.wantOK)
			if result.Status != test.wantStatus {
				t.Fatalf("status = %s, want %s: %s", result.Status, test.wantStatus, result.Detail)
			}
			if test.wantDetail != "" && !strings.Contains(result.Detail, test.wantDetail) {
				t.Fatalf("detail = %q, want substring %q", result.Detail, test.wantDetail)
			}
		})
	}
}
