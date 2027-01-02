package groups

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/harness"
)

const strictAliasMultistatus = `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/caldav.php/</D:href><D:propstat><D:prop><D:current-user-principal><D:href>/principals/alice/</D:href></D:current-user-principal><D:resourcetype><D:principal/></D:resourcetype><D:principal-URL><D:href>/principals/alice/</D:href></D:principal-URL><D:group-membership/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`

func strictAliasResponse(t *testing.T, body string) (*client.Client, *client.Response) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "PROPFIND" || r.URL.EscapedPath() != "/" || r.Header.Get("Depth") != "0" {
			t.Errorf("request = %s %s Depth %q", r.Method, r.URL.EscapedPath(), r.Header.Get("Depth"))
		}
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	response, err := cl.Do(context.Background(), client.Request{Method: "PROPFIND", Path: "/", Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		t.Fatal(err)
	}
	return cl, response
}

func TestStrictSingleTargetResponseCanonicalAlias(t *testing.T) {
	cl, response := strictAliasResponse(t, strictAliasMultistatus)
	target, resolved, err := strictSingleTargetResponse(cl, response, "alias test")
	if err != nil || target == nil {
		t.Fatalf("target = %+v, error = %v", target, err)
	}
	if resolved != "/caldav.php/" {
		t.Fatalf("resolved href = %q, want /caldav.php/", resolved)
	}
	if _, err := strictCardAdditionalReportResponse(cl, response, "/"); err == nil {
		t.Fatal("REPORT accepted a non-matching canonical href")
	}
	crossOrigin := *response
	crossOrigin.Body = []byte(strings.Replace(strictAliasMultistatus, `<D:href>/caldav.php/</D:href>`, `<D:href>https://example.invalid/caldav.php/</D:href>`, 1))
	if _, _, err := strictSingleTargetResponse(cl, &crossOrigin, "cross-origin test"); err == nil {
		t.Fatal("single-target response accepted a cross-origin href")
	}
}

func TestStrictCanonicalAliasResponseSelectors(t *testing.T) {
	cl, response := strictAliasResponse(t, strictAliasMultistatus)
	if target, err := strictACEvaluationResponse(&harness.T{}, cl, response, "/", "ACL alias test"); err != nil || target == nil {
		t.Fatalf("ACL target = %+v, error = %v", target, err)
	}
	if target, err := strictSchedulingPrivilegeResponse(&harness.T{}, cl, response, "/", "scheduling alias test"); err != nil || target == nil {
		t.Fatalf("scheduling target = %+v, error = %v", target, err)
	}
	resource, err := strictPrincipalMatchReadResource(context.Background(), &harness.T{}, cl, "/", "principal alias test")
	if err != nil {
		t.Fatal(err)
	}
	if resource.path != "/caldav.php/" || resource.key != "/caldav.php" || resource.canonical != "/principals/alice" {
		t.Fatalf("resource path/key/canonical = %q/%q/%q", resource.path, resource.key, resource.canonical)
	}
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: cl, Results: results})
	runner.Register(harness.Group{Name: "alias", Cases: []harness.Case{{ID: "current-principal", Run: func(_ context.Context, t *harness.T) error {
		strictCurrentPrincipal(t, "current-principal alias test", response, "/", false)
		return nil
	}}}})
	runner.Run(context.Background())
	items := results.Snapshot()
	if len(items) != 1 || items[0].Status != harness.StatusPass || !strings.Contains(items[0].Detail, "accepted canonical response href /caldav.php/") {
		t.Fatalf("current-principal result = %+v, want canonical-alias PASS", items)
	}
}
