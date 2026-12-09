package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"caldavtest/internal/config"
)

func TestNoAuthSendsNoAuthorizationHeader(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if gotAuth == "" {
			w.Header().Set("WWW-Authenticate", `Basic realm="dav"`)
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()
	cl, err := New(config.ClientConfig{Server: srv.URL, User: "u", Password: "p"})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := cl.Do(context.Background(), Request{Method: "GET", Path: "/", NoAuth: true})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 401 {
		t.Errorf("status = %d, want 401", resp.Status)
	}
	if gotAuth != "" {
		t.Errorf("Authorization header sent despite NoAuth: %q", gotAuth)
	}
	resp2, err := cl.Do(context.Background(), Request{Method: "GET", Path: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if resp2.Status != 200 || gotAuth == "" {
		t.Errorf("authenticated request: status=%d auth=%q", resp2.Status, gotAuth)
	}
}
