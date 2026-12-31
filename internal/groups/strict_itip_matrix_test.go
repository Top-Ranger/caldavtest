package groups

import (
	"net/url"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

var strictITIPHTTPParallel = make(chan struct{}, 8)

func strictITIPParallelHTTP(t *testing.T) {
	t.Helper()
	t.Parallel()
	strictITIPHTTPParallel <- struct{}{}
	t.Cleanup(func() { <-strictITIPHTTPParallel })
}

func strictITIPCounters(matrix *strictITIPFake) map[string]int {
	counters := map[string]int{"total": 0}
	for method, count := range matrix.requests {
		counters[method] = count
		counters["total"] += count
	}
	return counters
}

func strictITIPCheckCleanFake(t *testing.T, fake *strictSchedulingFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for path := range fake.calendars {
		if path != "/calendars/original" {
			t.Errorf("calendar fixture leaked: %s", path)
		}
	}
	for path := range fake.plainCollections {
		t.Errorf("collection fixture leaked: %s", path)
	}
	for path := range fake.objects {
		t.Errorf("object fixture leaked: %s", path)
	}
	want := strictDefaultCalendarState{Present: true, Href: "/calendars/original/"}
	if !strictDefaultCalendarSameState(fake.state, want) {
		t.Errorf("default calendar state = %+v, want %+v", fake.state, want)
	}
}

func strictITIPCheckWire(t *testing.T, fake *strictSchedulingFake, profile string) {
	t.Helper()
	fake.mu.Lock()
	wire := append([]strictITIPWireRequest(nil), fake.itipMatrix.wire...)
	requests := map[string]int{}
	for method, count := range fake.itipMatrix.requests {
		requests[method] = count
	}
	fake.mu.Unlock()
	wireCounts := map[string]int{}
	methodPUTs := 0
	baselinePUTs := 0
	destinations := map[string]int{}
	for _, request := range wire {
		wireCounts[request.Method]++
		switch request.Method {
		case "POST":
			if request.Path != "/outbox" {
				t.Errorf("POST path = %q, want /outbox", request.Path)
			}
			if request.ContentType != "text/calendar; charset=utf-8" {
				t.Errorf("POST Content-Type = %q", request.ContentType)
			}
			if _, err := strictITIPParse(request.Body); err != nil {
				t.Errorf("POST body: %v", err)
			}
		case "PUT":
			if request.ContentType != "text/calendar; charset=utf-8" {
				t.Errorf("PUT Content-Type = %q", request.ContentType)
			}
			root, err := strictITIPParse(request.Body)
			if err != nil {
				t.Errorf("PUT body: %v", err)
				continue
			}
			if strictITIPPropertyCount(root, "METHOD") != 0 {
				methodPUTs++
			} else {
				baselinePUTs++
			}
		case "COPY", "MOVE":
			if request.Depth != "0" {
				t.Errorf("%s Depth = %q, want 0", request.Method, request.Depth)
			}
			if request.Overwrite != "F" && request.Overwrite != "T" {
				t.Errorf("%s Overwrite = %q", request.Method, request.Overwrite)
			}
			if !strings.Contains(request.Path, "strict-itip-source-object") {
				t.Errorf("%s source path = %q", request.Method, request.Path)
			}
			destination, err := url.Parse(request.Destination)
			if err != nil {
				t.Errorf("%s Destination: %v", request.Method, err)
				continue
			}
			if destination.Scheme != "http" || destination.Host != request.Host || destination.User != nil || destination.RawQuery != "" || destination.Fragment != "" {
				t.Errorf("%s cross-origin or unsafe Destination = %q, Host = %q", request.Method, request.Destination, request.Host)
			}
			if !strings.Contains(destination.Path, "strict-itip-object") {
				t.Errorf("%s destination path = %q", request.Method, destination.Path)
			}
			destinations[request.Method+"/"+request.Overwrite]++
		}
	}
	for _, method := range []string{"POST", "PUT", "COPY", "MOVE"} {
		if wireCounts[method] != requests[method] {
			t.Errorf("%s wire/request counts = %d/%d", method, wireCounts[method], requests[method])
		}
	}
	wantMethods := 0
	wantBaselines := 0
	wantDestinations := map[string]int{}
	switch profile {
	case "implicit-put":
		wantMethods, wantBaselines = 8, 4
	case "implicit-copy-move":
		wantMethods, wantBaselines = 40, 20
		wantDestinations = map[string]int{"COPY/F": 8, "COPY/T": 8, "MOVE/F": 8, "MOVE/T": 8}
	}
	if methodPUTs != wantMethods || baselinePUTs != wantBaselines {
		t.Errorf("METHOD/baseline PUTs = %d/%d, want %d/%d", methodPUTs, baselinePUTs, wantMethods, wantBaselines)
	}
	if !reflect.DeepEqual(destinations, wantDestinations) {
		t.Errorf("Destination/Overwrite counts = %v, want %v", destinations, wantDestinations)
	}
}

func TestStrictITIPMatrixCompliant(t *testing.T) {
	t.Parallel()
	profiles := []struct {
		name     string
		setup    func(*strictITIPFake)
		detail   string
		counters map[string]int
	}{
		{
			name: "general-reduced",
			setup: func(matrix *strictITIPFake) {
				matrix.general["VFREEBUSY/PUBLISH"] = true
			},
			detail:   "general accepted/refused controls 1/23, general rejections 37, free-busy rejections 0, implicit rejections 0",
			counters: map[string]int{"total": 1101, "DELETE": 2, "MKCALENDAR": 1, "POST": 62, "PROPFIND": 1036},
		},
		{
			name: "general-extended",
			setup: func(matrix *strictITIPFake) {
				matrix.general["VFREEBUSY/PUBLISH"] = true
				matrix.extended = true
			},
			detail:   "general accepted/refused controls 3/21, general rejections 40, free-busy rejections 0, implicit rejections 0",
			counters: map[string]int{"total": 1152, "DELETE": 2, "MKCALENDAR": 1, "POST": 65, "PROPFIND": 1084},
		},
		{
			name: "general-nested",
			setup: func(matrix *strictITIPFake) {
				matrix.general["VEVENT/REQUEST"] = true
				matrix.extended = true
				matrix.fault = "general-nondefault-error"
			},
			detail:   "general accepted/refused controls 3/21, general rejections 78, free-busy rejections 0, implicit rejections 0",
			counters: map[string]int{"total": 1798, "DELETE": 2, "MKCALENDAR": 1, "POST": 103, "PROPFIND": 1692},
		},
		{
			name: "free-busy",
			setup: func(matrix *strictITIPFake) {
				matrix.freeBusy = true
			},
			detail:   "general accepted/refused controls 0/22, general rejections 0, free-busy rejections 26, implicit rejections 0",
			counters: map[string]int{"total": 897, "DELETE": 2, "MKCALENDAR": 1, "POST": 50, "PROPFIND": 844},
		},
		{
			name: "implicit-put",
			setup: func(matrix *strictITIPFake) {
				matrix.implicit = true
			},
			detail:   "general accepted/refused controls 0/22, general rejections 0, free-busy rejections 0, implicit rejections 8",
			counters: map[string]int{"total": 761, "DELETE": 12, "GET": 64, "MKCALENDAR": 1, "MKCOL": 1, "POST": 23, "PROPFIND": 648, "PUT": 12},
		},
		{
			name: "implicit-copy-move",
			setup: func(matrix *strictITIPFake) {
				matrix.implicit = true
				matrix.source = true
			},
			detail:   "general accepted/refused controls 0/22, general rejections 0, free-busy rejections 0, implicit rejections 40",
			counters: map[string]int{"total": 4281, "COPY": 16, "DELETE": 108, "GET": 1968, "MKCALENDAR": 1, "MKCOL": 1, "MOVE": 16, "POST": 23, "PROPFIND": 2088, "PUT": 60},
		},
	}
	for _, profile := range profiles {
		t.Run(profile.name, func(t *testing.T) {
			strictITIPParallelHTTP(t)
			matrix := newStrictITIPFake()
			profile.setup(matrix)
			fake, items := runStrictSchedulingFakeCase(t, strictITIPMatrixCaseID, func(fake *strictSchedulingFake) {
				fake.itipMatrix = matrix
			})
			if len(items) != 1 || items[0].Status != harness.StatusPass || !strings.Contains(items[0].Detail, profile.detail) {
				t.Fatalf("result = %+v, want PASS containing %q", items, profile.detail)
			}
			fake.mu.Lock()
			counters := strictITIPCounters(matrix)
			fake.mu.Unlock()
			if !reflect.DeepEqual(counters, profile.counters) {
				t.Errorf("counters = %v, want %v", counters, profile.counters)
			}
			strictITIPCheckWire(t, fake, profile.name)
			strictITIPCheckCleanFake(t, fake)
		})
	}
}
