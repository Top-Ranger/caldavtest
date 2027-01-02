package groups

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

type strictDigestWriteFakeObject struct {
	body []byte
	etag string
}

type strictDigestWriteFakeRequest struct {
	method string
	path   string
	status int
	digest bool
	replay bool
	dual   bool
	nc     string
}

type strictDigestWriteFake struct {
	mu                    sync.Mutex
	legacy                bool
	basicOnly             bool
	anonymousStatus       int
	configuredUser        string
	authInt               bool
	postSupported         bool
	postNoop              bool
	acceptInvalidResponse bool
	acceptInvalidPost     bool
	invalidResponseStatus int
	mutateInvalidQop      bool
	postControlStatus     int
	postControlMutate     bool
	replayStatus          int
	replayMethod          string
	replayMutate          bool
	replayCorrupt         bool
	replayNoop            bool
	dualStatus            int
	dualMethod            string
	dualAccept            bool
	dualMutate            bool
	dualExistingOnly      bool
	dualProtected         bool
	objects               map[string]strictDigestWriteFakeObject
	collections           map[string]bool
	authorizations        map[string]int
	requests              []strictDigestWriteFakeRequest
	etag                  int
	post                  int
}

func newStrictDigestWriteFake() *strictDigestWriteFake {
	return &strictDigestWriteFake{
		objects:        map[string]strictDigestWriteFakeObject{},
		collections:    map[string]bool{"/cal": true},
		authorizations: map[string]int{},
	}
}

func strictDigestWriteFakeCollection(path string) string {
	return "/" + strings.Trim(path, "/")
}

func (f *strictDigestWriteFake) challenge() string {
	if f.basicOnly {
		return `Basic realm="dav"`
	}
	if f.legacy {
		return `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=MD5`
	}
	if f.authInt {
		return `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth-int", opaque="op1"`
	}
	return `Digest realm="dav@example.com", nonce="abc123nonce", algorithm=SHA-256, qop="auth", opaque="op1"`
}

func strictDigestWriteFakeHash(legacy bool, value string) string {
	if legacy {
		sum := md5.Sum([]byte(value))
		return hex.EncodeToString(sum[:])
	}
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (f *strictDigestWriteFake) store(path string, body []byte) {
	f.etag++
	f.objects[path] = strictDigestWriteFakeObject{body: append([]byte(nil), body...), etag: fmt.Sprintf("etag-%d", f.etag)}
}

func (f *strictDigestWriteFake) authorize(r *http.Request, body []byte) int {
	authorization := r.Header.Get("Authorization")
	if f.basicOnly || !strings.HasPrefix(authorization, "Digest ") {
		return http.StatusUnauthorized
	}
	parameters := strictDigestSessionParameters(authorization)
	if parameters == nil {
		return http.StatusBadRequest
	}
	required := []string{"username", "realm", "nonce", "uri", "algorithm", "response"}
	if !f.legacy {
		required = append(required, "cnonce", "nc", "qop", "opaque")
	}
	for _, name := range required {
		if parameters[name] == "" {
			return http.StatusBadRequest
		}
	}
	user := f.configuredUser
	if user == "" {
		user = "alice"
	}
	if parameters["username"] != user || parameters["realm"] != "dav@example.com" {
		return http.StatusUnauthorized
	}
	expectedAlgorithm := "SHA-256"
	if f.legacy {
		expectedAlgorithm = "MD5"
	}
	if parameters["algorithm"] != expectedAlgorithm || parameters["nonce"] != "abc123nonce" {
		return http.StatusUnauthorized
	}
	if parameters["uri"] != r.URL.RequestURI() {
		return http.StatusBadRequest
	}
	if f.legacy {
		if parameters["cnonce"] != "" || parameters["nc"] != "" || parameters["qop"] != "" || parameters["opaque"] != "" {
			if f.mutateInvalidQop && parameters["qop"] != "" && r.Method == http.MethodPut {
				if _, exists := f.objects[r.URL.Path]; exists {
					f.store(r.URL.Path, body)
				}
			}
			return http.StatusUnauthorized
		}
	} else {
		expectedQop := "auth"
		if f.authInt {
			expectedQop = "auth-int"
		}
		if parameters["qop"] != expectedQop {
			if f.mutateInvalidQop && r.Method == http.MethodPut {
				if _, exists := f.objects[r.URL.Path]; exists {
					f.store(r.URL.Path, body)
				}
			}
			return http.StatusUnauthorized
		}
		if parameters["opaque"] != "op1" {
			return http.StatusUnauthorized
		}
		if len(parameters["nc"]) != 8 {
			return http.StatusBadRequest
		}
		if _, err := hex.DecodeString(parameters["nc"]); err != nil {
			return http.StatusBadRequest
		}
	}
	ha1 := strictDigestWriteFakeHash(f.legacy, user+":dav@example.com:secret")
	ha2Value := r.Method + ":" + parameters["uri"]
	if f.authInt {
		ha2Value += ":" + strictDigestWriteFakeHash(false, string(body))
	}
	ha2 := strictDigestWriteFakeHash(f.legacy, ha2Value)
	expected := ""
	if f.legacy {
		expected = strictDigestWriteFakeHash(true, ha1+":"+parameters["nonce"]+":"+ha2)
	} else {
		expected = strictDigestWriteFakeHash(false, ha1+":"+parameters["nonce"]+":"+parameters["nc"]+":"+parameters["cnonce"]+":"+parameters["qop"]+":"+ha2)
	}
	if !strings.EqualFold(parameters["response"], expected) {
		if f.acceptInvalidResponse || f.acceptInvalidPost && r.Method == http.MethodPost {
			return 0
		}
		if f.invalidResponseStatus != 0 {
			return f.invalidResponseStatus
		}
		return http.StatusUnauthorized
	}
	return 0
}

func strictDigestWriteFakeResponse(href string, collection bool) string {
	resourceType := "<D:resourcetype/>"
	if collection {
		resourceType = "<D:resourcetype><D:collection/></D:resourcetype>"
	}
	return fmt.Sprintf(`<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, href, resourceType)
}

func (f *strictDigestWriteFake) propfind(w http.ResponseWriter, r *http.Request) int {
	path := r.URL.Path
	if _, exists := f.objects[path]; exists {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:">` + strictDigestWriteFakeResponse(path, false) + `</D:multistatus>`))
		return http.StatusMultiStatus
	}
	collection := strictDigestWriteFakeCollection(path)
	if !f.collections[collection] {
		w.WriteHeader(http.StatusNotFound)
		return http.StatusNotFound
	}
	responses := strictDigestWriteFakeResponse(path, true)
	if r.Header.Get("Depth") == "1" {
		prefix := collection + "/"
		for href := range f.objects {
			if strings.HasPrefix(href, prefix) {
				responses += strictDigestWriteFakeResponse(href, false)
			}
		}
	}
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:">` + responses + `</D:multistatus>`))
	return http.StatusMultiStatus
}

func (f *strictDigestWriteFake) recordRequest(r *http.Request, status int, replay bool) {
	authorization := r.Header.Get("Authorization")
	parameters := strictDigestSessionParameters(authorization)
	f.requests = append(f.requests, strictDigestWriteFakeRequest{
		method: r.Method, path: r.URL.Path, status: status,
		digest: strings.HasPrefix(authorization, "Digest "), replay: replay,
		dual: parameters["username"] != "" && parameters["username*"] != "", nc: parameters["nc"],
	})
}

func (f *strictDigestWriteFake) mutateReplay(r *http.Request, body []byte) {
	if f.replayCorrupt {
		body = []byte("corrupt-replay")
	}
	switch r.Method {
	case http.MethodPut:
		f.store(r.URL.Path, body)
	case http.MethodPost:
		collection := strictDigestWriteFakeCollection(r.URL.Path)
		if f.collections[collection] {
			f.post++
			f.store(fmt.Sprintf("%s/post-%d.txt", collection, f.post), body)
		}
	}
}

func (f *strictDigestWriteFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	authorization := r.Header.Get("Authorization")
	if authorization == "" && f.anonymousStatus != 0 {
		f.recordRequest(r, f.anonymousStatus, false)
		w.WriteHeader(f.anonymousStatus)
		return
	}
	replay := strings.HasPrefix(authorization, "Digest ") && (r.Method == http.MethodPut || r.Method == http.MethodPost) && f.authorizations[authorization] > 0
	if authorization != "" {
		f.authorizations[authorization]++
	}
	status := f.authorize(r, body)
	dual := false
	if status == 0 {
		parameters := strictDigestSessionParameters(authorization)
		dual = parameters["username"] != "" && parameters["username*"] != ""
		if dual {
			status = http.StatusBadRequest
			if f.dualMethod == "" || f.dualMethod == r.Method {
				if f.dualAccept {
					status = 0
				} else {
					if f.dualStatus != 0 {
						status = f.dualStatus
					}
					if f.dualMutate {
						if f.dualExistingOnly && r.Method == http.MethodPut {
							if _, exists := f.objects[r.URL.Path]; exists {
								f.store(r.URL.Path, body)
							}
						} else {
							f.mutateReplay(r, body)
						}
					}
				}
			}
		}
	}
	if status == 0 && replay && (f.replayMethod == "" || f.replayMethod == r.Method) {
		switch {
		case f.replayStatus != 0:
			status = f.replayStatus
			if f.replayMutate {
				f.mutateReplay(r, body)
			}
		case f.replayNoop:
			status = http.StatusNoContent
		}
	}
	if status != 0 {
		if status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", f.challenge())
		}
		f.recordRequest(r, status, replay)
		if f.dualProtected && dual && (f.dualMethod == "" || f.dualMethod == r.Method) {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>/cal/</D:href></D:response></D:multistatus>`))
		} else {
			w.WriteHeader(status)
		}
		return
	}
	status = http.StatusMethodNotAllowed
	switch r.Method {
	case "MKCOL":
		f.collections[strictDigestWriteFakeCollection(r.URL.Path)] = true
		status = http.StatusCreated
	case http.MethodPut:
		_, exists := f.objects[r.URL.Path]
		f.store(r.URL.Path, body)
		status = http.StatusCreated
		if exists {
			status = http.StatusNoContent
		}
	case http.MethodGet:
		object, exists := f.objects[r.URL.Path]
		if !exists {
			status = http.StatusNotFound
			w.WriteHeader(status)
			break
		}
		w.Header().Set("ETag", object.etag)
		status = http.StatusOK
		w.WriteHeader(status)
		_, _ = w.Write(object.body)
	case "PROPFIND":
		status = f.propfind(w, r)
	case http.MethodPost:
		collection := strictDigestWriteFakeCollection(r.URL.Path)
		if !f.collections[collection] {
			status = http.StatusNotFound
			break
		}
		if !f.postSupported {
			status = http.StatusMethodNotAllowed
			break
		}
		if f.postNoop {
			status = http.StatusNoContent
			break
		}
		if f.postControlStatus != 0 {
			if f.postControlMutate {
				f.post++
				path := fmt.Sprintf("%s/post-%d.txt", collection, f.post)
				f.store(path, body)
			}
			status = f.postControlStatus
			break
		}
		f.post++
		path := fmt.Sprintf("%s/post-%d.txt", collection, f.post)
		f.store(path, body)
		w.Header().Set("Location", path)
		status = http.StatusCreated
	case http.MethodDelete:
		_, objectExists := f.objects[r.URL.Path]
		collection := strictDigestWriteFakeCollection(r.URL.Path)
		collectionExists := f.collections[collection]
		delete(f.objects, r.URL.Path)
		delete(f.collections, collection)
		prefix := collection + "/"
		for href := range f.objects {
			if strings.HasPrefix(href, prefix) {
				delete(f.objects, href)
			}
		}
		status = http.StatusNoContent
		if !objectExists && !collectionExists {
			status = http.StatusNotFound
		}
	}
	f.recordRequest(r, status, replay)
	if r.Method != http.MethodGet && r.Method != "PROPFIND" {
		w.WriteHeader(status)
	}
}

func (f *strictDigestWriteFake) snapshot() ([]strictDigestWriteFakeRequest, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]strictDigestWriteFakeRequest{}, f.requests...), len(f.objects), len(f.collections)
}

func runStrictDigestWriteFakeCaseID(t *testing.T, fake *strictDigestWriteFake, id string) ([]harness.Result, []strictDigestWriteFakeRequest, int, int) {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	user := fake.configuredUser
	if user == "" {
		user = "alice"
	}
	clientValue, err := client.New(config.ClientConfig{Server: server.URL, User: user, Password: "secret", Auth: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	features := &discovery.Features{CalendarHome: "/cal/", PlainHome: "/cal/", GenericHome: "/cal/", HasCalendar: true}
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: clientValue, Features: features, Results: results, Seed: 37,
		FixturePrefixes: []string{"/cal/"},
	})
	registerStrictDigest(runner)
	runner.RunSelected(context.Background(), []string{id})
	requests, objects, collections := fake.snapshot()
	return results.Snapshot(), requests, objects, collections
}

func runStrictDigestWriteFakeCase(t *testing.T, fake *strictDigestWriteFake) ([]harness.Result, []strictDigestWriteFakeRequest, int, int) {
	t.Helper()
	return runStrictDigestWriteFakeCaseID(t, fake, "19f.13-digest-altered-write-fields")
}

func TestStrictDigestWriteEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name            string
		legacy          bool
		basicOnly       bool
		anonymousStatus int
		postSupported   bool
		postNoop        bool
		want            harness.Status
		wantDetails     []string
		wantRequests    int
	}{
		{name: "compliant PUT and POST", postSupported: true, want: harness.StatusPass, wantDetails: []string{"PUT altered=26 skipped=0 statuses=map[400:18 401:8]", "POST altered=13 skipped=0 statuses=map[400:9 401:4]"}, wantRequests: 239},
		{name: "legacy no qop", legacy: true, postSupported: true, want: harness.StatusPass, wantDetails: []string{"PUT altered=20 skipped=6", "POST altered=10 skipped=3"}, wantRequests: 194},
		{name: "POST unsupported", want: harness.StatusPass, wantDetails: []string{"PUT altered=26 skipped=0", "POST valid control returned HTTP 405; POST alterations not exercised"}, wantRequests: 160},
		{name: "POST no observable member", postSupported: true, postNoop: true, want: harness.StatusPass, wantDetails: []string{"POST valid control produced no observable member; POST alterations not exercised"}, wantRequests: 160},
		{name: "no Digest challenge", basicOnly: true, want: harness.StatusSkip, wantDetails: []string{"no usable Digest challenge"}, wantRequests: 1},
		{name: "anonymous access", anonymousStatus: 207, want: harness.StatusSkip, wantDetails: []string{"no authentication challenge"}, wantRequests: 1},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictDigestWriteFake()
			fake.legacy = profile.legacy
			fake.basicOnly = profile.basicOnly
			fake.anonymousStatus = profile.anonymousStatus
			fake.postSupported = profile.postSupported
			fake.postNoop = profile.postNoop
			items, requests, objects, collections := runStrictDigestWriteFakeCase(t, fake)
			if len(items) != 1 || items[0].Status != profile.want {
				for _, request := range requests {
					t.Logf("request: %+v", request)
				}
				t.Fatalf("result = %+v, want %s", items, profile.want)
			}
			for _, detail := range profile.wantDetails {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("detail = %q, want substring %q", items[0].Detail, detail)
				}
			}
			if profile.wantRequests != 0 && len(requests) != profile.wantRequests {
				t.Errorf("requests = %d, want %d", len(requests), profile.wantRequests)
			}
			if objects != 0 || collections != 1 {
				t.Errorf("residual objects/collections = %d/%d, requests=%d", objects, collections, len(requests))
			}
			t.Logf("requests=%d detail=%s", len(requests), items[0].Detail)
		})
	}
}

func TestStrictDigestWriteFaults(t *testing.T) {
	for _, profile := range []struct {
		name                  string
		acceptInvalidResponse bool
		acceptInvalidPost     bool
		invalidResponseStatus int
		mutateInvalidQop      bool
		postControlStatus     int
		postControlMutate     bool
		wanted                harness.Status
	}{
		{name: "create authentication bypass", acceptInvalidResponse: true},
		{name: "wrong rejection status", invalidResponseStatus: 500},
		{name: "overwrite rollback mutation", mutateInvalidQop: true},
		{name: "POST authentication bypass", acceptInvalidPost: true},
		{name: "POST control unauthorized", postControlStatus: http.StatusUnauthorized, wanted: harness.StatusError},
		{name: "POST control hidden mutation", postControlStatus: http.StatusForbidden, postControlMutate: true, wanted: harness.StatusError},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictDigestWriteFake()
			fake.postSupported = true
			fake.acceptInvalidResponse = profile.acceptInvalidResponse
			fake.acceptInvalidPost = profile.acceptInvalidPost
			fake.invalidResponseStatus = profile.invalidResponseStatus
			fake.mutateInvalidQop = profile.mutateInvalidQop
			fake.postControlStatus = profile.postControlStatus
			fake.postControlMutate = profile.postControlMutate
			items, requests, objects, collections := runStrictDigestWriteFakeCase(t, fake)
			wanted := profile.wanted
			if wanted == "" {
				wanted = harness.StatusFail
			}
			if len(items) != 1 || items[0].Status != wanted {
				t.Fatalf("result = %+v, want %s", items, wanted)
			}
			if objects != 0 || collections != 1 {
				t.Errorf("residual objects/collections = %d/%d, requests=%d", objects, collections, len(requests))
			}
			t.Logf("requests=%d detail=%s", len(requests), items[0].Detail)
		})
	}
}
