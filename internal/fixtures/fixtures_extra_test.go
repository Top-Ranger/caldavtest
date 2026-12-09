package fixtures

import (
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
)

func TestRunNamespacesAreUnique(t *testing.T) {
	cl, _ := client.New(config.ClientConfig{Server: "http://127.0.0.1:1", User: "u", Password: "p"})
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		r := NewRun(cl, 42, nil)
		if seen[r.Namespace] {
			t.Fatalf("duplicate namespace %q", r.Namespace)
		}
		seen[r.Namespace] = true
	}
}
