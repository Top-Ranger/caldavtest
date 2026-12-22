package groups

import (
	"net/http"
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

const strictDigestReplayCaseID = "19f.13a-digest-authorization-replay"

func strictDigestReplayRequestCount(requests []strictDigestWriteFakeRequest, replay bool) int {
	count := 0
	for _, request := range requests {
		if request.replay == replay {
			count++
		}
	}
	return count
}

func TestStrictDigestReplayEndToEnd(t *testing.T) {
	for _, profile := range []struct {
		name            string
		legacy          bool
		basicOnly       bool
		anonymousStatus int
		authInt         bool
		postSupported   bool
		postNoop        bool
		replayStatus    int
		replayMethod    string
		replayNoop      bool
		want            harness.Status
		wantDetails     []string
		wantRequests    int
		wantReplays     int
	}{
		{
			name: "auth accepts PUT and POST replay", postSupported: true,
			wantDetails:  []string{"PUT accepted=2 rejected=0 skipped=0", "POST accepted=2 rejected=0 skipped=0"},
			wantRequests: 95, wantReplays: 4,
		},
		{
			name: "auth rejects PUT and POST replay", postSupported: true, replayStatus: http.StatusUnauthorized,
			wantDetails:  []string{"PUT accepted=0 rejected=2 skipped=0 statuses=map[401:2]", "POST accepted=0 rejected=2 skipped=0 statuses=map[401:2]"},
			wantRequests: 78, wantReplays: 4,
		},
		{
			name: "legacy accepts old PUT authorization", legacy: true,
			wantDetails:  []string{"legacy session has no nonce count", "PUT accepted=2 rejected=0 skipped=0", "POST replay not exercised"},
			wantRequests: 22, wantReplays: 2,
		},
		{
			name: "legacy rejects old PUT authorization", legacy: true, replayStatus: http.StatusUnauthorized,
			wantDetails:  []string{"PUT accepted=0 rejected=2 skipped=0 statuses=map[401:2]", "POST replay not exercised"},
			wantRequests: 22, wantReplays: 2,
		},
		{
			name: "auth int skips counterfeit bodies", authInt: true, postSupported: true,
			wantDetails:  []string{"PUT accepted=1 rejected=0 skipped=1", "POST accepted=1 rejected=0 skipped=1"},
			wantRequests: 60, wantReplays: 2,
		},
		{
			name: "auth int rejects exact replay", authInt: true, postSupported: true, replayStatus: http.StatusUnauthorized,
			wantDetails:  []string{"PUT accepted=0 rejected=1 skipped=1 statuses=map[401:1]", "POST accepted=0 rejected=1 skipped=1 statuses=map[401:1]"},
			wantRequests: 53, wantReplays: 2,
		},
		{
			name: "auth accepts unchanged PUT replay", replayNoop: true,
			wantDetails:  []string{"PUT accepted=2 rejected=0 skipped=0", "accepted replay left the representation unchanged"},
			wantRequests: 28, wantReplays: 2,
		},
		{
			name: "auth accepts unchanged POST replay", postSupported: true, replayMethod: http.MethodPost, replayNoop: true,
			wantDetails:  []string{"POST accepted=2 rejected=0 skipped=0", "accepted replay left the collection unchanged"},
			wantRequests: 78, wantReplays: 4,
		},
		{
			name: "no Digest challenge", basicOnly: true,
			want: harness.StatusSkip, wantDetails: []string{"no usable Digest challenge"}, wantRequests: 1,
		},
		{
			name: "anonymous access", anonymousStatus: 207,
			want: harness.StatusSkip, wantDetails: []string{"no authentication challenge"}, wantRequests: 1,
		},
		{
			name:         "POST unsupported",
			wantDetails:  []string{"PUT accepted=2 rejected=0 skipped=0", "POST control returned HTTP 405"},
			wantRequests: 28, wantReplays: 2,
		},
		{
			name: "POST no observable member", postSupported: true, postNoop: true,
			wantDetails:  []string{"POST control produced no observable member"},
			wantRequests: 28, wantReplays: 2,
		},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictDigestWriteFake()
			fake.legacy = profile.legacy
			fake.basicOnly = profile.basicOnly
			fake.anonymousStatus = profile.anonymousStatus
			fake.authInt = profile.authInt
			fake.postSupported = profile.postSupported
			fake.postNoop = profile.postNoop
			fake.replayStatus = profile.replayStatus
			fake.replayMethod = profile.replayMethod
			fake.replayNoop = profile.replayNoop
			items, requests, objects, collections := runStrictDigestWriteFakeCaseID(t, fake, strictDigestReplayCaseID)
			wanted := profile.want
			if wanted == "" {
				wanted = harness.StatusPass
			}
			if len(items) != 1 || items[0].Status != wanted {
				for _, request := range requests {
					t.Logf("request: %+v", request)
				}
				t.Fatalf("result = %+v, want %s", items, wanted)
			}
			for _, detail := range profile.wantDetails {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("detail = %q, want substring %q", items[0].Detail, detail)
				}
			}
			if profile.wantRequests != 0 && len(requests) != profile.wantRequests {
				t.Errorf("requests = %d, want %d", len(requests), profile.wantRequests)
			}
			if got := strictDigestReplayRequestCount(requests, true); got != profile.wantReplays {
				for _, request := range requests {
					if request.replay {
						t.Logf("replay request: %+v", request)
					}
				}
				t.Errorf("replay requests = %d, want %d", got, profile.wantReplays)
			}
			if objects != 0 || collections != 1 {
				t.Errorf("residual objects/collections = %d/%d, requests=%d", objects, collections, len(requests))
			}
			t.Logf("requests=%d detail=%s", len(requests), items[0].Detail)
		})
	}
}

func TestStrictDigestReplayFaults(t *testing.T) {
	for _, profile := range []struct {
		name              string
		postSupported     bool
		replayStatus      int
		replayMethod      string
		replayMutate      bool
		replayCorrupt     bool
		postControlStatus int
		postControlMutate bool
		wanted            harness.Status
		wantDetails       []string
		wantRequests      int
		wantReplays       int
	}{
		{
			name: "invalid replay status", replayStatus: http.StatusInternalServerError,
			wantDetails: []string{"want 2xx policy acceptance or appropriate 4xx rejection"}, wantRequests: 16, wantReplays: 1,
		},
		{
			name: "rejected PUT replay mutates state", replayStatus: http.StatusForbidden, replayMutate: true,
			wantDetails: []string{"rejected replay changed the stored representation or ETag"}, wantRequests: 16, wantReplays: 1,
		},
		{
			name: "accepted PUT replay stores corrupt body", replayStatus: http.StatusNoContent, replayMutate: true, replayCorrupt: true,
			wantDetails: []string{"accepted replay stored an unexpected representation"}, wantRequests: 16, wantReplays: 1,
		},
		{
			name: "rejected POST replay mutates state", postSupported: true, replayStatus: http.StatusForbidden, replayMethod: http.MethodPost, replayMutate: true,
			wantDetails: []string{"rejected replay changed collection state"}, wantRequests: 50, wantReplays: 3,
		},
		{
			name: "accepted POST replay stores corrupt body", postSupported: true, replayStatus: http.StatusCreated, replayMethod: http.MethodPost, replayMutate: true, replayCorrupt: true,
			wantDetails: []string{"accepted replay had unexpected collection state"}, wantRequests: 50, wantReplays: 3,
		},
		{
			name: "POST control unauthorized", postSupported: true, postControlStatus: http.StatusUnauthorized,
			wanted: harness.StatusError, wantDetails: []string{"POST control returned HTTP 401"}, wantRequests: 29, wantReplays: 2,
		},
		{
			name: "POST control hidden mutation", postSupported: true, postControlStatus: http.StatusForbidden, postControlMutate: true,
			wanted: harness.StatusError, wantDetails: []string{"rejected POST control changed state"}, wantRequests: 31, wantReplays: 2,
		},
	} {
		t.Run(profile.name, func(t *testing.T) {
			fake := newStrictDigestWriteFake()
			fake.postSupported = profile.postSupported
			fake.replayStatus = profile.replayStatus
			fake.replayMethod = profile.replayMethod
			fake.replayMutate = profile.replayMutate
			fake.replayCorrupt = profile.replayCorrupt
			fake.postControlStatus = profile.postControlStatus
			fake.postControlMutate = profile.postControlMutate
			items, requests, objects, collections := runStrictDigestWriteFakeCaseID(t, fake, strictDigestReplayCaseID)
			wanted := profile.wanted
			if wanted == "" {
				wanted = harness.StatusFail
			}
			if len(items) != 1 || items[0].Status != wanted {
				t.Fatalf("result = %+v, want %s", items, wanted)
			}
			for _, detail := range profile.wantDetails {
				if !strings.Contains(items[0].Detail, detail) {
					t.Errorf("detail = %q, want substring %q", items[0].Detail, detail)
				}
			}
			if len(requests) != profile.wantRequests {
				t.Errorf("requests = %d, want %d", len(requests), profile.wantRequests)
			}
			if got := strictDigestReplayRequestCount(requests, true); got != profile.wantReplays {
				for _, request := range requests {
					if request.replay {
						t.Logf("replay request: %+v", request)
					}
				}
				t.Errorf("replay requests = %d, want %d", got, profile.wantReplays)
			}
			if objects != 0 || collections != 1 {
				t.Errorf("residual objects/collections = %d/%d, requests=%d", objects, collections, len(requests))
			}
			t.Logf("requests=%d detail=%s", len(requests), items[0].Detail)
		})
	}
}
