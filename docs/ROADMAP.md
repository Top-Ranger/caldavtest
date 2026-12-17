# CalDAV / CardDAV Test Roadmap

Black-box test plan for CalDAV/CardDAV servers. All tests are driven by the features
the server **advertises**:

- `OPTIONS` on the root and on collections → `DAV` header tokens
  (`calendar-access`, `addressbook`, `acl`, `version-control`, `checkout`, `checkin`,
  `unlock`, `calendar-proxy`, `sync-collection`, …), `Allow` header, `Accept-Post`.
- `PROPFIND` on the current-user principal → `current-user-principal`,
  `calendar-home-set`, `addressbook-home-set`, `schedule-inbox-URL`,
  `schedule-outbox-URL`, `principal-collection-set`,
  `supported-principal-collection-set`, `acl-restrictions`.
- `PROPFIND` on collections → `resourcetype` (calendar / addressbook / inbox / outbox),
  `supported-calendar-component-set`, `supported-calendar-data`,
  `supported-address-data`, `max-resource-size`, `min-date-time`, `max-date-time`,
  `calendar-timezone`, `sync-token` support.

A test group **runs only if its feature is advertised**; otherwise it is reported as
`SKIP (not advertised)`. Every group contains positive (P) and negative (N) cases.
"Expected" status codes refer to RFC 4918/4791/6352 unless noted.

Legend: **P** = positive test, **N** = negative test.

---

## 0. Discovery & bootstrap (always runs)

| # | Type | Test | Expected |
|---|------|------|----------|
---

## 1. Core WebDAV (RFC 4918) — runs when server is a WebDAV server (always)

| # | Type | Test | Expected |
|---|------|------|----------|

## 2. Locking (RFC 4918 §6.3–6.6) — runs if `LOCK` in `Allow`

| # | Type | Test | Expected |
|---|------|------|----------|

## 3. ACL (RFC 3744) — runs if `acl` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|

## 4. DeltaV versioning (RFC 3253) — runs if `version-control`/`checkout`/`checkin` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|

## 5. CalDAV core (RFC 4791) — runs if `calendar-access` in `DAV` and `calendar-home-set` found

### 5a. Calendar collection discovery & creation
| # | Type | Test | Expected |
|---|------|------|----------|

### 5b. CalDAV REPORTs
| # | Type | Test | Expected |
|---|------|------|----------|

### 5c. Calendar object lifecycle
| # | Type | Test | Expected |
|---|------|------|----------|

### 5d. Collations and text-match (RFC 4791 §7.5, RFC 4790, RFC 5051)
| # | Type | Test | Expected |
|---|------|------|----------|
### 5e. Partial calendar-data (RFC 4791 §9.6)
| # | Type | Test | Expected |
|---|------|------|----------|
### 5f. Free-busy aggregation (RFC 4791 §7.10)
Per RFC 4791 §7.10 only opaque VEVENTs and VFREEBUSY components are considered, and the `FBTYPE` value SHOULD be derived from the TRANSP/STATUS table (`STATUS:CANCELLED` → FREE, `STATUS:TENTATIVE` → BUSY-TENTATIVE).

| # | Type | Test | Expected |
|---|------|------|----------|
## 6. CalDAV scheduling (RFC 6638) — runs if `schedule-inbox-URL`/`schedule-outbox-URL` advertised

| # | Type | Test | Expected |
|---|------|------|----------|

### 6a. Schedule-Tag (RFC 6638)
| # | Type | Test | Expected |
|---|------|------|----------|
## 7. Calendar Proxy (Apple extension, draft-level) — runs if `calendar-proxy` in `DAV`

Not defined by RFC 6638 (scheduling). Pinned by Apple's frozen
[caldav-proxy.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-proxy.txt)
(November 2012, `CS:` namespace) and implemented by two independent server
families — Apple CalendarServer and sabre/dav ≥ 1.4 (hence Nextcloud,
ownCloud, Baikal) — so it is stable and widespread enough to assert at draft
level. Delegate cases need a second account (`-user2`/`-pass2`); without one
they report `SKIP`.

| # | Type | Test | Expected |
|---|------|------|----------|
| 7.1 | P | `PROPFIND` own principal → `resourcetype` contains both `DAV:principal` and `DAV:collection` (draft §5.2: principal must be a collection) | 207 + both |
| 7.2 | P | `PROPFIND` own principal, Depth:1 → two child principals whose `resourcetype` is `DAV:principal` + `CS:calendar-proxy-read` / `CS:calendar-proxy-write` (§5.2) | 207 + both resourcetypes |
| 7.3 | P | `PROPFIND` own principal requesting `CS:calendar-proxy-read-for` / `-write-for` → 207 with a well-formed href list (200) or a 404 propstat when the principal is not a proxy — §5.3 mandates the property only on principals that are proxies (the MUST case is 7.5) | 207 + 200/404 propstat |
| 7.4 | P | owner `PROPPATCH`es `DAV:group-member-set` on own `calendar-proxy-write` child, adding user2; `group-member-set` then lists user2 (§5.2) (needs user2) | 2xx + 207, href present |
| 7.5 | P | on user2's principal: `DAV:group-membership` contains the owner's `calendar-proxy-write` URI, and `CS:calendar-proxy-write-for` lists the owner (§5.2/§5.3) (needs user2) | 207 + both hrefs |
| 7.6 | P | proxy-write delegate (user2) `PUT`s an event into the owner's calendar and reads it back (`DAV:write` granted, §5.4) (needs user2) | 201 + 207 |
| 7.7 | P | add user2 to own `calendar-proxy-read`; delegate can `GET`/`PROPFIND` the owner's calendar objects (`DAV:read` granted, §5.4) (needs user2) | 200/207 |
| 7.8 | P | proxy-write delegate's `current-user-privilege-set` on the owner's schedule outbox includes `CALDAV:schedule` (§5.4) (needs user2 + scheduling) | 207 + schedule privilege |
| 7.9 | N | proxy-read-only delegate's `PUT` into the owner's calendar is refused (`DAV:write` only for read-write proxies, §5.4) (needs user2) | 403 |
| 7.10 | N | principal in no proxy group is refused `PROPFIND`/`GET` on the owner's calendar (all-or-nothing, §5.4) (needs user2) | 403 |
| 7.11 | N | after removing user2 from the proxy group, delegate access is revoked (needs user2) | 403 |
| 7.12 | N | `PROPPATCH` of another user's proxy-principal `DAV:group-member-set` by a non-owner is refused (needs user2) | 403 |
| 7.13 | N | direct `PROPPATCH` of the protected `CS:calendar-proxy-write-for` property is refused (§5.3: MUST be protected) | 403 |
| 7.14 | N | `PROPPATCH` setting `DAV:group-member-set` with a non-principal href on own proxy principal is refused | 400/409 |
| 7.15 | P | `OPTIONS` on a calendar collection → `DAV` header contains `calendar-proxy` (§5.1: token on any resource supporting the feature) | 200 + token |
| 7.16 | N | `PROPFIND` allprop on own principal does not return `CS:calendar-proxy-read-for` / `-write-for` (§5.3: SHOULD NOT appear in allprop) | 207, properties absent |

## 8. CardDAV (RFC 6352) — runs if `addressbook` in `DAV` and `addressbook-home-set` found

### 8a. Address book discovery & creation
| # | Type | Test | Expected |
|---|------|------|----------|

### 8b. CardDAV REPORTs
| # | Type | Test | Expected |
|---|------|------|----------|

### 8c. Address book object lifecycle
| # | Type | Test | Expected |
|---|------|------|----------|

### 8d. CardDAV collations (RFC 6352 §8.3, RFC 4790)
| # | Type | Test | Expected |
|---|------|------|----------|
## 9. Collection synchronization (RFC 6578) — runs if `sync-collection` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|

## 10. iCalendar / vCard payload validation (RFC 5545 / RFC 6350 / RFC 6764)

| # | Type | Test | Expected |
|---|------|------|----------|

## 11. Cross-feature / robustness

| # | Type | Test | Expected |
|---|------|------|----------|

---

## 12. Optional WebDAV extensions — each runs only if advertised in `DAV` / `Allow`

| # | Type | Test | Expected |
|---|------|------|----------|

---

## 13. WebDAV SEARCH / DASL (RFC 5323) — runs if a DASL grammar token (e.g. `DAV:basicsearch`) appears in the `DASL` header

| # | Type | Test | Expected |
|---|------|------|----------|

### 13a. Apple principal property search — runs if `calendarserver-principal-property-search` in `DAV`

The base `principal-property-search` REPORT is RFC 3744; the
`calendarserver-principal-property-search` DAV token and the
`CS:email-address-set` property are Apple's extension. Advertised by Apple
CalendarServer and by sabre/dav ≥ 1.7.2 (2012; visible in real Nextcloud
`DAV` headers), so stable and widespread enough to assert at draft level.

| # | Type | Test | Expected |
|---|------|------|----------|
| 13a.1 | P | `PROPFIND` own principal → `CS:email-address-set` present with ≥1 `mailto:` href | 207 |
| 13a.2 | P | `principal-property-search` REPORT matching own `CS:email-address-set` → own principal href in the response | 207 + href |
| 13a.3 | P | `principal-property-search` REPORT matching `DAV:displayname` → own principal href in the response | 207 + href |
| 13a.4 | N | `principal-property-search` REPORT with a malformed body (no valid DASL `where` clause) → rejected | 400 |
| 13a.5 | N | search for an unknown email → 207 with an empty result set (not an error) | 207, empty |
| 13a.6 | P | `principal-search-property-set` REPORT on the principals collection → 207 listing at least one searchable property (RFC 3744) | 207 + property list |

## 14. iTIP scheduling payload conformance (RFC 5546) — runs with section 6 (scheduling advertised)

| # | Type | Test | Expected |
|---|------|------|----------|

## 15. Content-negotiation data formats — run only if the server accepts the format (probe via `Accept` / `supported-calendar-data` / `supported-address-data`)

| # | Type | Test | Expected |
|---|------|------|----------|

## 16. HTTP-level RFC behaviors (always runs)

| # | Type | Test | Expected |
|---|------|------|----------|

---

## 17. Operational & practical HTTP surface (beyond the RFCs — each runs only if detected)

These are not CalDAV/CardDAV conformance items, but they are part of operating a
real server and are common failure points. Detection is heuristic; anything not
detected is `SKIP`.

### 17a. Web UI over HTTP — runs if `GET /` (unauthenticated) returns `text/html`
| # | Type | Test | Expected |
|---|------|------|----------|

### 17b. Transport, sessions & edge behavior — always probed, cheap
| # | Type | Test | Expected |
|---|------|------|----------|

---

## 18. Sharing (draft-level, not RFCs) — runs if `calendarserver-sharing` or `resource-sharing` in `DAV`

Despite the RFC-only focus, these flows are pinned by two specifications frozen
for a decade or more and implemented by shipping clients (Apple Calendar): the
Apple "CalDAV Sharing and Publishing" notes (September 2012,
`http://calendarserver.org/ns/` namespace) and `draft-pot-webdav-resource-sharing-04`
(2016, `DAV:` namespace). Cases here assert only that draft-defined surface;
server-specific extras (public links, per-object permissions, admin access
levels) are out of scope. Sharee-side cases need a second account
(`-user2`/`-pass2`); without one they report `SKIP`.

### 18a. CalendarServer sharing (`calendarserver-sharing`) — CS: namespace
| # | Type | Test | Expected |
|---|------|------|----------|
### 18b. WebDAV resource sharing (`resource-sharing`) — DAV: namespace
| # | Type | Test | Expected |
|---|------|------|----------|
---

## Coverage review note

Sharing is covered at draft level only: section 18 asserts the frozen,
draft-defined surface (Apple CalendarServer sharing, September 2012, and
`draft-pot-webdav-resource-sharing-04`, 2016 — both unchanged for a decade
and implemented by shipping clients). Everything beyond those drafts — public
links, per-object permissions, administrator access levels — remains out of
scope.

Calendar proxy (section 7) and Apple principal property search (13a) are also
covered at draft level: both are pinned by frozen published documents (Apple's
`caldav-proxy.txt`, November 2012, and RFC 3744 + the
`calendarserver-principal-property-search` token) and implemented by two
independent server families (Apple CalendarServer and sabre/dav), so they are
stable and widespread enough to assert despite not being RFCs. Apple's
private-events (`calendarserver-private-events`) and private-comments
(`X-CALENDARSERVER-PRIVATE-COMMENT`) extensions stay excluded: they are
Apple CalendarServer only, not implemented by the sabre/dav family. Anything
not pinned by a stable document stays untested; a green run means "no RFC
violations and no violations of the frozen draft-level surface", not
"everything works".

WebDAV-Push is likewise excluded for now: it currently exists only as
`draft-bitfire-webdav-push` (the `webdav-push` DAV token), not as an RFC.
Once the draft is published as an RFC, add a section covering subscription
management (SUBSCRIBE/UNSUBSCRIBE), push notifications with the VAPID key,
and the `push-register`/`push` REPORT/property semantics.

---

## Implementation plan (Go)

Matches the actual layout (see `docs/ARCHITECTURE.md`):

1. **`internal/client`** — minimal WebDAV client: all methods incl. PATCH/ACL/LOCK, auth (Basic/Digest via `-auth`, bearer), cookie jar, TLS flags, per-request `NoRedirect`/`NoAuth`.
2. **`internal/discovery`** — feature detection from `DAV` header, well-known, principal PROPFIND, home sets; produces the `Features` struct gating test groups.
3. **`internal/dav`** — typed multistatus parsing (XXE-hardened), request builders for PROPFIND/REPORT/MKCALENDAR/LOCK/etc.
4. **`internal/ical`, `internal/vcard`** — payload builders/validators for RFC 5545/6350/6764 fixtures.
5. **`internal/harness`** — test runner: group gating (`Requires`/`RequiresFunc`), P/N kinds, per-case fixtures with verified teardown, assertion helpers.
6. **`internal/fixtures`** + **`internal/testdata`** — namespaced fixture lifecycle, path guard, embedded golden payloads.
7. **`internal/report`** — console/junit/json reporters, sanitized log file, loopback web UI, CLI progress bar.
8. **`cmd/caldavtest`** — CLI entrypoint with flags/env config.
9. **`internal/groups`** — one file per roadmap section above, registered via `groups.Register(runner)`.
