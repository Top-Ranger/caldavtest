package groups

import (
	"context"
	"fmt"
	"net/http"

	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictPrincipalSearchNamedResult struct {
	collection string
	result     strictPrincipalSearchResult
}

type strictPrincipalSearchState struct {
	run              *strictPrincipalSearchRun
	principal        string
	own              string
	collections      []strictPrincipalSearchCollection
	singleCollection string
}

func strictPrincipalSearchHasProperty(collection strictPrincipalSearchCollection, property strictPrincipalSearchProperty) bool {
	key := strictPrincipalSearchPropertyKey(property)
	for _, candidate := range collection.properties {
		if strictPrincipalSearchPropertyKey(candidate) == key {
			return true
		}
	}
	return false
}

func strictPrincipalSearchCollectionsFor(state *strictPrincipalSearchState, criteria []strictPrincipalSearchCriterion) []strictPrincipalSearchCollection {
	var collections []strictPrincipalSearchCollection
	for _, collection := range state.collections {
		matched := true
		for _, criterion := range criteria {
			for _, property := range criterion.properties {
				if !strictPrincipalSearchHasProperty(collection, property) {
					matched = false
				}
			}
		}
		if matched {
			collections = append(collections, collection)
		}
	}
	return collections
}

func strictPrincipalSearchValidateFixtureReturns(t *harness.T, result strictPrincipalSearchResult, returnProperties []strictPrincipalSearchProperty, fixtures []*strictPrincipalSearchFixture, own, label string) error {
	if err := strictPrincipalSearchValidateReturns(t, result, returnProperties, own, nil, label); err != nil {
		return err
	}
	for _, fixture := range fixtures {
		for _, property := range returnProperties {
			if strictPrincipalSearchPropertyKey(property) == strictPrincipalSearchPropertyKey(fixture.property) {
				if err := strictPrincipalSearchValidateReturns(t, result, []strictPrincipalSearchProperty{property}, own, fixture, label); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func strictPrincipalSearchAll(ctx context.Context, t *harness.T, state *strictPrincipalSearchState, collections []strictPrincipalSearchCollection, criteria []strictPrincipalSearchCriterion, returnProperties []strictPrincipalSearchProperty, fixtures []*strictPrincipalSearchFixture, label string) (strictPrincipalSearchResult, []strictPrincipalSearchNamedResult, error) {
	var named []strictPrincipalSearchNamedResult
	var results []strictPrincipalSearchResult
	for _, collection := range collections {
		result, err := strictPrincipalSearchReport(ctx, t, t.Client, collection.path, label+" "+collection.path, criteria, returnProperties, false)
		if err != nil {
			return strictPrincipalSearchResult{}, nil, err
		}
		if err := strictPrincipalSearchValidateFixtureReturns(t, result, returnProperties, fixtures, state.own, label+" "+collection.path); err != nil {
			return strictPrincipalSearchResult{}, nil, err
		}
		named = append(named, strictPrincipalSearchNamedResult{collection: collection.path, result: result})
		results = append(results, result)
	}
	return strictPrincipalSearchUnion(results...), named, nil
}

func strictPrincipalSearchRequireOwn(t *harness.T, result strictPrincipalSearchResult, own, label string, want bool) error {
	found := result.responses[own] != nil
	if found != want {
		t.Errorf("%s own principal presence = %v, want %v; responses = %d", label, found, want, len(result.responses))
		return fmt.Errorf("own principal search presence differs")
	}
	return nil
}

func strictPrincipalSearchRequireEmpty(t *harness.T, result strictPrincipalSearchResult, label string) error {
	if len(result.responses) != 0 {
		t.Errorf("%s returned %d responses, want an empty result", label, len(result.responses))
		return fmt.Errorf("search was not empty")
	}
	return nil
}

func strictPrincipalSearchApplyToCollections(ctx context.Context, t *harness.T, state *strictPrincipalSearchState, property strictPrincipalSearchProperty, label string) (string, []strictPrincipalSearchCollection, bool, error) {
	candidates := []string{state.principal}
	for _, collection := range state.collections {
		candidates = append(candidates, collection.path)
	}
	principalCollectionSet := strictPrincipalSearchProperty{space: davNamespace, local: "principal-collection-set", prefix: "D"}
	for _, candidate := range candidates {
		value, err := strictPrincipalSearchReadProperty(ctx, t, t.Client, candidate, principalCollectionSet, label+" "+candidate)
		if err != nil {
			return "", nil, false, err
		}
		if value.status == http.StatusNotFound {
			continue
		}
		if value.status != http.StatusOK {
			t.Notef("%s principal-collection-set propstat %d on %s is inapplicable", label, value.status, candidate)
			continue
		}
		var collections []strictPrincipalSearchCollection
		seen := map[string]bool{}
		for _, href := range strictXMLHrefs(value.node) {
			resolved, err := strictPrincipalSearchResolveResource(t.Client, candidate, href)
			if err != nil {
				return "", nil, false, err
			}
			key := strictHrefPath(resolved)
			if seen[key] {
				continue
			}
			seen[key] = true
			found := false
			for _, collection := range state.collections {
				if strictHrefPath(collection.path) == key {
					collections = append(collections, collection)
					found = true
					break
				}
			}
			if !found {
				collection, err := strictPrincipalSearchDiscoverCollection(ctx, t, t.Client, resolved, label+" apply-to "+resolved)
				if err != nil {
					return "", nil, false, err
				}
				state.collections = append(state.collections, collection)
				collections = append(collections, collection)
			}
		}
		usable := false
		for _, collection := range collections {
			if strictPrincipalSearchHasProperty(collection, property) {
				usable = true
			}
		}
		if usable {
			return candidate, collections, true, nil
		}
	}
	return "", nil, false, nil
}

func strictPrincipalSearchReturnCode(response *strictXMLNode, property strictPrincipalSearchProperty) (int, int, error) {
	code := 0
	matches := 0
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		if strictXMLFirst(prop, property.space, property.local) == nil {
			continue
		}
		matches++
		var err error
		code, err = dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			return 0, matches, err
		}
	}
	return code, matches, nil
}

func strictPrincipalSearchRunCase(ctx context.Context, t *harness.T) error {
	if len(t.Feats.PrincipalCollections) == 0 {
		return harness.NotApplicablef("19i.5 no principal collection was discovered")
	}
	principal, err := strictPrincipalSearchResolve(t.Client, ownPrincipal(t))
	if err != nil {
		return err
	}
	state := &strictPrincipalSearchState{run: &strictPrincipalSearchRun{}, principal: principal, own: strictHrefPath(principal)}
	defer strictPrincipalSearchRestoreDeferred(ctx, t, state.run)
	seenCollections := map[string]bool{}
	for _, href := range t.Feats.PrincipalCollections {
		path, err := strictPrincipalSearchResolve(t.Client, href)
		if err != nil {
			return err
		}
		key := strictHrefPath(path)
		if seenCollections[key] {
			continue
		}
		seenCollections[key] = true
		collection, err := strictPrincipalSearchDiscoverCollection(ctx, t, t.Client, path, "19i.5 discovery "+path)
		if err != nil {
			return err
		}
		state.collections = append(state.collections, collection)
	}
	seenProperties := map[string]bool{}
	var candidates []strictPrincipalSearchProperty
	for _, collection := range state.collections {
		for _, property := range collection.properties {
			key := strictPrincipalSearchPropertyKey(property)
			if !seenProperties[key] && len(candidates) < 4 {
				seenProperties[key] = true
				candidates = append(candidates, property)
			}
		}
	}
	for index, property := range candidates {
		token := t.Fixtures.Path(fmt.Sprintf("principal-search-probe-%d", index))
		fixture, err := strictPrincipalSearchProbeFixture(ctx, t, t.Client, principal, property, token, fmt.Sprintf("19i.5 probe %s", property.local))
		if err != nil {
			return err
		}
		if fixture != nil {
			state.run.fixtures = append(state.run.fixtures, fixture)
			if len(state.run.fixtures) == 2 {
				break
			}
		}
	}
	if len(state.run.fixtures) == 0 {
		return harness.NotApplicablef("19i.5 no discovered searchable property accepted a unique full-value fixture")
	}
	first := state.run.fixtures[0]
	singleCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: first.match}}
	singleCollections := strictPrincipalSearchCollectionsFor(state, singleCriteria)
	single, named, err := strictPrincipalSearchAll(ctx, t, state, singleCollections, singleCriteria, []strictPrincipalSearchProperty{first.property}, state.run.fixtures, "19i.5 single full-value")
	if err != nil {
		return err
	}
	if err := strictPrincipalSearchRequireOwn(t, single, state.own, "19i.5 single full-value", true); err != nil {
		return err
	}
	for _, item := range named {
		if item.result.responses[state.own] != nil {
			state.singleCollection = item.collection
			break
		}
	}
	unsupported := strictPrincipalSearchProperty{space: "urn:caldavtest:unsupported-principal-search", local: "unsupported", prefix: "X"}
	unsupportedCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{unsupported}, match: t.Fixtures.Path("principal-search-unsupported")}}
	unsupportedResult, _, err := strictPrincipalSearchAll(ctx, t, state, state.collections, unsupportedCriteria, nil, nil, "19i.5 unsupported property")
	if err != nil {
		return err
	}
	if err := strictPrincipalSearchRequireEmpty(t, unsupportedResult, "19i.5 unsupported property"); err != nil {
		return err
	}
	if len(state.run.fixtures) >= 2 {
		second := state.run.fixtures[1]
		andCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: first.match}, {properties: []strictPrincipalSearchProperty{second.property}, match: second.match}}
		andCollections := strictPrincipalSearchCollectionsFor(state, andCriteria)
		if len(andCollections) == 0 {
			t.Notef("19i.5 AND profiles are skipped because no discovered collection advertises both writable properties")
		} else {
			andResult, _, err := strictPrincipalSearchAll(ctx, t, state, andCollections, andCriteria, []strictPrincipalSearchProperty{first.property, second.property}, state.run.fixtures, "19i.5 AND property-search elements")
			if err != nil {
				return err
			}
			if err := strictPrincipalSearchRequireOwn(t, andResult, state.own, "19i.5 AND property-search elements", true); err != nil {
				return err
			}
			negativeCriteria := []strictPrincipalSearchCriterion{andCriteria[0], {properties: []strictPrincipalSearchProperty{second.property}, match: t.Fixtures.Path("principal-search-and-absent")}}
			negative, _, err := strictPrincipalSearchAll(ctx, t, state, andCollections, negativeCriteria, nil, nil, "19i.5 AND negative")
			if err != nil {
				return err
			}
			if err := strictPrincipalSearchRequireEmpty(t, negative, "19i.5 AND negative"); err != nil {
				return err
			}
		}
	} else {
		t.Notef("19i.5 AND profiles are skipped because fewer than two discovered properties accepted unique fixtures")
	}
	resource, applyCollections, applyOK, err := strictPrincipalSearchApplyToCollections(ctx, t, state, first.property, "19i.5 apply-to discovery")
	if err != nil {
		return err
	}
	if !applyOK {
		t.Notef("19i.5 apply-to profile is skipped because no accessible resource advertised a usable principal-collection-set")
	} else {
		applyCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: first.match}}
		applyCollections = strictPrincipalSearchCollectionsFor(&strictPrincipalSearchState{collections: applyCollections}, applyCriteria)
		direct, _, err := strictPrincipalSearchAll(ctx, t, state, applyCollections, applyCriteria, []strictPrincipalSearchProperty{first.property}, state.run.fixtures, "19i.5 apply-to direct union")
		if err != nil {
			return err
		}
		applied, err := strictPrincipalSearchReport(ctx, t, t.Client, resource, "19i.5 apply-to REPORT", applyCriteria, []strictPrincipalSearchProperty{first.property}, true)
		if err != nil {
			return err
		}
		if err := strictPrincipalSearchValidateFixtureReturns(t, applied, []strictPrincipalSearchProperty{first.property}, state.run.fixtures, state.own, "19i.5 apply-to REPORT"); err != nil {
			return err
		}
		if !strictPrincipalSearchSameHrefs(direct, applied) {
			t.Errorf("19i.5 apply-to href set differs from the direct collection union: direct %d applied %d", len(direct.responses), len(applied.responses))
			return fmt.Errorf("apply-to collection set differs")
		}
		if err := strictPrincipalSearchRequireOwn(t, applied, state.own, "19i.5 apply-to REPORT", true); err != nil {
			return err
		}
		t.Notef("19i.5 apply-to matched the direct union across %d selected collections", len(applyCollections))
	}
	if state.singleCollection != "" {
		private := strictPrincipalSearchProperty{space: "urn:caldavtest:inaccessible-return", local: "private", prefix: "X"}
		returnProperties := []strictPrincipalSearchProperty{first.property, private}
		result, err := strictPrincipalSearchReport(ctx, t, t.Client, state.singleCollection, "19i.5 return propstats", singleCriteria, returnProperties, false)
		if err != nil {
			return err
		}
		if err := strictPrincipalSearchValidateFixtureReturns(t, result, returnProperties, state.run.fixtures, state.own, "19i.5 return propstats"); err != nil {
			return err
		}
		ownResponse := result.responses[state.own]
		code, matches, err := strictPrincipalSearchReturnCode(ownResponse, private)
		if err != nil {
			return err
		}
		if matches != 1 || code != http.StatusForbidden && code != http.StatusNotFound {
			t.Errorf("19i.5 inaccessible return property propstat code = %d matches = %d, want one 403 or 404", code, matches)
			return fmt.Errorf("inaccessible return property was not reported by propstat")
		}
		t.Notef("19i.5 inaccessible return property was reported with propstat %d", code)
	} else {
		t.Notef("19i.5 return-propstat profile is skipped because no positive collection was available")
	}
	if len(state.run.fixtures) >= 2 {
		second := state.run.fixtures[1]
		shared := first.match
		ok, err := strictPrincipalSearchSetSimple(ctx, t, second, shared, "19i.5 shared AND fixture")
		if err != nil {
			return err
		}
		if !ok {
			t.Notef("19i.5 multiple-elements-within-prop AND profile is skipped because the shared fixture became unavailable")
		} else {
			sharedCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property, second.property}, match: shared}}
			collections := strictPrincipalSearchCollectionsFor(state, sharedCriteria)
			positive, _, err := strictPrincipalSearchAll(ctx, t, state, collections, sharedCriteria, []strictPrincipalSearchProperty{first.property, second.property}, state.run.fixtures, "19i.5 AND within prop")
			if err != nil {
				return err
			}
			if err := strictPrincipalSearchRequireOwn(t, positive, state.own, "19i.5 AND within prop", true); err != nil {
				return err
			}
			changed, err := strictPrincipalSearchSetSimple(ctx, t, second, t.Fixtures.Path("principal-search-prop-and-changed"), "19i.5 prop AND negative fixture")
			if err != nil {
				return err
			}
			if !changed {
				t.Notef("19i.5 prop AND negative profile is skipped because its fixture became unavailable")
			} else {
				negative, _, err := strictPrincipalSearchAll(ctx, t, state, collections, sharedCriteria, nil, nil, "19i.5 AND within prop negative")
				if err != nil {
					return err
				}
				if err := strictPrincipalSearchRequireEmpty(t, negative, "19i.5 AND within prop negative"); err != nil {
					return err
				}
			}
		}
	}
	mixedDone := false
	for _, fixture := range state.run.fixtures {
		matches := []string{t.Fixtures.Path("principal-search-mixed-a"), t.Fixtures.Path("principal-search-mixed-b"), t.Fixtures.Path("principal-search-mixed-c")}
		ok, err := strictPrincipalSearchSetMixed(ctx, t, fixture, matches, "19i.5 mixed fixture "+fixture.property.local)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		for _, match := range matches {
			criteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{fixture.property}, match: match}}
			collections := strictPrincipalSearchCollectionsFor(state, criteria)
			result, _, err := strictPrincipalSearchAll(ctx, t, state, collections, criteria, nil, nil, "19i.5 mixed segment "+match)
			if err != nil {
				return err
			}
			if err := strictPrincipalSearchRequireOwn(t, result, state.own, "19i.5 mixed segment", true); err != nil {
				return err
			}
		}
		joined := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{fixture.property}, match: matches[0] + matches[1]}}
		collections := strictPrincipalSearchCollectionsFor(state, joined)
		joinedResult, _, err := strictPrincipalSearchAll(ctx, t, state, collections, joined, nil, nil, "19i.5 mixed noncontiguous negative")
		if err != nil {
			return err
		}
		if err := strictPrincipalSearchRequireEmpty(t, joinedResult, "19i.5 mixed noncontiguous negative"); err != nil {
			return err
		}
		mixedDone = true
		break
	}
	if !mixedDone {
		t.Notef("19i.5 mixed-content profile is skipped because no writable searchable property preserved distinct contiguous segments")
	}
	if err := strictPrincipalSearchRestoreAll(ctx, t, state.run, "19i.5 fixture restoration"); err != nil {
		return err
	}
	state.run.cleaned = true
	t.Notef("19i.5 RFC 3744 base REPORT profiles and original-property restoration completed; Apple-token semantics remain unasserted because the specification is not pinned")
	return nil
}
