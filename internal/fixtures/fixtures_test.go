package fixtures

import (
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
)

func newTestRun(t *testing.T) *Run {
	t.Helper()
	cl, err := client.New(config.ClientConfig{Server: "http://127.0.0.1:1", User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	return NewRun(cl, 42, []string{"home/caldavtest-"})
}

func TestRunNamespaceAndPath(t *testing.T) {
	r := newTestRun(t)
	if r.Namespace == "" || r.ID == "" {
		t.Fatal("empty run ID/namespace")
	}
	if !strings.HasPrefix(r.Path("x"), r.Namespace+"/") {
		t.Errorf("Path = %q", r.Path("x"))
	}
}

func TestCheckAllowed(t *testing.T) {
	r := newTestRun(t)
	if err := r.checkAllowed("home/" + r.Namespace + "/cal"); err != nil {
		t.Errorf("own namespace rejected: %v", err)
	}
	if err := r.checkAllowed("home/other-user/cal"); err == nil {
		t.Error("foreign path accepted")
	}
	if err := r.checkAllowed("/etc/passwd"); err == nil {
		t.Error("absolute foreign path accepted")
	}
}

func TestRunNamespaceFormat(t *testing.T) {
	cl, _ := client.New(config.ClientConfig{Server: "http://127.0.0.1:1", User: "u", Password: "p"})
	r := NewRun(cl, 1234, nil)
	if !strings.HasPrefix(r.Namespace, "caldavtest-run-") {
		t.Errorf("namespace %q missing prefix", r.Namespace)
	}
	if !strings.HasPrefix(r.ID, "run-") {
		t.Errorf("run ID %q missing prefix", r.ID)
	}
}

func TestDoNormalizesDoubleSlash(t *testing.T) {
	if got := normalizePath("/" + "/home/ns/cal"); got != "/home/ns/cal" {
		t.Errorf("normalizePath double-slash = %q", got)
	}
}
