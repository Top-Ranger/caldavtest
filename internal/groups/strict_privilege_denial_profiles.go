package groups

import (
	"caldavtest/internal/dav"
)

type strictPrivilegeRequirement struct {
	resource  string
	privilege string
}

type strictPrivilegeProfile struct {
	name         string
	method       string
	path         string
	setup        string
	bodyKind     string
	destination  string
	requirements []strictPrivilegeRequirement
	violations   []strictPrivilegeRequirement
	tokens       []string
	optionsBody  string
	report       bool
}

func strictPrivilegeReq(resource, privilege string) strictPrivilegeRequirement {
	return strictPrivilegeRequirement{resource: resource, privilege: privilege}
}

var strictPrivilegeDenialProfiles = []strictPrivilegeProfile{
	{name: "get-read", method: "GET", path: "target", setup: "target-file", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read")}},
	{name: "head-read", method: "HEAD", path: "target", setup: "target-file", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read")}},
	{name: "options-read", method: "OPTIONS", path: "target", setup: "target-file", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read")}},
	{name: "put-existing-write-content", method: "PUT", path: "target", setup: "target-file", bodyKind: "put", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-content")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-content")}},
	{name: "put-new-bind", method: "PUT", path: "new", setup: "new-target", bodyKind: "put", destination: "new", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("root", "bind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("root", "bind")}},
	{name: "proppatch-write-properties", method: "PROPPATCH", path: "target", setup: "target-file", bodyKind: "color", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties")}},
	{name: "acl-write-acl", method: "ACL", path: "target", setup: "target-file", bodyKind: "acl", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-acl")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-acl")}},
	{name: "propfind-read", method: "PROPFIND", path: "target", setup: "target-file", bodyKind: "propfind-display", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read")}},
	{name: "propfind-read-acl", method: "PROPFIND", path: "target", setup: "target-file", bodyKind: "propfind-acl", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read"), strictPrivilegeReq("target", "read-acl")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read-acl")}},
	{name: "propfind-read-current-user-privilege-set", method: "PROPFIND", path: "target", setup: "target-file", bodyKind: "propfind-current", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read"), strictPrivilegeReq("target", "read-current-user-privilege-set")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "read-current-user-privilege-set")}},
	{name: "copy-existing-read", method: "COPY", path: "source", setup: "copy-existing", bodyKind: "copy", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source", "read"), strictPrivilegeReq("destination", "write-content"), strictPrivilegeReq("destination", "write-properties")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("source", "read")}},
	{name: "copy-existing-write-content", method: "COPY", path: "source", setup: "copy-existing", bodyKind: "copy", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source", "read"), strictPrivilegeReq("destination", "write-content"), strictPrivilegeReq("destination", "write-properties")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("destination", "write-content")}},
	{name: "copy-existing-write-properties", method: "COPY", path: "source", setup: "copy-existing", bodyKind: "copy", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source", "read"), strictPrivilegeReq("destination", "write-content"), strictPrivilegeReq("destination", "write-properties")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("destination", "write-properties")}},
	{name: "copy-new-read", method: "COPY", path: "source", setup: "copy-new", bodyKind: "copy", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source", "read"), strictPrivilegeReq("target-parent", "bind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("source", "read")}},
	{name: "copy-new-bind", method: "COPY", path: "source", setup: "copy-new", bodyKind: "copy", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source", "read"), strictPrivilegeReq("target-parent", "bind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target-parent", "bind")}},
	{name: "move-new-unbind", method: "MOVE", path: "source", setup: "move-new", bodyKind: "move", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source-parent", "unbind"), strictPrivilegeReq("target-parent", "bind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("source-parent", "unbind")}},
	{name: "move-new-bind", method: "MOVE", path: "source", setup: "move-new", bodyKind: "move", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source-parent", "unbind"), strictPrivilegeReq("target-parent", "bind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target-parent", "bind")}},
	{name: "move-existing-unbind-source", method: "MOVE", path: "source", setup: "move-existing", bodyKind: "move", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source-parent", "unbind"), strictPrivilegeReq("target-parent", "bind"), strictPrivilegeReq("target-parent", "unbind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("source-parent", "unbind")}},
	{name: "move-existing-bind", method: "MOVE", path: "source", setup: "move-existing", bodyKind: "move", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source-parent", "unbind"), strictPrivilegeReq("target-parent", "bind"), strictPrivilegeReq("target-parent", "unbind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target-parent", "bind")}},
	{name: "move-existing-unbind-target", method: "MOVE", path: "source", setup: "move-existing", bodyKind: "move", destination: "destination", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source-parent", "unbind"), strictPrivilegeReq("target-parent", "bind"), strictPrivilegeReq("target-parent", "unbind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target-parent", "unbind")}},
	{name: "delete-unbind", method: "DELETE", path: "source", setup: "delete", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("source-parent", "unbind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("source-parent", "unbind")}},
	{name: "lock-existing-write-content", method: "LOCK", path: "target", setup: "target-file", bodyKind: "lock", tokens: []string{"2"}, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-content")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-content")}},
	{name: "lock-new-bind", method: "LOCK", path: "new", setup: "new-target", bodyKind: "lock", destination: "new", tokens: []string{"2"}, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("root", "bind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("root", "bind")}},
	{name: "mkcol-bind", method: "MKCOL", path: "new", setup: "new-target", destination: "new", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("root", "bind")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("root", "bind")}},
	{name: "unlock-nonowner-unlock", method: "UNLOCK", path: "target", setup: "unlock", tokens: []string{"2"}, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "unlock")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "unlock")}},
	{name: "checkout-write-properties", method: "CHECKOUT", path: "target", setup: "checkout", tokens: []string{"version-control", "checkout-in-place", "version-history"}, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties")}},
	{name: "checkin-write-properties", method: "CHECKIN", path: "target", setup: "checkin", tokens: []string{"version-control", "checkout-in-place", "version-history"}, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties")}},
	{name: "report-target-read", method: "REPORT", path: "root", setup: "report", bodyKind: "report", report: true, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("root", "read"), strictPrivilegeReq("referenced", "read"), strictPrivilegeReq("other", "read")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("root", "read")}},
	{name: "report-referenced-read", method: "REPORT", path: "root", setup: "report", bodyKind: "report", report: true, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("root", "read"), strictPrivilegeReq("referenced", "read"), strictPrivilegeReq("other", "read")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("referenced", "read")}},
	{name: "report-multiple-read", method: "REPORT", path: "root", setup: "report", bodyKind: "report", report: true, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("root", "read"), strictPrivilegeReq("referenced", "read"), strictPrivilegeReq("other", "read")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("referenced", "read"), strictPrivilegeReq("other", "read")}},
	{name: "version-control-write-properties", method: "VERSION-CONTROL", path: "target", setup: "target-file", tokens: []string{"version-control"}, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties")}},
	{name: "merge-write-content", method: "MERGE", path: "target", setup: "merge", bodyKind: "merge", tokens: []string{"version-control", "checkout-in-place", "version-history", "merge"}, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-content")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-content")}},
	{name: "mkworkspace-write-content", method: "MKWORKSPACE", path: "new", setup: "new-target", destination: "new", tokens: []string{"workspace"}, optionsBody: "workspace", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("root", "write-content")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("root", "write-content")}},
	{name: "baseline-control-write-properties", method: "BASELINE-CONTROL", path: "target", setup: "target-collection", tokens: []string{"baseline"}, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties"), strictPrivilegeReq("target", "write-content")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties")}},
	{name: "baseline-control-write-content", method: "BASELINE-CONTROL", path: "target", setup: "target-collection", tokens: []string{"baseline"}, requirements: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-properties"), strictPrivilegeReq("target", "write-content")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("target", "write-content")}},
	{name: "mkactivity-write-content", method: "MKACTIVITY", path: "new", setup: "new-target", destination: "new", tokens: []string{"activity"}, optionsBody: "activity", requirements: []strictPrivilegeRequirement{strictPrivilegeReq("root", "write-content")}, violations: []strictPrivilegeRequirement{strictPrivilegeReq("root", "write-content")}},
}

func strictPrivilegeRequestBody(profile strictPrivilegeProfile, fixture *strictPrivilegeFixture) []byte {
	switch profile.bodyKind {
	case "put":
		return []byte("attack-" + profile.name)
	case "color":
		return dav.PropPatchSetBody(`<X:color xmlns:X="` + testNamespace + `">attack-` + profile.name + `</X:color>`)
	case "acl":
		return []byte(`<?xml version="1.0" encoding="utf-8"?><D:acl xmlns:D="DAV:"/>`)
	case "propfind-display":
		return dav.PropfindBody(false, "<D:displayname/>")
	case "propfind-acl":
		return dav.PropfindBody(false, "<D:acl/>")
	case "propfind-current":
		return dav.PropfindBody(false, "<D:current-user-privilege-set/>")
	case "report":
		return []byte(`<?xml version="1.0" encoding="utf-8"?><D:expand-property xmlns:D="DAV:"><D:property name="report-link" namespace="` + testNamespace + `"><D:property name="resourcetype"/></D:property></D:expand-property>`)
	case "merge":
		return []byte(`<?xml version="1.0" encoding="utf-8"?><D:merge xmlns:D="DAV:"><D:source><D:href>` + xmlEsc(fixture.versionSource) + `</D:href></D:source><D:no-auto-merge/></D:merge>`)
	case "lock":
		return strictClass2LockBody("exclusive", "")
	}
	return nil
}
