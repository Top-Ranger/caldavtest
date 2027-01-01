package report

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func newConfigTestUI(t *testing.T) (*WebUI, *httptest.Server, chan *config.Config) {
	t.Helper()
	ch := make(chan *config.Config, 1)
	ui := NewWebUIWithConfig("127.0.0.1:0", &harness.Results{}, &discovery.Features{}, nil, ch)
	srv := httptest.NewServer(ui.Handler())
	t.Cleanup(srv.Close)
	return ui, srv, ch
}

func postConfig(t *testing.T, url, form string) (int, string) {
	t.Helper()
	resp, err := http.Post(url+"/config", "application/x-www-form-urlencoded", strings.NewReader(form))
	if err != nil {
		t.Fatalf("POST /config: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read POST /config response: %v", err)
	}
	return resp.StatusCode, string(body)
}

func TestWebUIDefaultFormIncludesCLIOverrides(t *testing.T) {
	cliCfg := &config.Config{
		Client: config.ClientConfig{
			Server:    "https://dav.example.com",
			User:      "alice",
			Password:  "secret",
			Netrc:     "/tmp/accounts.netrc",
			Auth:      "digest",
			Insecure:  true,
			Timeout:   12 * time.Second,
			User2:     "bob",
			Password2: "secret2",
			User3:     "carol",
			Password3: "secret3",
		},
		Discovery: config.DiscoveryConfig{WellKnown: false, FilesHome: "/dav/files/alice"},
		Parallel:  3, Timeout: 20 * time.Minute, CaseTimeout: 90 * time.Second, Seed: 42,
		Report: "json", Out: "report.json", LogFile: "run.log", Only: "a,b", Except: "b,c",
	}
	ui := NewWebUIWithConfig("127.0.0.1:0", &harness.Results{}, nil, cliCfg, make(chan *config.Config, 1))
	want := configFormData{
		Server: "https://dav.example.com", User: "alice", Pass: "secret", Netrc: "/tmp/accounts.netrc",
		Auth: "digest", Insecure: true, ReqTimeout: "12s", User2: "bob", Pass2: "secret2",
		User3: "carol", Pass3: "secret3", WellKnown: false, FilesHome: "/dav/files/alice",
		Parallel: "3", Timeout: "20m0s", CaseTimeout: "1m30s", Seed: "42", Report: "json",
		Out: "report.json", LogFile: "run.log", Only: "a,b", Except: "b,c",
	}
	if got := ui.defaultFormData(); !reflect.DeepEqual(got, want) {
		t.Errorf("default form = %+v, want %+v", got, want)
	}
}

func TestWebUIConfigPostUsesCLIDefaults(t *testing.T) {
	t.Setenv("CALDAVTEST_PASS_STDIN", "1")
	_, srv, ch := newConfigTestUI(t)
	status, _ := postConfig(t, srv.URL, "server=http://dav.example.com&user=alice&pass=secret")
	if status != http.StatusOK {
		t.Fatalf("POST /config status = %d", status)
	}
	select {
	case cfg := <-ch:
		if cfg.Client.PassStdin {
			t.Error("web configuration must not read a password from stdin")
		}
		if cfg.Client.Auth != "auto" || cfg.Client.Timeout != 30*time.Second {
			t.Errorf("client defaults = auth %q, timeout %v", cfg.Client.Auth, cfg.Client.Timeout)
		}
		if cfg.Parallel != 1 || cfg.Timeout != 30*time.Minute || cfg.CaseTimeout != 5*time.Minute || cfg.Seed != 0 {
			t.Errorf("run defaults = parallel %d, timeout %v, case timeout %v, seed %d", cfg.Parallel, cfg.Timeout, cfg.CaseTimeout, cfg.Seed)
		}
		if cfg.Report != "console" {
			t.Errorf("report default = %q", cfg.Report)
		}
		if cfg.Discovery.WellKnown || cfg.Client.Insecure {
			t.Error("unchecked checkboxes should be false")
		}
	case <-time.After(time.Second):
		t.Fatal("config not received on channel")
	}
}

func TestWebUIConfigPostUsesCLIValidation(t *testing.T) {
	tests := []struct {
		name string
		form string
		want string
	}{
		{name: "auth", form: "auth=bearer", want: "-auth must be"},
		{name: "parallel", form: "parallel=0", want: "-parallel must be"},
		{name: "case timeout", form: "case-timeout=-1s", want: "-case-timeout must be"},
		{name: "request timeout", form: "req-timeout=soon", want: "-req-timeout"},
		{name: "seed", form: "seed=nope", want: "-seed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ui, srv, ch := newConfigTestUI(t)
			form := "server=http://dav.example.com&user=alice&pass=secret&" + test.form
			status, body := postConfig(t, srv.URL, form)
			if status != http.StatusBadRequest {
				t.Fatalf("POST /config status = %d, want 400", status)
			}
			for _, want := range []string{`role="alert"`, test.want, `name="server"`} {
				if !strings.Contains(body, want) {
					t.Errorf("validation response missing %q", want)
				}
			}
			if !ui.ConfigMode() {
				t.Error("invalid submission should leave config mode active")
			}
			select {
			case <-ch:
				t.Fatal("invalid config should not be sent")
			default:
			}
		})
	}
}

func TestWebUIPagesUseOnlyLocalAssets(t *testing.T) {
	_, configSrv, _ := newConfigTestUI(t)
	_, resultsSrv := newTestUI(t, &harness.Results{})
	for name, url := range map[string]string{"config": configSrv.URL, "results": resultsSrv.URL} {
		t.Run(name, func(t *testing.T) {
			status, _, body := get(t, url+"/")
			if status != http.StatusOK {
				t.Fatalf("GET / status = %d", status)
			}
			for _, unwanted := range []string{"<script src=", `src="http://`, `src="https://`, "<link"} {
				if strings.Contains(strings.ToLower(body), unwanted) {
					t.Errorf("page contains non-local asset %q", unwanted)
				}
			}
			if !strings.Contains(body, "<style>") || !strings.Contains(body, `src="/logo.svg"`) {
				t.Error("page should use embedded styles and the local logo")
			}
		})
	}
}

func TestWebUIIndexShowsCleanupErrors(t *testing.T) {
	results := &harness.Results{}
	results.AddCleanupError(errors.New("cleanup boom"))
	_, srv := newTestUI(t, results)
	_, _, body := get(t, srv.URL+"/")
	for _, want := range []string{"Cleanup errors", "cleanup boom"} {
		if !strings.Contains(body, want) {
			t.Errorf("index HTML missing %q", want)
		}
	}
}

func TestWebUIConfigPostRedirectsToResults(t *testing.T) {
	_, srv, _ := newConfigTestUI(t)
	client := &http.Client{CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Post(srv.URL+"/config", "application/x-www-form-urlencoded", strings.NewReader("server=http://dav.example.com&user=alice&pass=secret"))
	if err != nil {
		t.Fatalf("POST /config: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("POST /config status = %d, want 303", resp.StatusCode)
	}
	if location := resp.Header.Get("Location"); location != "/" {
		t.Fatalf("POST /config Location = %q, want /", location)
	}

	status, _, body := get(t, srv.URL+"/")
	if status != http.StatusOK {
		t.Fatalf("redirect GET / status = %d, want 200", status)
	}
	if !strings.Contains(body, "caldavtest results") {
		t.Fatal("redirect did not reach the results page")
	}
}
