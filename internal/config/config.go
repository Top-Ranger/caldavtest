package config

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"time"
)

type ClientConfig struct {
	Server   string
	User     string
	Password string
	Auth     string
	Insecure bool
	Timeout  time.Duration
	// Optional second account for multi-user tests (ACL grants, proxy).
	User2     string
	Password2 string
}

func (c ClientConfig) HasSecondUser() bool { return c.User2 != "" && c.Password2 != "" }

type DiscoveryConfig struct {
	WellKnown bool
}

type Config struct {
	Client    ClientConfig
	Discovery DiscoveryConfig
	Parallel  int
	Timeout   time.Duration
	Seed      int64
	Report    string
	Out       string
	LogFile   string
	WebUI     bool
	WebUIAddr string
}

func (c *Config) HasRequired() bool {
	return c.Client.Server != "" && c.Client.User != ""
}

func Load(args []string) (*Config, error) {
	fs := flag.NewFlagSet("caldavtest", flag.ContinueOnError)
	cfg := &Config{}
	fs.StringVar(&cfg.Client.Server, "server", envOr("CALDAVTEST_SERVER", ""), "server base URL")
	fs.StringVar(&cfg.Client.User, "user", envOr("CALDAVTEST_USER", ""), "username")
	fs.StringVar(&cfg.Client.Password, "pass", envOr("CALDAVTEST_PASS", ""), "password")
	fs.StringVar(&cfg.Client.Auth, "auth", envOr("CALDAVTEST_AUTH", "auto"), "auth scheme: auto, basic, digest")
	fs.BoolVar(&cfg.Client.Insecure, "insecure", false, "skip TLS verification")
	fs.DurationVar(&cfg.Client.Timeout, "req-timeout", 30*time.Second, "per-request timeout")
	fs.StringVar(&cfg.Client.User2, "user2", envOr("CALDAVTEST_USER2", ""), "second username for multi-user tests (optional)")
	fs.StringVar(&cfg.Client.Password2, "pass2", envOr("CALDAVTEST_PASS2", ""), "second password for multi-user tests (optional)")
	fs.BoolVar(&cfg.Discovery.WellKnown, "well-known", true, "probe /.well-known endpoints")
	fs.IntVar(&cfg.Parallel, "parallel", 1, "parallel test groups")
	fs.DurationVar(&cfg.Timeout, "timeout", 30*time.Minute, "global run timeout")
	fs.Int64Var(&cfg.Seed, "seed", 0, "RNG seed (0 = random)")
	fs.StringVar(&cfg.Report, "report", "console", "reporter: console, junit, json")
	fs.StringVar(&cfg.Out, "out", "", "report output file (default stdout)")
	fs.StringVar(&cfg.LogFile, "log-file", "", "write a sanitized run log (requests/responses) to this file")
	fs.BoolVar(&cfg.WebUI, "webui", false, "serve a live results web UI (loopback only)")
	fs.StringVar(&cfg.WebUIAddr, "webui-addr", "127.0.0.1:8080", "web UI listen address (must be loopback)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if cfg.Parallel < 1 {
		return nil, fmt.Errorf("-parallel must be >= 1")
	}
	if cfg.WebUI {
		if err := validateLoopbackAddr(cfg.WebUIAddr); err != nil {
			return nil, fmt.Errorf("-webui-addr: %w", err)
		}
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
