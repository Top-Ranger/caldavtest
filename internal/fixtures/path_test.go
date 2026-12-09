package fixtures

import (
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
)

func TestJoinPath(t *testing.T) {
	cases := []struct {
		parts []string
		want  string
	}{
		{[]string{"/dav/alice/calendars/", "ns/cal"}, "/dav/alice/calendars/ns/cal"},
		{[]string{"dav/alice", "/ns/", "/ev.ics"}, "/dav/alice/ns/ev.ics"},
		{[]string{"/"}, "/"},
		{[]string{"", ""}, "/"},
	}
	for _, c := range cases {
		if got := JoinPath(c.parts...); got != c.want {
			t.Errorf("JoinPath%v = %q, want %q", c.parts, got, c.want)
		}
	}
}

func TestHomePath(t *testing.T) {
	cl, _ := client.New(config.ClientConfig{Server: "http://127.0.0.1:1", User: "u", Password: "p"})
	r := NewRun(cl, 1, nil)
	got := r.HomePath("/dav/alice/calendars/", "cal")
	want := "/dav/alice/calendars/" + r.Path("cal")
	if got != want {
		t.Errorf("HomePath = %q, want %q", got, want)
	}
}

func TestNormalizePath(t *testing.T) {
	if got := normalizePath("dav//alice///cal/"); got != "/dav/alice/cal/" {
		t.Errorf("normalizePath = %q", got)
	}
}
