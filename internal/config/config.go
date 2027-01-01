package config

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ClientConfig struct {
	Server    string
	User      string
	Password  string
	Auth      string
	Insecure  bool
	Timeout   time.Duration
	PassStdin bool
	Netrc     string
	// Optional second account for multi-user tests (ACL grants, proxy).
	User2     string
	Password2 string
	User3     string
	Password3 string
}

func (c ClientConfig) HasSecondUser() bool { return c.User2 != "" && c.Password2 != "" }
func (c ClientConfig) HasThirdUser() bool  { return c.User3 != "" && c.Password3 != "" }

type DiscoveryConfig struct {
	WellKnown bool
	FilesHome string
}

type Config struct {
	Client      ClientConfig
	Discovery   DiscoveryConfig
	Parallel    int
	Timeout     time.Duration
	CaseTimeout time.Duration
	Seed        int64
	Report      string
	Out         string
	LogFile     string
	WebUI       bool
	WebUIAddr   string
	ListTests   bool
	Only        string
	Except      string
}

func (c *Config) HasRequired() bool {
	return c.Client.Server != "" && c.Client.User != ""
}

func Load(args []string) (*Config, error) {
	return LoadWithOutput(args, os.Stderr)
}

func LoadWithOutput(args []string, output io.Writer) (*Config, error) {
	fs := flag.NewFlagSet("caldavtest", flag.ContinueOnError)
	fs.SetOutput(output)
	cfg := &Config{}
	fs.StringVar(&cfg.Client.Server, "server", envOr("CALDAVTEST_SERVER", ""), "server base URL")
	fs.StringVar(&cfg.Client.User, "user", envOr("CALDAVTEST_USER", ""), "username")
	fs.StringVar(&cfg.Client.Password, "pass", envOr("CALDAVTEST_PASS", ""), "password")
	fs.BoolVar(&cfg.Client.PassStdin, "pass-stdin", envOr("CALDAVTEST_PASS_STDIN", "") != "", "read password from the first line of stdin")
	fs.StringVar(&cfg.Client.Netrc, "netrc", envOr("CALDAVTEST_NETRC", ""), "netrc file with machine/login/password (default ~/.netrc when present)")
	fs.StringVar(&cfg.Client.Auth, "auth", envOr("CALDAVTEST_AUTH", "auto"), "auth scheme: auto, basic, digest")
	fs.BoolVar(&cfg.Client.Insecure, "insecure", false, "skip TLS verification")
	fs.DurationVar(&cfg.Client.Timeout, "req-timeout", 30*time.Second, "per-request timeout")
	fs.StringVar(&cfg.Client.User2, "user2", envOr("CALDAVTEST_USER2", ""), "second username for multi-user tests (optional)")
	fs.StringVar(&cfg.Client.Password2, "pass2", envOr("CALDAVTEST_PASS2", ""), "second password for multi-user tests (optional)")
	fs.StringVar(&cfg.Client.User3, "user3", envOr("CALDAVTEST_USER3", ""), "third username for multi-sharee tests (optional)")
	fs.StringVar(&cfg.Client.Password3, "pass3", envOr("CALDAVTEST_PASS3", ""), "third password for multi-sharee tests (optional)")
	fs.BoolVar(&cfg.Discovery.WellKnown, "well-known", true, "probe /.well-known endpoints")
	fs.StringVar(&cfg.Discovery.FilesHome, "files-home", envOr("CALDAVTEST_FILES_HOME", ""), "path of a plain WebDAV area for generic WebDAV cases (default: auto-detected)")
	fs.IntVar(&cfg.Parallel, "parallel", 1, "parallel test groups")
	fs.DurationVar(&cfg.Timeout, "timeout", 30*time.Minute, "global run timeout")
	fs.DurationVar(&cfg.CaseTimeout, "case-timeout", 5*time.Minute, "per-case timeout (0 disables)")
	fs.Int64Var(&cfg.Seed, "seed", 0, "RNG seed (0 = random)")
	fs.StringVar(&cfg.Report, "report", "console", "reporter: console, junit, json")
	fs.StringVar(&cfg.Out, "out", "", "report output file (default stdout)")
	fs.StringVar(&cfg.LogFile, "log-file", "", "write a sanitized run log (requests/responses) to this file")
	fs.BoolVar(&cfg.WebUI, "webui", false, "serve a live results web UI (loopback only)")
	fs.StringVar(&cfg.WebUIAddr, "webui-addr", "127.0.0.1:8080", "web UI listen address (must be loopback)")
	fs.BoolVar(&cfg.ListTests, "list-tests", false, "list all test/section IDs and exit")
	fs.StringVar(&cfg.Only, "only", "", "comma-separated test IDs to run (default: all)")
	fs.StringVar(&cfg.Except, "except", "", "comma-separated test IDs to omit (applied after -only)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if cfg.Client.PassStdin {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return nil, fmt.Errorf("-pass-stdin: reading password from stdin: %w", err)
		}
		cfg.Client.Password = strings.TrimRight(line, "\r\n")
	}
	if cfg.Client.User == "" || cfg.Client.Password == "" {
		if err := applyNetrc(cfg); err != nil {
			return nil, err
		}
	}
	if cfg.Parallel < 1 {
		return nil, fmt.Errorf("-parallel must be >= 1")
	}
	if cfg.CaseTimeout < 0 {
		return nil, fmt.Errorf("-case-timeout must be >= 0")
	}
	if cfg.WebUI {
		if err := validateLoopbackAddr(cfg.WebUIAddr); err != nil {
			return nil, fmt.Errorf("-webui-addr: %w", err)
		}
	} else if cfg.ListTests {
		// listing test IDs does not require server credentials
	} else {
		if cfg.Client.Server == "" {
			return nil, errors.New("-server (or CALDAVTEST_SERVER) is required")
		}
		if cfg.Client.User == "" {
			return nil, errors.New("-user (or CALDAVTEST_USER) is required")
		}
	}
	switch cfg.Client.Auth {
	case "", "auto", "basic", "digest":
	default:
		return nil, fmt.Errorf("-auth must be auto, basic or digest, got %q", cfg.Client.Auth)
	}
	return cfg, nil
}

func validateLoopbackAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid address %q: %w", addr, err)
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("host %q is not an IP", host)
	}
	if !ip.IsLoopback() {
		return fmt.Errorf("refusing to bind non-loopback address %q", host)
	}
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type netrcEntry struct {
	machine  string
	login    string
	password string
}

func parseNetrc(path string) ([]netrcEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []netrcEntry
	var cur *netrcEntry
	fields := strings.Fields(string(data))
	get := func(i int) string {
		if i+1 < len(fields) {
			return fields[i+1]
		}
		return ""
	}
	for i := 0; i < len(fields); i++ {
		switch fields[i] {
		case "machine":
			if cur != nil {
				entries = append(entries, *cur)
			}
			cur = &netrcEntry{machine: get(i)}
			i++
		case "login":
			if cur != nil {
				cur.login = get(i)
			}
			i++
		case "password":
			if cur != nil {
				cur.password = get(i)
			}
			i++
		case "default":
			if cur != nil {
				entries = append(entries, *cur)
			}
			cur = &netrcEntry{machine: "*"}
		}
	}
	if cur != nil {
		entries = append(entries, *cur)
	}
	return entries, nil
}

func applyNetrc(cfg *Config) error {
	path := cfg.Client.Netrc
	if path == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		candidate := filepath.Join(home, ".netrc")
		if _, err := os.Stat(candidate); err != nil {
			return nil
		}
		path = candidate
	}
	entries, err := parseNetrc(path)
	if err != nil {
		return fmt.Errorf("netrc %s: %w", path, err)
	}
	host := ""
	if u, err := url.Parse(cfg.Client.Server); err == nil {
		host = u.Hostname()
	}
	for _, e := range entries {
		if e.machine != "*" && e.machine != host {
			continue
		}
		if cfg.Client.User == "" {
			cfg.Client.User = e.login
		}
		if cfg.Client.Password == "" {
			cfg.Client.Password = e.password
		}
		if cfg.Client.User != "" && cfg.Client.Password != "" {
			return nil
		}
	}
	return nil
}
