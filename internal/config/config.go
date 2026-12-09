package config

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"time"
)

type ClientConfig struct {
	Server   string
	User     string
	Password string
	Insecure bool
	Timeout  time.Duration
}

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
}

func Load(args []string) (*Config, error) {
	fs := flag.NewFlagSet("caldavtest", flag.ContinueOnError)
	cfg := &Config{}
	fs.StringVar(&cfg.Client.Server, "server", envOr("CALDAVTEST_SERVER", ""), "server base URL")
	fs.StringVar(&cfg.Client.User, "user", envOr("CALDAVTEST_USER", ""), "username")
	fs.StringVar(&cfg.Client.Password, "pass", envOr("CALDAVTEST_PASS", ""), "password")
	fs.BoolVar(&cfg.Client.Insecure, "insecure", false, "skip TLS verification")
	fs.DurationVar(&cfg.Client.Timeout, "req-timeout", 30*time.Second, "per-request timeout")
	fs.BoolVar(&cfg.Discovery.WellKnown, "well-known", true, "probe /.well-known endpoints")
	fs.IntVar(&cfg.Parallel, "parallel", 1, "parallel test groups")
	fs.DurationVar(&cfg.Timeout, "timeout", 30*time.Minute, "global run timeout")
	fs.Int64Var(&cfg.Seed, "seed", 0, "RNG seed (0 = random)")
	fs.StringVar(&cfg.Report, "report", "console", "reporter: console, junit, json")
	fs.StringVar(&cfg.Out, "out", "", "report output file (default stdout)")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if cfg.Client.Server == "" {
		return nil, errors.New("-server (or CALDAVTEST_SERVER) is required")
	}
	if cfg.Client.User == "" {
		return nil, errors.New("-user (or CALDAVTEST_USER) is required")
	}
	if cfg.Parallel < 1 {
		return nil, fmt.Errorf("-parallel must be >= 1")
	}
	return cfg, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
