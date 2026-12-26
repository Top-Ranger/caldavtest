package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictPositionProfile struct {
	name        string
	method      string
	position    string
	reference   string
	target      string
	replacement bool
	sameParent  bool
	want        []string
	alternate   []string
}

func strictPositionIndex(members []string, segment string) int {
	for index, candidate := range members {
		if candidate == segment {
			return index
		}
	}
	return -1
}

func strictPositionRemove(members []string, index int) []string {
	out := make([]string, 0, len(members)-1)
	out = append(out, members[:index]...)
	out = append(out, members[index+1:]...)
	return out
}

func strictPositionInsert(members []string, index int, segment string) []string {
	members = append(members, "")
	copy(members[index+1:], members[index:])
	members[index] = segment
	return members
}

func strictPositionOrder(profile strictPositionProfile, appendSameParent bool) []string {
	members := append([]string(nil), strictOrderInitialMembers()...)
	if profile.replacement && profile.position == "" {
		return members
	}
	sourceIndex := -1
	if profile.sameParent {
		sourceIndex = strictPositionIndex(members, "three.html")
		if sourceIndex >= 0 {
			members = strictPositionRemove(members, sourceIndex)
		}
	}
	if profile.replacement {
		if index := strictPositionIndex(members, profile.target); index >= 0 {
			members = strictPositionRemove(members, index)
		}
	}
	if profile.position == "" {
		if profile.sameParent {
			if appendSameParent {
				return append(members, profile.target)
			}
			if sourceIndex < 0 || sourceIndex > len(members) {
				return nil
			}
			return strictPositionInsert(members, sourceIndex, profile.target)
		}
		return append(members, profile.target)
	}
	insertAt := 0
	switch profile.position {
	case "first":
		insertAt = 0
	case "last":
		insertAt = len(members)
	case "before", "after":
		insertAt = strictPositionIndex(members, profile.reference)
		if insertAt < 0 {
			return nil
		}
		if profile.position == "after" {
			insertAt++
		}
	default:
		return nil
	}
	return strictPositionInsert(members, insertAt, profile.target)
}

func strictPositionMakeProfile(name, method, position string, replacement, sameParent bool) strictPositionProfile {
	profile := strictPositionProfile{name: name, method: method, position: position, replacement: replacement, sameParent: sameParent, target: "new.txt"}
	if replacement {
		profile.target = "four.html"
	}
	if method == "MKCOL" {
		profile.target = "newcol"
	}
	if position == "before" || position == "after" {
		profile.reference = "one.html"
	}
	profile.want = strictPositionOrder(profile, false)
	if sameParent && position == "" {
		profile.alternate = strictPositionOrder(profile, true)
	}
	return profile
}

func strictPositionProfiles() []strictPositionProfile {
	var profiles []strictPositionProfile
	for _, method := range []string{"PUT", "MKCOL", "COPY", "MOVE"} {
		for _, replacement := range []bool{false, true} {
			if method == "MKCOL" && replacement {
				continue
			}
			category := "new"
			if replacement {
				category = "replacement"
			}
			for _, position := range []string{"", "first", "last", "before", "after"} {
				positionName := position
				if positionName == "" {
					positionName = "default"
				}
				name := strings.ToLower(method) + "-" + category + "-" + positionName
				profiles = append(profiles, strictPositionMakeProfile(name, method, position, replacement, false))
			}
		}
	}
	profiles = append(profiles,
		strictPositionMakeProfile("same-parent-default", "MOVE", "", false, true),
		strictPositionMakeProfile("same-parent-after", "MOVE", "after", false, true),
	)
	return profiles
}

func strictPositionCreateCollection(ctx context.Context, t *harness.T, collection string) error {
	t.Fixtures.Track(collection)
	response, err := t.Fixtures.Request(ctx, "MKCOL", collection, nil, map[string]string{"Ordering-Type": "DAV:custom"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.5a ordered MKCOL "+collection, response)
	if response.Status == http.StatusCreated {
		return nil
	}
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return fmt.Errorf("19g.5a ordered collection fixture %s returned HTTP %d: %w", collection, response.Status, fixtures.ErrUnsupported)
	default:
		t.Errorf("19g.5a ordered MKCOL %s returned HTTP %d, want 201", collection, response.Status)
		return fmt.Errorf("19g.5a ordered MKCOL %s returned HTTP %d", collection, response.Status)
	}
}

func strictPositionOperationStatus(t *harness.T, profile strictPositionProfile, response *client.Response) error {
	label := "19g.5a " + profile.name + " " + profile.method + " operation"
	strictNoteStatus(t, label, response)
	valid := false
	if !profile.replacement {
		valid = response.Status == http.StatusCreated
	} else if profile.method == "PUT" {
		valid = response.Status == http.StatusOK || response.Status == http.StatusNoContent
	} else {
		valid = response.Status == http.StatusNoContent
	}
	if valid {
		return nil
	}
	t.Errorf("%s returned HTTP %d", label, response.Status)
	return fmt.Errorf("%s returned HTTP %d", label, response.Status)
}

func strictPositionGET(ctx context.Context, t *harness.T, path string, wantStatus int, wantBody []byte, label string) error {
	response, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != wantStatus {
		t.Errorf("%s returned HTTP %d, want %d", label, response.Status, wantStatus)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	if wantBody != nil && string(response.Body) != string(wantBody) {
		t.Errorf("%s returned different content", label)
		return fmt.Errorf("%s returned different content", label)
	}
	return nil
}

func strictPositionRunProfile(ctx context.Context, t *harness.T, profile strictPositionProfile) error {
	if len(profile.want) == 0 {
		return fmt.Errorf("19g.5a %s has an invalid expected order", profile.name)
	}
	collection := davCol(t, "strict-position-"+profile.name)
	if err := strictPositionCreateCollection(ctx, t, collection); err != nil {
		return err
	}
	initial := strictOrderInitialMembers()
	for _, segment := range initial {
		if err := putText(ctx, t, collection+"/"+segment, segment); err != nil {
			return err
		}
	}
	before, ordering, err := strictOrderingSnapshot(ctx, t, collection)
	if err != nil {
		return err
	}
	if ordering != "DAV:custom" {
		t.Errorf("19g.5a %s initial ordering-type = %q, want DAV:custom", profile.name, ordering)
		return fmt.Errorf("19g.5a %s initial ordering-type differs", profile.name)
	}
	if err := strictOrderExpectMembers(t, "19g.5a "+profile.name+" initial order", before, strictOrderPaths(collection, initial)); err != nil {
		return err
	}
	target := collection + "/" + profile.target
	targetBody := []byte("position-" + profile.name + "\n")
	sourceBody := []byte("position-source\n")
	source := target
	var requestBody []byte
	headers := map[string]string{}
	if profile.position != "" {
		headers["Position"] = profile.position
		if profile.reference != "" {
			headers["Position"] += " " + profile.reference
		}
	}
	if profile.method == "COPY" || profile.method == "MOVE" {
		if profile.sameParent {
			source = collection + "/three.html"
			sourceBody = []byte("three.html")
		} else {
			sourceCollection := davCol(t, "strict-position-"+profile.name+"-source")
			if err := t.Fixtures.MKCOL(ctx, sourceCollection); err != nil {
				return err
			}
			source = sourceCollection + "/source.txt"
			if err := putText(ctx, t, source, string(sourceBody)); err != nil {
				return err
			}
		}
		headers["Destination"] = t.Client.Root() + "/" + target
		headers["Overwrite"] = "T"
	} else if profile.method == "PUT" {
		requestBody = targetBody
		headers["Content-Type"] = "text/plain; charset=utf-8"
	}
	t.Fixtures.Track(target)
	response, err := t.Fixtures.Request(ctx, profile.method, source, requestBody, headers)
	if err != nil {
		return err
	}
	if err := strictPositionOperationStatus(t, profile, response); err != nil {
		return err
	}
	after, ordering, err := strictOrderingSnapshot(ctx, t, collection)
	if err != nil {
		return err
	}
	if ordering != "DAV:custom" {
		t.Errorf("19g.5a %s final ordering-type = %q, want unchanged DAV:custom", profile.name, ordering)
		return fmt.Errorf("19g.5a %s changed ordering semantics", profile.name)
	}
	want := strictOrderPaths(collection, profile.want)
	if profile.alternate != nil {
		alternate := strictOrderPaths(collection, profile.alternate)
		joined := strings.Join(after, "\x00")
		switch joined {
		case strings.Join(want, "\x00"):
			t.Notef("19g.5a %s same-parent MOVE chose preserve/rename", profile.name)
		case strings.Join(alternate, "\x00"):
			t.Notef("19g.5a %s same-parent MOVE chose remove/add (append)", profile.name)
		default:
			t.Errorf("19g.5a %s final order = %v, want preserve %v or remove/add %v", profile.name, after, want, alternate)
			return fmt.Errorf("19g.5a %s same-parent MOVE order differs", profile.name)
		}
	} else if err := strictOrderExpectMembers(t, "19g.5a "+profile.name+" final order", after, want); err != nil {
		return err
	}
	switch profile.method {
	case "PUT":
		return strictPositionGET(ctx, t, target, http.StatusOK, targetBody, "19g.5a "+profile.name+" PUT stored content")
	case "MKCOL":
		return strictPositionGET(ctx, t, target, http.StatusOK, nil, "19g.5a "+profile.name+" MKCOL stored collection")
	case "COPY", "MOVE":
		if err := strictPositionGET(ctx, t, target, http.StatusOK, sourceBody, "19g.5a "+profile.name+" destination content"); err != nil {
			return err
		}
		if profile.method == "COPY" {
			return strictPositionGET(ctx, t, source, http.StatusOK, sourceBody, "19g.5a "+profile.name+" COPY source preservation")
		}
		return strictPositionGET(ctx, t, source, http.StatusNotFound, nil, "19g.5a "+profile.name+" MOVE source removal")
	default:
		return fmt.Errorf("19g.5a %s has unsupported method %s", profile.name, profile.method)
	}
}

func strictPositionRun(ctx context.Context, t *harness.T) error {
	for _, profile := range strictPositionProfiles() {
		if err := strictPositionRunProfile(ctx, t, profile); err != nil {
			return fmt.Errorf("19g.5a profile %s: %w", profile.name, err)
		}
	}
	return nil
}

func registerStrictOrderingPosition(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-ordering-position",
		Cases: []harness.Case{
			{
				ID: "19g.5a-position-headers", Group: "strict-ordering-position", Kind: harness.Positive,
				Requires: []string{"ordered-collections"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasOrdered },
				SkipDetail: "ordered-collections is not advertised",
				Run:        strictPositionRun,
			},
		},
	})
}
