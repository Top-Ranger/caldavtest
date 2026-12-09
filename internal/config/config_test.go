package config

import "testing"

func TestLoadRequiresServerAndUser(t *testing.T) {
	if _, err := Load([]string{}); err == nil {
		t.Fatal("expected error for missing server/user")
	}
	if _, err := Load([]string{"-server", "http://x", "-user", "u"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadWebUIOptionalServerUser(t *testing.T) {
	cfg, err := Load([]string{"-webui"})
	if err != nil {
		t.Fatalf("webui without server/user should not error: %v", err)
	}
	if cfg.HasRequired() {
		t.Fatal("HasRequired should be false when server/user empty")
	}
	cfg2, err := Load([]string{"-webui", "-server", "http://x", "-user", "u"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !cfg2.HasRequired() {
		t.Fatal("HasRequired should be true when server/user set")
	}
}

func TestValidateLoopbackAddr(t *testing.T) {
	ok := []string{"127.0.0.1:8080", "localhost:9000", "[::1]:8080", "127.0.0.5:1"}
	for _, a := range ok {
		if err := validateLoopbackAddr(a); err != nil {
			t.Errorf("addr %q: unexpected error %v", a, err)
		}
	}
	bad := []string{"0.0.0.0:8080", "192.168.1.10:8080", "example.com:8080", "noport"}
	for _, a := range bad {
		if err := validateLoopbackAddr(a); err == nil {
			t.Errorf("addr %q: expected error, got nil", a)
		}
	}
}

func TestLoadRefusesNonLoopbackWebUI(t *testing.T) {
	_, err := Load([]string{"-server", "http://x", "-user", "u", "-webui", "-webui-addr", "0.0.0.0:8080"})
	if err == nil {
		t.Fatal("expected error for non-loopback webui addr")
	}
}
