package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/harness"
)

func runStrictSchedulingDeliveryFakeCase(t *testing.T, fault string, prepare func(*strictSchedulingDenialFake), run func(context.Context, *harness.T) error) (*strictSchedulingDenialFake, []harness.Result) {
	t.Helper()
	fake := newStrictSchedulingDenialFake(t, fault)
	if prepare != nil {
		prepare(fake)
	}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	newClient := func(user string) *client.Client {
		cl, err := client.New(config.ClientConfig{Server: server.URL, User: user, Password: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		return cl
	}
	features := strictSchedulingDenialFeatures()
	features.CurrentPrincipal = "/principals/alice/"
	results := &harness.Results{}
	runner := harness.New(harness.Options{Client: newClient("alice"), Client2: newClient("bob"), Features: features, Results: results, Seed: 34})
	runner.Register(harness.Group{Name: "delivery", Cases: []harness.Case{{ID: "delivery", Group: "delivery", Run: strictSchedulingDeliveryCase("test", run)}}})
	runner.RunSelected(context.Background(), []string{"delivery"})
	return fake, results.Snapshot()
}

func strictSchedulingDeliveryRemoveBaselineRead(fake *strictSchedulingDenialFake) {
	for _, path := range []string{"/inbox/alice", "/inbox/bob"} {
		resource := fake.resources[path]
		other := "bob"
		if path == "/inbox/bob" {
			other = "alice"
		}
		resource.aces[1] = strictSchedulingDenialFakeMakeACE("/principals/"+other, true, false, strictSchedulingDenialKey("schedule-deliver-reply"))
		resource.aclText = ""
		resource.current = nil
		fake.baselineACL[path] = strictSchedulingDenialFakeBaselineACL(resource)
	}
}

func strictSchedulingDeliveryRemoveBaselineGrantee(fake *strictSchedulingDenialFake) {
	for _, path := range []string{"/inbox/alice", "/inbox/bob"} {
		resource := fake.resources[path]
		other := "bob"
		if path == "/inbox/bob" {
			other = "alice"
		}
		grantee := "/principals/" + other
		aces := resource.aces[:0]
		for _, ace := range resource.aces {
			if ace.principal != grantee {
				aces = append(aces, ace)
			}
		}
		resource.aces = aces
		resource.aclText = ""
		resource.current = nil
		fake.baselineACL[path] = strictSchedulingDenialFakeBaselineACL(resource)
	}
}

func TestStrictSchedulingDeliveryTreeParsingDoesNotWeakenACLValidation(t *testing.T) {
	root, err := strictParseXML([]byte(`<D:supported-privilege-set xmlns:D="DAV:"><D:supported-privilege><D:privilege><D:all/></D:privilege><D:description>All privileges</D:description></D:supported-privilege></D:supported-privilege-set>`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictACEvaluationParseTree(root); err == nil {
		t.Fatal("strict ACL parsing accepted a description without xml:lang")
	}
	tree, err := strictACEvaluationParseTreeMode(root, false)
	if err != nil {
		t.Fatalf("provisioning tree parsing failed: %v", err)
	}
	if tree.nodes[strictSchedulingDenialDAVKey("all")] == nil {
		t.Fatal("provisioning tree omitted DAV:all")
	}
	aclRoot, err := strictParseXML([]byte(`<D:acl xmlns:D="DAV:"><D:ace><D:principal><D:authenticated/></D:principal><D:grant/></D:ace></D:acl>`))
	if err != nil {
		t.Fatal(err)
	}
	cl, err := client.New(config.ClientConfig{Server: "http://example.test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := strictACEvaluationParseACL(aclRoot, cl, "/inbox/", tree); err == nil {
		t.Fatal("strict ACL parsing accepted an empty grant")
	}
	aces, err := strictACEvaluationParseACLMode(aclRoot, cl, "/inbox/", tree, true)
	if err != nil || len(aces) != 1 {
		t.Fatalf("provisioning ACL parsing = %+v, %v", aces, err)
	}
}

func TestStrictSchedulingDeliveryProvisionAndRestore(t *testing.T) {
	fake, items := runStrictSchedulingDeliveryFakeCase(t, "", strictSchedulingDeliveryRemoveBaselineRead, func(context.Context, *harness.T) error {
		return nil
	})
	if len(items) != 1 || items[0].Status != harness.StatusPass {
		t.Fatalf("results = %+v", items)
	}
	strictSchedulingDenialFakeClean(t, fake)
}

func TestStrictSchedulingDeliveryMergeACLRestore(t *testing.T) {
	fake, items := runStrictSchedulingDeliveryFakeCase(t, "merge-acl", strictSchedulingDeliveryRemoveBaselineGrantee, func(context.Context, *harness.T) error {
		return nil
	})
	if len(items) != 1 || items[0].Status != harness.StatusPass || !strings.Contains(items[0].Detail, "explicit empty grant") {
		t.Fatalf("results = %+v", items)
	}
	strictSchedulingDenialFakeClean(t, fake)
}

func TestStrictSchedulingDeliveryPreservesIndependentFailure(t *testing.T) {
	fake, items := runStrictSchedulingDeliveryFakeCase(t, "", strictSchedulingDeliveryRemoveBaselineRead, func(_ context.Context, t *harness.T) error {
		t.Errorf("independent scheduling failure")
		return nil
	})
	if len(items) != 1 || items[0].Status != harness.StatusFail || !strings.Contains(items[0].Detail, "independent scheduling failure") {
		t.Fatalf("results = %+v", items)
	}
	strictSchedulingDenialFakeClean(t, fake)
}

func TestStrictSchedulingDeliveryRefusalPrecedence(t *testing.T) {
	for _, probe := range []struct {
		name       string
		fault      string
		want       harness.Status
		wantDetail string
	}{
		{name: "unchanged refusal skips", fault: "refuse-acl-once", want: harness.StatusSkip, wantDetail: "refused without mutation"},
		{name: "refused mutation fails", fault: "refused-mutation", want: harness.StatusFail, wantDetail: "changed state"},
	} {
		t.Run(probe.name, func(t *testing.T) {
			called := false
			fake, items := runStrictSchedulingDeliveryFakeCase(t, probe.fault, strictSchedulingDeliveryRemoveBaselineRead, func(context.Context, *harness.T) error {
				called = true
				return nil
			})
			if called {
				t.Error("test body ran after provisioning failed")
			}
			if len(items) != 1 || items[0].Status != probe.want || !strings.Contains(items[0].Detail, probe.wantDetail) {
				t.Fatalf("results = %+v, want %s containing %q", items, probe.want, probe.wantDetail)
			}
			strictSchedulingDenialFakeClean(t, fake)
		})
	}
}
