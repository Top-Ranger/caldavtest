package groups

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

type strictResourceSharingMutationInput struct {
	href   string
	access string
}

func strictResourceSharingMutationPath(path string) bool {
	return strings.Contains(path, "strict-resource-sharing-mutation")
}

func (f *strictResourceSharingEnforcementFake) mutationReset(path string) {
	if f.mutationStatuses == nil {
		f.mutationStatuses = map[string]map[string]string{}
	}
	if f.mutationAccess == nil {
		f.mutationAccess = map[string]map[string]string{}
	}
	if f.mutationOrder == nil {
		f.mutationOrder = map[string][]string{}
	}
	f.mutationStatuses[path] = map[string]string{}
	f.mutationAccess[path] = map[string]string{}
	f.mutationOrder[path] = nil
}

func (f *strictResourceSharingEnforcementFake) mutationSet(path, href, status, access string) {
	if f.mutationStatuses[path] == nil {
		f.mutationReset(path)
	}
	if _, exists := f.mutationStatuses[path][href]; !exists {
		f.mutationOrder[path] = append(f.mutationOrder[path], href)
	}
	f.mutationStatuses[path][href] = status
	f.mutationAccess[path][href] = access
}

func (f *strictResourceSharingEnforcementFake) mutationRemove(path, href string) {
	delete(f.mutationStatuses[path], href)
	delete(f.mutationAccess[path], href)
	order := f.mutationOrder[path][:0]
	for _, candidate := range f.mutationOrder[path] {
		if candidate != href {
			order = append(order, candidate)
		}
	}
	f.mutationOrder[path] = order
}

func (f *strictResourceSharingEnforcementFake) mutationInitialStatus(href string) string {
	if f.fault == "mutation-instant" {
		return "invite-accepted"
	}
	if f.fault == "mutation-per-sharee-status" && href == strictResourceSharingEnforcementUserPath("charlie") {
		return "invite-accepted"
	}
	return "invite-noresponse"
}

func (f *strictResourceSharingEnforcementFake) mutationToggleStatus(path, href string) {
	status := f.mutationStatuses[path][href]
	if status == "invite-noresponse" {
		f.mutationStatuses[path][href] = "invite-accepted"
	} else {
		f.mutationStatuses[path][href] = "invite-noresponse"
	}
}

func (f *strictResourceSharingEnforcementFake) mutationRender(path string) {
	var invite strings.Builder
	invite.WriteString(`<D:invite xmlns:D="DAV:">`)
	for _, href := range f.mutationOrder[path] {
		invite.WriteString(`<D:sharee><D:href>` + xmlEsc(href) + `</D:href>`)
		invite.WriteString(`<D:` + f.mutationStatuses[path][href] + `/>`)
		invite.WriteString(`<D:share-access><D:` + f.mutationAccess[path][href] + `/></D:share-access>`)
		invite.WriteString(`<D:prop><D:displayname>` + xmlEsc(f.fixtureToken) + `</D:displayname></D:prop>`)
		invite.WriteString(`<D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment></D:sharee>`)
	}
	invite.WriteString(`</D:invite>`)
	f.invites[path] = invite.String()
}

func (f *strictResourceSharingEnforcementFake) mutationInviteProperty(path string) (string, int) {
	if f.mutationStage == 0 {
		switch f.fault {
		case "initial-invite-nonempty":
			return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/charlie/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`, http.StatusOK
		case "invite-omitted":
			return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound
		}
	}
	if invite := f.invites[path]; invite != "" {
		return invite, http.StatusOK
	}
	if f.fault == "invite-omitted" && (f.mutationStage == 0 || f.mutationStage == 3) {
		return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound
	}
	return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK
}

func (f *strictResourceSharingEnforcementFake) mutationAccessProperty(path string) (string, int) {
	if access := f.shareAccess[path]; access != "" {
		return access, http.StatusOK
	}
	if f.mutationStage == 0 {
		switch f.fault {
		case "explicit-not-shared":
			return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`, http.StatusOK
		case "initial-access-shared-owner":
			return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
		}
		return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound
	}
	if f.mutationStage == 3 {
		if f.fault == "explicit-not-shared" {
			return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`, http.StatusOK
		}
		return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound
	}
	return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
}

func strictResourceSharingMutationInputs(root *strictXMLNode) []strictResourceSharingMutationInput {
	inputs := []strictResourceSharingMutationInput{}
	for _, sharee := range strictXMLChildren(root, davNamespace, "sharee") {
		hrefs := strictXMLChildren(sharee, davNamespace, "href")
		accessNode := strictXMLFirst(sharee, davNamespace, "share-access")
		if len(hrefs) != 1 || accessNode == nil || len(accessNode.Children) != 1 {
			return nil
		}
		inputs = append(inputs, strictResourceSharingMutationInput{href: strings.TrimSpace(strictXMLText(hrefs[0])), access: accessNode.Children[0].Name.Local})
	}
	return inputs
}

func (f *strictResourceSharingEnforcementFake) mutationNotification(path, href string, stage int) {
	user := "bob"
	if href == strictResourceSharingEnforcementUserPath("charlie") {
		user = "charlie"
	}
	collection := "/notifications/" + user
	resource := fmt.Sprintf("%s/%s-%d-%s.xml", collection, f.fixtureToken, stage, user)
	f.notificationsByUser[collection][resource] = strictResourceSharingEnforcementNotification{
		body:     `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-04-04T00:00:00Z</D:dtstamp><D:share-invite-notification><D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment><D:sharer-resource-uri><D:href>` + xmlEsc(path) + `</D:href></D:sharer-resource-uri></D:share-invite-notification></D:notification>`,
		property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-invite-notification/></CS:notificationtype>`,
	}
}

func (f *strictResourceSharingEnforcementFake) mutationMount(path, href string, stage int) {
	user := "bob"
	if href == strictResourceSharingEnforcementUserPath("charlie") {
		user = "charlie"
	}
	mount := fmt.Sprintf("/calendars/%s/%s-%d-mount", user, f.fixtureToken, stage)
	f.calendars[mount] = user
	f.acls[mount] = strictResourceSharingEnforcementACL(user)
	f.shareAccess[mount] = `<D:share-access xmlns:D="DAV:"><D:read-write/></D:share-access>`
	f.shareResourceURI[mount] = `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(path) + `</D:href></D:share-resource-uri>`
}

func (f *strictResourceSharingEnforcementFake) mutationGenerate(path string, stage int) {
	second := strictResourceSharingEnforcementUserPath("bob")
	third := strictResourceSharingEnforcementUserPath("charlie")
	for _, href := range []string{second, third} {
		notify := f.fault != "mutation-instant" && (f.fault != "mutation-per-sharee-status" || href == second)
		if notify {
			f.mutationNotification(path, href, stage)
		}
		instant := f.fault == "mutation-instant" || f.fault == "mutation-per-sharee-status" && href == third
		if instant && (stage == 0 || stage == 3) {
			f.mutationMount(path, href, stage)
		}
	}
}

func (f *strictResourceSharingEnforcementFake) serveMutationPost(w http.ResponseWriter, path string, body []byte) {
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "share-resource" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	inputs := strictResourceSharingMutationInputs(root)
	operations := []struct {
		name   string
		access [2]string
	}{
		{name: "addition", access: [2]string{"read", "read-write"}},
		{name: "modification", access: [2]string{"read-write", "read"}},
		{name: "removal", access: [2]string{"no-access", "no-access"}},
		{name: "readdition", access: [2]string{"read", "read-write"}},
		{name: "mixed", access: [2]string{"read-write", "no-access"}},
	}
	if f.mutationStage < 0 || f.mutationStage >= len(operations) || len(inputs) != 2 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	stage := f.mutationStage
	operation := operations[stage]
	for index, input := range inputs {
		expectedHref := strictResourceSharingEnforcementUserPath([]string{"bob", "charlie"}[index])
		if input.href != expectedHref || input.access != operation.access[index] {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	comment := strictXMLDescendant(root, davNamespace, "comment")
	f.fixtureToken = strictXMLText(comment)
	second := strictResourceSharingEnforcementUserPath("bob")
	third := strictResourceSharingEnforcementUserPath("charlie")
	switch stage {
	case 0:
		f.mutationReset(path)
		secondHref := second
		if f.fault == "mutation-addition-wrong-identity" {
			secondHref = strictResourceSharingEnforcementUserPath("alice")
		}
		secondAccess := inputs[0].access
		if f.fault == "mutation-addition-wrong-access" {
			secondAccess = "read-write"
		}
		secondStatus := f.mutationInitialStatus(secondHref)
		if f.fault == "mutation-addition-invalid-status" {
			secondStatus = "invite-declined"
		}
		f.mutationSet(path, secondHref, secondStatus, secondAccess)
		if f.fault == "mutation-addition-duplicate" {
			f.mutationOrder[path] = append(f.mutationOrder[path], secondHref)
		}
		if f.fault != "mutation-addition-missing" {
			f.mutationSet(path, third, f.mutationInitialStatus(third), inputs[1].access)
		}
		f.mutationRender(path)
		if f.fault == "mutation-addition-malformed" {
			f.invites[path] = strings.Replace(f.invites[path], `<D:invite-noresponse/>`, `<D:invite-noresponse/><D:invite-accepted/>`, 1)
		}
		if f.fault == "mutation-object-change" {
			for candidate, content := range f.objects {
				if strings.HasPrefix(candidate, path+"/") {
					f.objects[candidate] = bytes.Replace(content, []byte("Resource sharing mutation"), []byte("Changed by sharing mutation"), 1)
				}
			}
		}
	case 1:
		f.mutationSet(path, second, f.mutationStatuses[path][second], inputs[0].access)
		f.mutationSet(path, third, f.mutationStatuses[path][third], inputs[1].access)
		switch f.fault {
		case "mutation-modification-status":
			f.mutationToggleStatus(path, second)
		case "mutation-modification-wrong-access":
			f.mutationAccess[path][second] = "read"
		case "mutation-modification-missing":
			f.mutationRemove(path, third)
		}
		f.mutationRender(path)
	case 2:
		if f.fault == "mutation-removal-residual" {
			f.mutationRemove(path, third)
		} else {
			f.mutationReset(path)
		}
		f.mutationRender(path)
	case 3:
		f.mutationReset(path)
		secondStatus := f.mutationInitialStatus(second)
		if f.fault == "mutation-readdition-invalid-status" {
			secondStatus = "invite-declined"
		}
		f.mutationSet(path, second, secondStatus, inputs[0].access)
		f.mutationSet(path, third, f.mutationInitialStatus(third), inputs[1].access)
		f.mutationRender(path)
	case 4:
		f.mutationSet(path, second, f.mutationStatuses[path][second], inputs[0].access)
		if f.fault != "mutation-mixed-residual" {
			f.mutationRemove(path, third)
		}
		switch f.fault {
		case "mutation-mixed-status":
			f.mutationToggleStatus(path, second)
		case "mutation-mixed-wrong-access":
			f.mutationAccess[path][second] = "read"
		}
		f.mutationRender(path)
	}
	f.mutationGenerate(path, stage)
	f.mutationStage++
	f.postSeen = true
	if f.fault == "mutation-addition-status" && stage == 0 || f.fault == "mutation-removal-status" && stage == 2 {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
