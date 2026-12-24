package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictProxyRemovalCompliant(t *testing.T) {
	for _, test := range []struct {
		name      string
		fault     string
		total     int
		patches   int
		propfinds int
		gets      int
		puts      int
		posts     int
		deletes   int
	}{
		{name: "default", total: 221, patches: 22, propfinds: 155, gets: 30, puts: 7, posts: 0, deletes: 4},
		{name: "public-baseline", fault: "public-baseline", total: 221, patches: 22, propfinds: 155, gets: 30, puts: 7, posts: 0, deletes: 4},
		{name: "unrelated-members", fault: "removal-unrelated", total: 221, patches: 22, propfinds: 155, gets: 30, puts: 7, posts: 0, deletes: 4},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.4-proxy-membership-removal")
			if result.Status != harness.StatusPass {
				t.Fatalf("status = %s, detail = %s", result.Status, result.Detail)
			}
			if !strings.Contains(result.Detail, "direct/indirect removal immediately revoked reverse properties and effective/operational access") {
				t.Errorf("detail = %q", result.Detail)
			}
			strictProxyFakeClean(t, fake)
			if fake.requests != test.total || fake.patches != test.patches || fake.propfinds != test.propfinds || fake.gets != test.gets || fake.puts != test.puts || fake.posts != test.posts || fake.deletes != test.deletes {
				t.Errorf("requests = total %d patches %d propfinds %d gets %d puts %d posts %d deletes %d, want %d/%d/%d/%d/%d/%d/%d", fake.requests, fake.patches, fake.propfinds, fake.gets, fake.puts, fake.posts, fake.deletes, test.total, test.patches, test.propfinds, test.gets, test.puts, test.posts, test.deletes)
			}
		})
	}
}

func TestStrictProxyRemovalSkip(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "second-user-missing", fault: "second-user-missing", detail: "second-user principal"},
		{name: "schedule-missing", fault: "schedule-missing", detail: "scheduling Inbox and Outbox"},
		{name: "baseline-hidden", fault: "privilege-baseline-hidden", detail: "baseline is inconclusive"},
		{name: "preexisting-indirect", fault: "preexisting-indirect", detail: "preexisting indirect membership"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.4-proxy-membership-removal")
			if result.Status != harness.StatusSkip || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want substring %q", result.Status, result.Detail, test.detail)
			}
			if test.fault == "schedule-missing" {
				fake.mu.Lock()
				requests := fake.requests
				fake.mu.Unlock()
				if requests != 0 {
					t.Errorf("feature-gated SKIP performed %d requests", requests)
				}
				return
			}
			strictProxyFakeClean(t, fake)
		})
	}
}

func TestStrictProxyRemovalFaults(t *testing.T) {
	for _, test := range []struct {
		name   string
		fault  string
		detail string
	}{
		{name: "reverse-stale", fault: "removal-reverse-stale", detail: "changed calendar-proxy-read-for"},
		{name: "group-stale", fault: "removal-group-stale", detail: "changed group-membership"},
		{name: "privilege-stale", fault: "removal-privilege-stale", detail: "revoked privileges"},
		{name: "access-stale", fault: "removal-access-stale", detail: "revoked GET: status 200"},
		{name: "removal-refused", fault: "removal-refused", detail: "removal was refused with HTTP 403"},
		{name: "unrelated-mutation", fault: "removal-unrelated-mutation", detail: "removed groups members on"},
		{name: "cleanup-residual", fault: "removal-cleanup-residual", detail: "cleanup restore read was refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictProxyFake(test.fault)
			result := runStrictProxyCase(t, fake, "19i.4-proxy-membership-removal")
			if result.Status != harness.StatusFail || !strings.Contains(result.Detail, test.detail) {
				t.Fatalf("status = %s, detail = %s, want substring %q", result.Status, result.Detail, test.detail)
			}
			if test.fault == "removal-cleanup-residual" {
				fake.mu.Lock()
				residual := false
				for group, baseline := range fake.baseline {
					residual = residual || !strictProxyMembershipEqual(fake.members[group], baseline)
				}
				fake.members = map[string][]string{}
				for group, baseline := range fake.baseline {
					fake.members[group] = append([]string{}, baseline...)
				}
				fake.removalSeen = false
				fake.mu.Unlock()
				if !residual {
					t.Error("cleanup fault left no residual membership")
				}
			}
			strictProxyFakeClean(t, fake)
		})
	}
}
