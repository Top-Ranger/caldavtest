package config

import (
	"os"
	"testing"
	"time"
)

func TestLoadRequiresServerAndUser(t *testing.T) {
	if _, err := Load([]string{}); err == nil {
		t.Fatal("expected error for missing server/user")
	}
	if _, err := Load([]string{"-server", "http://x", "-user", "u"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadTestSelection(t *testing.T) {
	cfg, err := Load([]string{"-server", "http://x", "-user", "u", "-only", "a,b", "-except", "b,c"})
	if err != nil {
		t.Fatalf("only and except together should be accepted: %v", err)
	}
	if cfg.Only != "a,b" || cfg.Except != "b,c" {
		t.Fatalf("selection = only %q, except %q", cfg.Only, cfg.Except)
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

func TestParseNetrc(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/netrc"
	content := "machine dav.example.com login alice password s3cret\nmachine other.example login bob password x\ndefault login anon password y\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	entries, err := parseNetrc(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	if entries[0].machine != "dav.example.com" || entries[0].login != "alice" || entries[0].password != "s3cret" {
		t.Errorf("entry 0 = %+v", entries[0])
	}
	if entries[2].machine != "*" || entries[2].login != "anon" {
		t.Errorf("default entry = %+v", entries[2])
	}

	cfg := &Config{}
	cfg.Client.Server = "https://dav.example.com/dav/"
	cfg.Client.Netrc = path
	if err := applyNetrc(cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Client.User != "alice" || cfg.Client.Password != "s3cret" {
		t.Errorf("netrc not applied: user=%q pass=%q", cfg.Client.User, cfg.Client.Password)
	}
}

func TestParseNetrcMissingFile(t *testing.T) {
	if _, err := parseNetrc("/nonexistent/.netrc"); err == nil {
		t.Fatal("expected error for missing netrc")
	}
}

func TestLoadCaseTimeout(t *testing.T) {
	cfg, err := Load([]string{"-server", "http://x", "-user", "u"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CaseTimeout != 5*time.Minute {
		t.Fatalf("default case timeout = %v, want 5m", cfg.CaseTimeout)
	}
	cfg, err = Load([]string{"-server", "http://x", "-user", "u", "-case-timeout", "0"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CaseTimeout != 0 {
		t.Fatalf("disabled case timeout = %v, want 0", cfg.CaseTimeout)
	}
	if _, err := Load([]string{"-server", "http://x", "-user", "u", "-case-timeout", "-1s"}); err == nil {
		t.Fatal("negative case timeout was accepted")
	}
}

func TestLoadThirdUser(t *testing.T) {
	cfg, err := Load([]string{"-server", "http://x", "-user", "u", "-user3", "third", "-pass3", "secret"})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Client.HasThirdUser() || cfg.Client.User3 != "third" || cfg.Client.Password3 != "secret" {
		t.Fatalf("third-user config = %+v", cfg.Client)
	}
	cfg.Client.Password3 = ""
	if cfg.Client.HasThirdUser() {
		t.Fatal("third user without a password was accepted")
	}
}
