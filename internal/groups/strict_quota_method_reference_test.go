package groups

import (
	"math/big"
	"reflect"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/harness"
)

func TestStrictQuotaMethodReferenceMatrix(t *testing.T) {
	reference := []struct {
		name    string
		method  string
		atomic  bool
		partial string
	}{
		{name: "put-create", method: "PUT", partial: "recorded"},
		{name: "put-overwrite", method: "PUT", partial: "recorded"},
		{name: "proppatch", method: "PROPPATCH", atomic: true, partial: "forbidden"},
		{name: "mkcol", method: "MKCOL", partial: "recorded"},
		{name: "copy-resource", method: "COPY", partial: "complete-or-absent"},
		{name: "move-resource", method: "MOVE", partial: "exactly-once"},
		{name: "copy-collection", method: "COPY", partial: "independent-subtrees"},
		{name: "move-collection", method: "MOVE", partial: "independent-subtrees-exactly-once"},
	}
	profiles := strictQuotaMethodProfiles()
	if len(profiles) != len(reference) {
		t.Fatalf("profiles = %v, want %d literal reference rows", profiles, len(reference))
	}
	for index, row := range reference {
		if profiles[index] != row.name {
			t.Errorf("profile %d = %q, want %q", index, profiles[index], row.name)
		}
		if row.atomic && row.partial != "forbidden" {
			t.Errorf("reference row %s has inconsistent atomicity", row.name)
		}
	}
}

func TestStrictQuotaMethodReferenceAllocation(t *testing.T) {
	used, _ := new(big.Int).SetString("1234567890123456789012345678901234567890", 10)
	available, _ := new(big.Int).SetString("999999999999999999999999999999999999999999", 10)
	allocation := new(big.Int).Add(used, available)
	before := strictQuotaAccountingSnapshot{used: used, available: available}
	for _, test := range []struct {
		name  string
		after *big.Int
		want  bool
	}{
		{name: "below", after: new(big.Int).Sub(allocation, big.NewInt(1)), want: true},
		{name: "equal", after: new(big.Int).Set(allocation), want: true},
		{name: "above", after: new(big.Int).Add(allocation, big.NewInt(1)), want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			harnessT := &harness.T{}
			after := strictQuotaAccountingSnapshot{used: test.after, available: new(big.Int).Set(available)}
			if got := strictQuotaMethodCheckAllocation(harnessT, "reference", before, after); got != test.want {
				t.Errorf("allocation check = %t, want %t", got, test.want)
			}
		})
	}
	huge := strictQuotaMethodSnapshot{quota: strictQuotaAccountingSnapshot{used: used, available: available}}
	if _, reason := strictQuotaMethodCandidateSize(huge, 1); reason == "" {
		t.Errorf("huge arbitrary-precision availability was not bounded")
	}
}

func TestStrictQuotaMethodReferenceMultistatus(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	harnessT := &harness.T{Client: cl}
	fixture := strictQuotaMethodNewFixture("reference")
	fixture.source = "dav/source"
	fixture.destination = "dav/destination"
	for _, test := range []struct {
		name        string
		href        string
		status      string
		internal    bool
		crossOrigin bool
		valid       bool
		failed      map[string]bool
	}{
		{name: "source failed collection", href: "http://example.test/dav/source/failed", status: "HTTP/1.1 507 Insufficient Storage", internal: true, valid: true, failed: map[string]bool{"/failed": true}},
		{name: "destination failed file", href: "/dav/destination/independent/child.txt", status: "HTTP/1.1 403 Forbidden", internal: true, valid: true, failed: map[string]bool{"/independent/child.txt": false}},
		{name: "request root", href: "/dav/source", status: "HTTP/1.1 507 Insufficient Storage", valid: true, failed: map[string]bool{}},
		{name: "destination root", href: "/dav/destination", status: "HTTP/1.1 507 Insufficient Storage", internal: true, valid: true, failed: map[string]bool{"": true}},
		{name: "cross origin", href: "http://127.0.0.1:1/dav/source/failed", status: "HTTP/1.1 507 Insufficient Storage", crossOrigin: true, valid: true, failed: map[string]bool{}},
		{name: "unknown href", href: "/dav/unknown", status: "HTTP/1.1 507 Insufficient Storage", valid: false, failed: map[string]bool{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			body := []byte(`<D:multistatus xmlns:D="DAV:"><D:response><D:href>` + test.href + `</D:href><D:status>` + test.status + `</D:status><D:error><D:quota-not-exceeded/></D:error></D:response></D:multistatus>`)
			info := strictQuotaMethodCollectionResponseInfo(harnessT, fixture, &client.Response{Status: 207, Body: body})
			if info.internal != test.internal || info.crossOrigin != test.crossOrigin || info.valid != test.valid || !reflect.DeepEqual(info.failed, test.failed) {
				t.Errorf("info = %+v, want internal/cross/valid %t/%t/%t failed %v", info, test.internal, test.crossOrigin, test.valid, test.failed)
			}
		})
	}
}

func TestStrictQuotaMethodReferenceNamespace(t *testing.T) {
	col := "dav/root/col"
	child := col + "/child.txt"
	fixture := strictQuotaMethodNewFixture("reference")
	fixture.header.paths = []string{col, child}
	fixture.header.collections = []string{col}
	fixture.header.bodyPaths = map[string]bool{child: true}
	consistent := strictHeaderSnapshot{Paths: map[string]strictHeaderPathState{
		col: {
			PropfindStatus: 207, ResourceType: strictLivePropertyValue{Status: 200, Collection: true}, MembersStatus: 207,
			Members: []string{"/" + col, "/" + child},
		},
		child: {GETStatus: 200, PropfindStatus: 207, ResourceType: strictLivePropertyValue{Status: 200}},
	}}
	if !strictQuotaMethodNamespace(&harness.T{}, "reference", fixture, consistent, nil) {
		t.Errorf("consistent namespace rejected")
	}
	unknown := strictHeaderSnapshot{Paths: map[string]strictHeaderPathState{}}
	for path, state := range consistent.Paths {
		unknown.Paths[path] = state
	}
	root := unknown.Paths[col]
	root.Members = append(root.Members, "/"+col+"/unknown.txt")
	unknown.Paths[col] = root
	if strictQuotaMethodNamespace(&harness.T{}, "reference", fixture, unknown, nil) {
		t.Errorf("unknown member accepted")
	}
	orphan := strictHeaderSnapshot{Paths: map[string]strictHeaderPathState{}}
	for path, state := range consistent.Paths {
		orphan.Paths[path] = state
	}
	root = orphan.Paths[col]
	root.PropfindStatus = 404
	orphan.Paths[col] = root
	if strictQuotaMethodNamespace(&harness.T{}, "reference", fixture, orphan, nil) {
		t.Errorf("child with absent parent accepted")
	}
	mismatch := strictHeaderSnapshot{Paths: map[string]strictHeaderPathState{}}
	for path, state := range consistent.Paths {
		mismatch.Paths[path] = state
	}
	file := mismatch.Paths[child]
	file.GETStatus = 404
	mismatch.Paths[child] = file
	if strictQuotaMethodNamespace(&harness.T{}, "reference", fixture, mismatch, nil) {
		t.Errorf("GET/PROPFIND mismatch accepted")
	}
}

func TestStrictQuotaMethodExactlyOneNegativeRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	Register(runner)
	matches := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictQuotaMethodCaseID {
				continue
			}
			matches++
			if registered.Kind != harness.Negative || registered.Group != "strict-quota-method" {
				t.Errorf("registration = kind %v group %q", registered.Kind, registered.Group)
			}
		}
	}
	if matches != 1 {
		t.Errorf("registered matches = %d, want exactly one", matches)
	}
}
