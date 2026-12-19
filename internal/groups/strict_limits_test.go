package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/harness"
)

func TestStrictAttendeeLimitPerInstance(t *testing.T) {
	for _, probe := range []struct {
		name             string
		master, override int
		want             string
	}{
		{name: "total above limit across separate instances is valid", master: 2, override: 2},
		{name: "master above limit", master: 3, override: 2, want: "max-attendees-per-instance"},
		{name: "override above limit", master: 2, override: 3, want: "max-attendees-per-instance"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			body := strictAttendeeLimitBody("uid", "mailto:bob@example.test", "mailto:alice@example.test", probe.master, probe.override)
			precondition := strictSchedulingAttendeeLimitPrecondition(body, 2)
			if precondition.local != probe.want {
				t.Fatalf("precondition = %q, want %q", precondition.local, probe.want)
			}
		})
	}
}

func TestStrictAttendeeExceededEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name         string
		limit        int
		accept       bool
		want         harness.Status
		wantDetail   string
		wantRejected int
		wantDelivery int
	}{
		{name: "compliant", limit: 2, want: harness.StatusPass, wantRejected: 2, wantDelivery: 1},
		{name: "accepted invalid writes fail", limit: 2, accept: true, want: harness.StatusFail, wantDelivery: 3},
		{name: "absent property skips", want: harness.StatusSkip, wantDetail: "does not define"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19d.6-max-attendees-exceeded", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.maxAttendees = probe.limit
				fake.acceptLimitInvalid = probe.accept
			})
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("attendee exceeded result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.rejected != probe.wantRejected || fake.deliveries != probe.wantDelivery {
				t.Fatalf("rejected=%d deliveries=%d; want %d and %d", fake.rejected, fake.deliveries, probe.wantRejected, probe.wantDelivery)
			}
			if len(fake.calendars) != 1 || !fake.calendars["/calendars/original"] || len(fake.objects) != 0 {
				t.Fatalf("attendee-limit fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}

func TestStrictAttendeeBoundaryEndToEnd(t *testing.T) {
	for _, probe := range []struct {
		name         string
		limit        int
		allprop      bool
		want         harness.Status
		wantDetail   string
		wantPatches  int
		wantDelivery int
	}{
		{name: "compliant", limit: 2, want: harness.StatusPass, wantPatches: 1, wantDelivery: 1},
		{name: "allprop inclusion is should-not", limit: 2, allprop: true, want: harness.StatusPass, wantDetail: "SHOULD NOT", wantPatches: 1, wantDelivery: 1},
		{name: "absent property skips", want: harness.StatusSkip, wantDetail: "does not define"},
		{name: "invalid value fails", limit: -1, want: harness.StatusError, wantDetail: "positive integer"},
		{name: "excessive fixture limit skips", limit: strictAttendeeLimitFixtureCap + 1, want: harness.StatusSkip, wantDetail: "safe fixture cap"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			fake, items := runStrictSchedulingFakeCase(t, "19d.5-max-attendees-boundary", func(fake *strictSchedulingFake) {
				fake.secondUser = true
				fake.maxAttendees = probe.limit
				fake.includeLimitAllprop = probe.allprop
			})
			if len(items) != 1 || items[0].Status != probe.want || probe.wantDetail != "" && !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("attendee boundary result = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.patches != probe.wantPatches || fake.deliveries != probe.wantDelivery || fake.rejected != 0 {
				t.Fatalf("patches=%d deliveries=%d rejected=%d; want %d, %d, 0", fake.patches, fake.deliveries, fake.rejected, probe.wantPatches, probe.wantDelivery)
			}
			if len(fake.calendars) != 1 || !fake.calendars["/calendars/original"] || len(fake.objects) != 0 {
				t.Fatalf("attendee-limit fixtures leaked: calendars=%v objects=%v", fake.calendars, fake.objects)
			}
		})
	}
}
