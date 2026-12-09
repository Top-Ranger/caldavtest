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
| 0.1 | P | `OPTIONS /` returns `DAV`, `Allow`, and `Public`/`MS-Author-Via` headers; `DAV` tokens are well-formed | 200, valid headers |
| 0.2 | N | `OPTIONS` on a non-existent path | 404 |
| 0.3 | P | `PROPFIND Depth: 0` on current-user-principal resolves via `current-user-principal` from an unauthenticated/`.well-known` or authenticated root | 207 with `href` |
| 0.4 | P | Discover `calendar-home-set` and `addressbook-home-set` (may be empty href lists if server has none — then CalDAV/CardDAV groups skip) | 207 |
| 0.5 | N | `PROPFIND` with `Depth: infinity` | 400/403 (RFC 4918 §9.1 forbids Depth: infinity on PROPFIND) |
| 0.6 | N | `PROPFIND` with invalid XML body | 400 |
| 0.7 | N | `PROPFIND` with unknown/invalid `Depth` header value | 400 |
| 0.8 | P | Unauthenticated request to a protected resource → 401 with `WWW-Authenticate` | 401 |
| 0.9 | N | Wrong password → 401; malformed `Authorization` header → 401 | 401 |
| 0.10 | P | `DAV` header advertises compliance classes (`1`, `2`, and `3` for locking; `calendar-access`/`addressbook` when applicable) and each token is spec-valid | 200, classes present |
| 0.11 | P | `OPTIONS` on a calendar / addressbook collection still returns its feature token (`calendar-access` / `addressbook`) in `DAV` | 200 |
| 0.12 | P | `PROPFIND` with `allprop` (incl. `DAV:include` of `resourcetype`) returns all properties | 207 |
| 0.13 | N | `PROPFIND` body containing both `allprop` and `prop` | 400 (RFC 4918 §9.1) |
| 0.14 | N | `PROPFIND` with `propname` plus `allprop` | 400 |
| 0.15 | P | `OPTIONS *` (asterisk-form, RFC 9110 §9.3.6 / RFC 4918 §9.1) returns server-wide capabilities, same `DAV`/`Allow` shape as `OPTIONS /` | 200 |
| 0.16 | P | `PROPFIND` with empty body is treated as `allprop` (RFC 4918 §9.1) | 207 |

---

## 1. Core WebDAV (RFC 4918) — runs when server is a WebDAV server (always)

| # | Type | Test | Expected |
|---|------|------|----------|
| 1.1 | P | `PROPFIND Depth:1` on a collection lists children with `resourcetype`, `getcontentlength`, `getlastmodified` | 207 multistatus |
| 1.2 | P | `PROPFIND` with `prop` body requesting dead+live properties; unknown property → 404 propstat inside 207 | 207 |
| 1.3 | P | `PROPPATCH` set then get a dead property; remove it | 207, property round-trips |
| 1.4 | N | `PROPPATCH` on a protected property (e.g. `getcontentlength`) | 403/409 propstat |
| 1.5 | N | `PROPPATCH` with malformed XML / empty body | 400 |
| 1.6 | P | `MKCOL` creates collection; `PROPFIND` shows `collection` resourcetype | 201 |
| 1.7 | N | `MKCOL` on existing collection | 405 |
| 1.8 | N | `MKCOL` with request body on server without extended MKCOL (RFC 5689) | 415 |
| 1.9 | P | Extended `MKCOL` with body (if RFC 5689 advertised via successful response) sets properties | 201 |
| 1.10 | N | `MKCOL` under a non-collection parent | 409 |
| 1.11 | P | `PUT` creates resource; `GET` returns identical bytes and correct `Content-Type`/`ETag` | 201 then 200 |
| 1.12 | P | `PUT` overwriting existing resource | 204 (or 200) |
| 1.13 | N | `PUT` to a path whose parent collection does not exist | 409 |
| 1.14 | N | `PUT` with `Content-Length` mismatch / truncated body | 400 |
| 1.15 | P | `GET` with `Range` header | 206 with correct `Content-Range` |
| 1.16 | N | `GET` with unsatisfiable `Range` | 416 |
| 1.17 | P | `COPY` resource → destination; verify content and properties | 201 |
| 1.18 | P | `COPY` collection with `Depth: infinity` | 201, full tree copied |
| 1.19 | N | `COPY` with `Depth: 0` on collection copies only the collection, not children | 201, no children |
| 1.20 | N | `COPY`/`MOVE` onto existing resource without `Overwrite: T` | 412 |
| 1.21 | P | `COPY`/`MOVE` with `Overwrite: T` replaces destination | 204 |
| 1.22 | N | `COPY`/`MOVE` to a destination in a different collection that doesn't exist | 409 |
| 1.23 | N | `COPY` with `Overwrite: F` and existing destination | 412 |
| 1.24 | P | `MOVE` resource → destination; source gone (404 on GET) | 201 |
| 1.25 | N | `MOVE` collection into its own child (loop) | 403/409 |
| 1.26 | P | `DELETE` resource → 204; subsequent GET → 404 | 204/404 |
| 1.27 | P | `DELETE` collection with `Depth: infinity` removes tree | 204 |
| 1.28 | N | `DELETE` on non-existent resource | 404 |
| 1.29 | N | `DELETE` on a locked resource without lock token | 423 |
| 1.30 | P | Conditional requests (RFC 7232): `GET` with `If-None-Match` matching ETag | 304 |
| 1.31 | P | `PUT` with `If-None-Match: *` on existing resource | 412 |
| 1.32 | P | `PUT` with `If-Match` matching ETag succeeds; stale ETag | 204 vs 412 |
| 1.33 | N | `If-Match: *` on non-existent resource | 412 |
| 1.34 | P | `Prefer: return=minimal` on PUT → 201/204 with empty body; `return=representation` → body present (RFC 7240) | per Prefer |
| 1.35 | N | Unknown method (e.g. `FOOBAR`) → 405 with `Allow` | 405 |
| 1.36 | N | `POST` to a resource that doesn't accept POST (no `Accept-Post`) | 405 |
| 1.37 | P | `PUT` then `PROPFIND` shows correct live properties: `getcontenttype`, `getcontentlength`, `getcontentlanguage`, `getetag`, `displayname`, `source` | 207 with matching values |
| 1.38 | P | `GET` with `If-Modified-Since` newer than `getlastmodified` → 304; older → 200 | 304/200 (RFC 7232) |
| 1.39 | N | `PUT` with `If-Unmodified-Since` older than last modification → 412 | 412 |
| 1.40 | P | `PROPFIND` for `supportedlock` (exclusive/shared write) and `lockdiscovery` on a locked resource | 207 |
| 1.41 | N | `LOCK` cycle that would deadlock (lock A while holding lock needed by another request on B, then request B holding A) | 403/507 (RFC 4918 §6.6) |
| 1.42 | P | `GET` on a collection returns 200 (listing) or 403/405 — server-defined, must be consistent and not an error | 200/403/405 |
| 1.43 | N | `PUT` exceeding server storage quota → 507 Insufficient Storage | 507 |
| 1.44 | P | `HEAD` on a resource returns headers identical to `GET`, no body | 200 |
| 1.45 | N | `COPY`/`MOVE` with `Destination` header pointing to a different server/host | 502 |
| 1.46 | P | RFC 5789 `PATCH` with an `application/xml` patch document (add/remove/set props) applies exactly the requested changes | 207 |
| 1.47 | N | `PATCH` with unsupported patch document content type | 415 |
| 1.48 | N | `PATCH` with malformed patch XML | 400 |
| 1.49 | P | `MOVE` collection with `Depth: infinity` moves the whole tree | 201 |
| 1.50 | N | `PATCH` on a locked resource without lock token | 423 |
| 1.51 | N | `COPY`/`MOVE` without `Destination` header | 400 |
| 1.52 | N | `COPY`/`MOVE` with malformed / non-absolute `Destination` URI | 400 |
| 1.53 | P | `PROPFIND Depth: 1` on a plain (non-collection) resource returns only that resource | 207, single response |
| 1.54 | P | All 207 multistatus responses carry `Content-Type: application/xml` (or `text/xml`) | header check |
| 1.55 | N | `If` header with malformed condition (unbalanced parens / unknown tag) | 400 |
| 1.56 | P | 4xx responses on precondition failure (e.g. 423 locked PUT) include an XML error body with the matching precondition element (RFC 4918 §10 error marshalling) | XML body present |
| 1.57 | P | Spot-check that every method advertised in `Allow` actually works (OPTIONS, GET, HEAD, PROPFIND, PROPPATCH, MKCOL, PUT, DELETE, COPY, MOVE, LOCK, UNLOCK, REPORT, POST where applicable) | no 501/405 on advertised methods |
| 1.58 | N | `COPY`/`MOVE` with two conflicting `Destination` headers | 400 |

## 2. Locking (RFC 4918 §6.3–6.6) — runs if `LOCK` in `Allow`

| # | Type | Test | Expected |
|---|------|------|----------|
| 2.1 | P | `LOCK` exclusive write lock on unlocked resource → 200/201 with `locktoken` and `lockdiscovery` | lock token returned |
| 2.2 | P | `UNLOCK` with correct token → 204 | 204 |
| 2.3 | N | `UNLOCK` with wrong/missing token | 403/409/423 |
| 2.4 | N | Second exclusive `LOCK` while locked → 423 | 423 |
| 2.5 | P | Shared lock alongside existing shared lock | 200 |
| 2.6 | N | Exclusive lock while shared lock held → 423 | 423 |
| 2.7 | P | `PUT` with `If: (<locktoken>)` on locked resource | 204 |
| 2.8 | N | `PUT` without lock token on locked resource | 423 |
| 2.9 | N | `LOCK` with malformed XML body (missing locktype/lockscope) | 400 |
| 2.10 | P | `LOCK` with `Timeout: Second-60` returns matching timeout in lockdiscovery | 200 |
| 2.11 | N | Refresh `LOCK` (empty body, `If` token) with invalid token | 412 |
| 2.12 | P | Lock refresh extends timeout | 200 |
| 2.13 | P | Lock on collection with `Depth: infinity` locks members (verify via child PUT → 423) | 201 |
| 2.14 | N | `LOCK` with `Depth: 0` does not lock children | child PUT succeeds |
| 2.15 | N | `LOCK` with `Depth: 1` (only 0 or infinity allowed, RFC 4918 §6.3.1) | 400 |
| 2.16 | N | `UNLOCK` on a resource that was never locked | 400/409 |
| 2.17 | P | Lock refresh with `Timeout: Infinite` → accepted, or 400 with documented behavior | 200 or 400 (recorded) |

## 3. ACL (RFC 3744) — runs if `acl` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|
| 3.1 | P | `PROPFIND` for `supported-privilege-set`, `current-user-privilege-set`, `acl`, `acl-restrictions`, `owner`, `principal-collection-set` | 207 with properties |
| 3.2 | P | `ACL` method sets ACE granting another principal `read`; verify via `acl` property | 200 |
| 3.3 | N | `ACL` with ACE referencing unknown principal | 403/409 |
| 3.4 | N | `ACL` with malformed privilege (not in supported-privilege-set) | 400/403 |
| 3.5 | N | `ACL` with `protected` ACE modification by non-privileged user | 403 |
| 3.6 | P | `ACL REPORT` (DAV:acl-principal-prop-set etc. via `DAV:expand`) returns principals/privileges | 207 |
| 3.7 | P | `PROPFIND` `principal-property-search` / `principal-search-property-set` | 207 |
| 3.8 | N | Authenticated as user B, attempt `PROPFIND`/`GET` on user A's collection with no grant | 403 |
| 3.9 | P | Grant `DAV:read` to user B; B can now GET/PROPFIND | 200/207 |
| 3.10 | N | Grant only `read`, B attempts `PUT` | 403 |
| 3.11 | N | `ACL` request with invalid XML | 400 |
| 3.12 | P | `DAV:expand` multistatus expansion in ACL REPORT | 207 |
| 3.13 | P | `PROPFIND` principal properties: `principal-URL`, `alternate-URI-set`, `group-member-set`, `resourcetype` = `principal` | 207 |
| 3.14 | P | ACE ordering: `deny` ACE listed before `grant` ACE wins for that principal/privilege (RFC 3744 §5.1.1 evaluation order) | 403 despite later grant |
| 3.15 | N | `ACL` setting an ACE with `inherited` element by a client | 403 |
| 3.16 | N | Principal without `DAV:write-acl` privilege attempts `ACL` method | 403 |
| 3.17 | N | `REPORT` `DAV:need-privileges` on a request that would fail → 403 with `need-privileges` listing missing privileges | 403 + body |
| 3.18 | P | `ACL REPORT` `DAV:acl` shows `inherited` ACEs from parent collections | 207 |
| 3.19 | P | `CALDAV:read-free-busy` privilege (RFC 4791 §6.2): granted principal gets `free-busy-query` on the calendar, non-granted gets 403 | 207 vs 403 |
| 3.20 | N | `read-free-busy` grant does not imply `read` — granted principal still cannot GET calendar objects | 403 |
| 3.21 | P | ACE with pseudo-principals `DAV:all` / `DAV:authenticated` / `DAV:unauthenticated` applies as expected | per grant |
| 3.22 | P | After granting `DAV:read` to user B, B's `current-user-privilege-set` includes `DAV:read` | 207, privilege listed |

## 4. DeltaV versioning (RFC 3253) — runs if `version-control`/`checkout`/`checkin` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|
| 4.1 | P | `VERSION-CONTROL` on a resource; `PROPFIND` shows `version-controlled` / `checked-in` | 207 |
| 4.2 | P | `CHECKOUT` → `PUT` new content → `CHECKIN` creates new version; `REPORT version-tree` lists versions | 200/201 |
| 4.3 | N | `PUT` on checked-out resource without being the locker | 423/409 |
| 4.4 | P | `REPORT` with `DAV:version-tree`, `DAV:expand-property`, `DAV:version-controlled-configuration`... use defined REPORTs (`version-tree`, `version-controlled-configuration` is a resource) | 207 |
| 4.5 | N | `CHECKIN` on non-checked-out resource | 409 |
| 4.6 | N | `UNCHECKOUT` discards changes; content reverts | 200 |
| 4.7 | P | `MKWORKSPACE` creates workspace; `UPDATE`/`MERGE` basics | 201/207 |
| 4.8 | N | `MKWORKSPACE` with invalid body | 400 |
| 4.9 | N | `REPORT` with unknown report name | 400/403 |
| 4.10 | P | `LABEL`/`DELETE` on versions per supported-report-set | per report set |
| 4.11 | N | `REPORT version-tree` on a non-version-controlled resource | 403 |
| 4.12 | N | `CHECKOUT` on a collection (only resources can be checked out) | 403 |

## 5. CalDAV core (RFC 4791) — runs if `calendar-access` in `DAV` and `calendar-home-set` found

### 5a. Calendar collection discovery & creation
| # | Type | Test | Expected |
|---|------|------|----------|
| 5.1 | P | `PROPFIND` on calendar-home-set lists calendar collections with `resourcetype` = `calendar` | 207 |
| 5.2 | P | `MKCALENDAR` creates calendar; `resourcetype` includes `calendar`; `supported-calendar-component-set` present | 201 |
| 5.3 | N | `MKCALENDAR` with invalid XML body | 400 |
| 5.4 | N | `MKCALENDAR` where parent is not a calendar home | 403/409 |
| 5.5 | N | `MKCALENDAR` on existing calendar path | 405 |
| 5.6 | P | `supported-calendar-data` lists content types (text/calendar; charset, version 2.0) | 207 |
| 5.7 | P | `supported-calendar-component-set` includes at least VEVENT for a basic calendar | 207 containing VEVENT |
| 5.7a | P | `calendar-user-address-set` on the principal lists mailto: URIs used for scheduling | 207 |
| 5.7b | P | `MKCALENDAR` with request body setting `supported-calendar-component-set` (VEVENT+VTODO) and `displayname` | 201, props set |
| 5.7c | N | `MKCALENDAR` body requesting a component type the server cannot support | 403 |
| 5.7d | N | `PUT` event with DTSTART outside advertised `min-date-time`/`max-date-time` | 403 |
| 5.7e | N | Recurring event whose expansion exceeds `max-instances` in a calendar-query | 403/507 per server |
| 5.8 | P | `calendar-timezone` property returns valid VTIMEZONE iCalendar | 207 |
| 5.9 | P | `min-date-time`/`max-date-time`/`max-resource-size`/`max-instances` advertised | 207 |
| 5.10 | N | `PUT` calendar object with `Content-Type: text/plain` into calendar | 415 |
| 5.11 | P | `PUT` valid VEVENT `text/calendar; charset=utf-8` → 201 with ETag | 201 |
| 5.12 | N | `PUT` invalid iCalendar (RFC 5545 violation, e.g. missing DTSTAMP/UID, bad date format) | 400/403/415 |
| 5.13 | N | `PUT` VTODO into calendar supporting only VEVENT (per supported-calendar-component-set) | 403/415 |
| 5.14 | P | `GET` calendar object returns exact bytes | 200 |
| 5.15 | P | `calendar-data` property in PROPFIND returns the iCalendar | 207 |
| 5.16 | N | `PROPFIND` requesting `calendar-data` with invalid `calendar-data` XML element (bad time-range) | 400 |

### 5b. CalDAV REPORTs
| # | Type | Test | Expected |
|---|------|------|----------|
| 5.17 | P | `REPORT calendar-query` with `comp-filter` VEVENT, no time-range → all VEVENTs | 207 multistatus with hrefs+calendar-data |
| 5.18 | P | `calendar-query` with `time-range` start/end filters correctly (boundary events included/excluded per RFC 4791 §9.9 overlap rules) | 207 |
| 5.19 | N | `calendar-query` with `time-range` where start > end | 400 |
| 5.20 | N | `calendar-query` with `prop-filter` referencing unknown property | 400 |
| 5.21 | N | `calendar-query` with `comp-filter` for component not in supported set (e.g. VFREEBUSY) | 400 |
| 5.22 | P | `calendar-query` with `limit`/`sort` (DAV:limit, calendar-sort) — partial results + 507 handling | 207/507 |
| 5.23 | P | `calendar-multiget` with multiple hrefs returns all objects with calendar-data | 207 |
| 5.24 | N | `calendar-multiget` with href of non-calendar resource | 404 propstat / 403 |
| 5.25 | N | `calendar-multiget` with empty href list | 400 |
| 5.26 | P | `free-busy-query` for a time range returns VFREEBUSY with correct BUSY periods | 207 |
| 5.27 | N | `free-busy-query` on non-calendar collection | 403/409 |
| 5.28 | N | `REPORT` with unknown report type on calendar | 400/403 |
| 5.29 | N | `REPORT calendar-query` with malformed XML | 400 |
| 5.30 | P | `calendar-query` `expand`/`limit` on time-range with recurrence expansion (RFC 4791 §9.6.5) | 207, expanded instances |
| 5.30a | P | `calendar-query` `filter` with `test="anyof"`/`"allof"` combining comp-filter and prop-filter | 207 |
| 5.30b | P | `comp-filter` nesting: VEVENT containing VALARM is matched by nested `comp-filter` | 207 |
| 5.30c | P | `prop-filter` on a property with nested `time-range` (e.g. inside VEVENT) | 207 |
| 5.30d | N | `calendar-query` `filter` with both `comp-filter` and `prop-filter` at the same level | 400 |
| 5.30e | P | `POST` to a calendar collection with `text/calendar` body (advertised via `Accept-Post`) adds a member with server-assigned href | 201 + Location |
| 5.30f | N | `POST` to a calendar collection when `Accept-Post` does not allow `text/calendar` | 405/415 |
| 5.30g | P | `free-busy-query` result `VFREEBUSY` `FBTYPE` reflects event transparency (BUSY vs BUSY-TENTATIVE vs BUSY-UNAVAILABLE) | 207 |

### 5c. Calendar object lifecycle
| # | Type | Test | Expected |
|---|------|------|----------|
| 5.31 | P | `PUT` new event, `GET` with ETag, conditional `PUT` with `If-Match` | 201/200/204 |
| 5.32 | P | `DELETE` calendar object → 204 | 204 |
| 5.33 | N | `DELETE` non-existent object | 404 |
| 5.34 | P | `COPY`/`MOVE` calendar object within/between calendars; UID preserved, href changes | 201 |
| 5.35 | N | `MOVE` event to address book collection | 403/409 |
| 5.36 | P | Multiple components (VEVENT+VTODO) in one calendar resource via `PUT` | 201 |
| 5.37 | N | `PUT` resource with VEVENT but `method` mismatch / wrong charset | 415 |
| 5.38 | N | Two objects with same UID in one calendar (RFC 4791 recommends rejection) — server-dependent: must either reject 403 or behave deterministically | documented |
| 5.39 | N | `calendar-query` REPORT on a plain (non-calendar) collection | 403/409 |
| 5.40 | N | `free-busy-query` with `time-range` start > end | 400 |
| 5.41 | P | `calendar-query` with `calendar-data` `limit` attribute (partial component retrieval) | 207 |
| 5.42 | N | `PUT` with `text/calendar; version=1.0` (version not in supported-calendar-data) | 415 |
| 5.43 | N | `calendar-query` `filter` containing neither `comp-filter` nor `prop-filter` | 400 |
| 5.44 | P | `time-range` on a VTODO without DTSTART matches on DUE (RFC 4791 §9.9) | 207 |
| 5.45 | N | `MKCALENDAR` body whose `resourcetype` lacks `calendar` | 400 |
| 5.46 | P | `calendar-timezone` settable via PROPPATCH and readable back via PROPFIND | 207 |
| 5.47 | N | PROPPATCH attempting to change `supported-calendar-component-set` (protected property) | 403 propstat |

## 6. CalDAV scheduling (RFC 6638) — runs if `schedule-inbox-URL`/`schedule-outbox-URL` advertised

| # | Type | Test | Expected |
|---|------|------|----------|
| 6.1 | P | `PROPFIND` inbox/outbox shows resourcetype `schedule-inbox`/`schedule-outbox` | 207 |
| 6.2 | P | `schedule-agent` property values (`server`, `client`, `none`) honored | 207 |
| 6.3 | P | POST valid iTIP REQUEST to outbox → scheduling processed, 202/204 | 202/204 |
| 6.4 | N | POST malformed iTIP to outbox | 400/415 |
| 6.5 | N | POST to inbox with `Content-Type: text/plain` | 415 |
| 6.6 | P | free/busy via `free-busy-query` reflects scheduled events | 207 |
| 6.7 | N | Scheduling message with invalid iTIP method (e.g. `PUBLISH` to inbox with bad semantics) | 403/400 |
| 6.8 | P | `schedule-calendar-transp` (opaque/transparent) property on calendar | 207 |
| 6.9 | N | `POST` to outbox with `Originator`/`Recipient` missing required headers | 400/403 |
| 6.10 | P | Inbox `calendar-query` with `comp-filter` on scheduling object resources | 207 |
| 6.11 | P | `OPTIONS` on inbox/outbox advertises `Accept-Post: text/calendar; component=VEVENT...` | 200 |
| 6.12 | P | POST valid iTIP REQUEST, then REPLY, then CANCEL to outbox — each accepted per `schedule-agent` negotiation | 202/204 |
| 6.13 | N | POST iTIP COUNTER with `method=REQUEST` mismatch / invalid iTIP structure per RFC 6047 | 400/403 |
| 6.14 | P | POST VFREEBUSY request to outbox; response free/busy matches `free-busy-query` | 202/207 |
| 6.15 | N | POST to inbox with `Schedule-Reply` semantics that cannot be honored (`Schedule-Force-Send` abuse) | 403 |
| 6.16 | P | Scheduling object resource stored in inbox is a valid calendar resource (GET returns iCalendar, has ETag) | 200 |
| 6.17 | N | `POST` to inbox without `Originator` header | 400 |
| 6.18 | N | `POST` to outbox with `text/calendar` body lacking the `METHOD` property | 400 |
| 6.19 | P | With `schedule-agent: client`, POST to outbox is accepted (202) but causes no scheduling side effects (no event created in any calendar) | 202, no side effect |
| 6.20 | P | `schedule-default-calendar-URL` property on the principal (default calendar for scheduling) | 207 |

## 7. Calendar Proxy (RFC 6638 §3–4 / proxy) — runs if `calendar-proxy` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|
| 7.1 | P | `calendar-proxy-read`/`calendar-proxy-write` properties on principal | 207 |
| 7.2 | P | Proxy user granted read; proxy performs calendar-query on owner's calendar | 207 |
| 7.3 | N | Non-proxy user attempts owner's calendar write | 403 |
| 7.4 | N | `PROPFIND` `calendar-proxy` props on non-principal | 403/404 propstat |

## 8. CardDAV (RFC 6352) — runs if `addressbook` in `DAV` and `addressbook-home-set` found

### 8a. Address book discovery & creation
| # | Type | Test | Expected |
|---|------|------|----------|
| 8.1 | P | `PROPFIND` addressbook-home-set lists collections with resourcetype `addressbook` | 207 |
| 8.2 | P | Create address book via `MKCOL` with resourcetype body (RFC 6352 §5.1) | 201 |
| 8.3 | N | `MKCOL` addressbook with malformed XML | 400 |
| 8.4 | N | `MKCOL` addressbook on existing path | 405 |
| 8.5 | P | `supported-address-data` lists `text/vcard` version 3.0/4.0 (RFC 6350/6764) | 207 |
| 8.6 | N | `PUT` vCard with `Content-Type: text/plain` | 415 |
| 8.7 | P | `PUT` valid vCard 4.0 (`text/vcard; charset=utf-8; version=4.0`) | 201 |
| 8.8 | N | `PUT` malformed vCard (missing FN/VERSION per RFC 6764) | 400/403/415 |
| 8.9 | N | `PUT` vCard version not in supported-address-data (e.g. 4.0 when only 3.0) | 415 |
| 8.10 | P | `GET` vCard returns exact bytes | 200 |
| 8.11 | P | `address-data` property returns vCard | 207 |
| 8.11a | P | `addressbook-description` property on address book collection (set via MKCOL body, readable via PROPFIND) | 201/207 |
| 8.11b | N | `PUT` vCard exceeding address book `max-resource-size` | 413/403 |
| 8.11c | P | `PUT` vCard 4.0 with binary property (PHOTO) round-trips byte-identical | 201/200 |

### 8b. CardDAV REPORTs
| # | Type | Test | Expected |
|---|------|------|----------|
| 8.12 | P | `addressbook-query` with `prop-filter` on `FN`/`EMAIL` matches correctly (text match, `is-not-defined`, `param-filter`) | 207 |
| 8.13 | N | `addressbook-query` with `prop-filter` on unknown property | 400 |
| 8.14 | N | `addressbook-query` with `test="anyof"/"allof"` malformed | 400 |
| 8.15 | P | `addressbook-multiget` with hrefs returns address-data | 207 |
| 8.16 | N | `addressbook-multiget` with non-addressbook href | 403/404 propstat |
| 8.17 | N | `addressbook-query` with `limit` exceeded → 507 or partial | 207/507 |
| 8.18 | N | `REPORT` unknown type on addressbook | 400/403 |
| 8.19 | P | `addressbook-query` with `filter` matching subset returns only matching cards | 207 |

### 8c. Address book object lifecycle
| # | Type | Test | Expected |
|---|------|------|----------|
| 8.20 | P | `PUT`/`GET`/conditional `PUT` with ETags | 201/200/204/412 |
| 8.21 | P | `DELETE` card → 204 | 204 |
| 8.22 | N | `DELETE` missing card | 404 |
| 8.23 | P | `COPY`/`MOVE` card between address books; UID preserved | 201 |
| 8.24 | N | `MOVE` card into calendar collection | 403/409 |
| 8.25 | N | Two cards same UID in one address book — deterministic behavior (reject or allow) | documented |
| 8.26 | N | `addressbook-query` REPORT on a plain (non-addressbook) collection | 403/409 |
| 8.27 | N | `addressbook-multiget` with empty href list | 400 |
| 8.28 | N | `addressbook-query` `param-filter` on a property that takes no parameters | 400 or empty result (documented) |
| 8.29 | N | vCard body `VERSION` disagrees with the `Content-Type` version parameter | 415/400 |

## 9. Collection synchronization (RFC 6578) — runs if `sync-collection` in `DAV`

| # | Type | Test | Expected |
|---|------|------|----------|
| 9.1 | P | Initial `REPORT sync-collection` with empty `sync-token` returns all members + new sync-token | 207 |
| 9.2 | P | After adding/modifying/deleting objects, sync with old token returns only changes with correct `status` (200/404 per member) | 207 |
| 9.3 | N | Sync with invalid/garbage sync-token | 400/410 (Gone) |
| 9.4 | P | `sync-collection` with `limit` returns partial + token for continuation | 207 |
| 9.5 | N | `sync-collection` on non-collection resource | 403/409 |
| 9.6 | N | `sync-collection` with malformed XML | 400 |
| 9.7 | P | Sync on calendar/addressbook collections includes calendar-data/address-data changes | 207 |
| 9.8 | N | Sync-token from another collection used here | 400/410 |
| 9.9 | P | `PROPFIND` for `DAV:sync-token` property on a collection returns the current token (usable for sync-collection) | 207 |
| 9.10 | N | `sync-collection` with `Depth: infinity` explicitly on a collection | 400 (only Depth 0/1 semantics per RFC 6578) |
| 9.11 | P | Sync after deleting a member reports it with 404 status in multistatus | 207 |
| 9.12 | N | `sync-collection` with `sync-level` other than 1 | 400 |
| 9.13 | N | Sync with an expired/invalidated old sync-token → 410 Gone (server must eventually require full resync) | 410 |

## 10. iCalendar / vCard payload validation (RFC 5545 / RFC 6350 / RFC 6764)

| # | Type | Test | Expected |
|---|------|------|----------|
| 10.1 | P | Valid VEVENT/VTODO/VJOURNAL round-trip: PUT → PROPFIND calendar-data identical | 207 |
| 10.2 | N | iCalendar with missing required props (UID, DTSTAMP in VEVENT) | 400/403 |
| 10.3 | N | iCalendar with invalid DATE-TIME (bad format) | 400/403 |
| 10.4 | N | iCalendar with VALARM outside component / invalid nesting | 400/403 |
| 10.5 | N | iCalendar with RECURRENCE-ID without matching master | server-defined; must not corrupt | documented |
| 10.6 | P | Recurring event expansion via calendar-query expand | 207 |
| 10.7 | P | Valid vCard 3.0 and 4.0 round-trip | 207 |
| 10.8 | N | vCard missing VERSION or FN | 400/403 |
| 10.9 | N | vCard with invalid EMAIL/PROP value type | 400/403 |
| 10.10 | N | Oversized resource beyond `max-resource-size` | 413/403 |
| 10.11 | N | iCalendar/vCard payload with bare LF line endings instead of CRLF (RFC 5545 §3.1 / RFC 6350 §3.3) | 400/403 |
| 10.12 | N | iCalendar content line exceeding 75 octets without folding | 400/403 or folded on ingest (documented) |
| 10.13 | P | VALARM nested inside VEVENT round-trips; invalid component nesting (VALARM at top level) | 201 vs 400/403 |
| 10.14 | N | iCalendar with duplicate UID within one resource / conflicting DTSTART vs RECURRENCE-ID | 400/403 or deterministic |
| 10.15 | P | iCalendar with VTIMEZONE referenced by DTSTART;TZOID round-trips | 207 |
| 10.16 | P | All-day event (`DTSTART;VALUE=DATE`) round-trips; time-range query boundary includes/excludes correctly | 207 |
| 10.17 | P | Recurrence with RRULE + RDATE + EXDATE round-trips; `expand` shows exactly the expected instances | 207 |
| 10.18 | N | iCalendar with malformed `DURATION` value (not ISO-8601 duration) | 400/403 |
| 10.19 | N | Content line with invalid property-name characters | 400/403 |

## 11. Cross-feature / robustness

| # | Type | Test | Expected |
|---|------|------|----------|
| 11.1 | N | XXE attempt in PROPFIND/REPORT XML body (external entity) — must not resolve | 400, no leak |
| 11.2 | N | Billion-laughs entity expansion in XML body | 400, no hang |
| 11.3 | N | Extremely deep `Depth` header / huge multistatus request | 400/414/413 |
| 11.4 | P | Unicode (UTF-8) display names, event summaries with emoji round-trip | 207 |
| 11.5 | N | Path traversal attempt (`../`) in URL path | 400/403/404 |
| 11.6 | P | Concurrent PUTs to same resource with If-Match — exactly one wins | one 204, rest 412 |
| 11.7 | N | `Content-Type` with unsupported charset on calendar PUT | 415 |
| 11.8 | P | HEAD request on calendar object | 200 with headers, no body |
| 11.9 | N | Request with conflicting `Content-Length` and `Transfer-Encoding: chunked` | 400 |
| 11.10 | P | Well-known URIs (`/.well-known/caldav`, `/.well-known/carddav`) redirect/resolve to homes | 301/302/207 |
| 11.11 | N | Header/response injection: `PROPPATCH` a property value containing CRLF → rejected (400/403) and never reflected raw in later responses | 400/403, no raw CRLF |
| 11.12 | P | `PROPFIND` Depth: 1 on a collection containing a calendar object lists the object href (mixed content) | 207 |
| 11.13 | N | `/.well-known` redirect loop (A→B→A) — client stops after max redirects, no hang | ≤10 hops, then error |

---

## 12. Optional WebDAV extensions — each runs only if advertised in `DAV` / `Allow`

| # | Type | Test | Expected |
|---|------|------|----------|
| 12.1 | P | RFC 4331 quota: `PROPFIND` `quota-available-bytes` / `quota-used-bytes` present and non-negative | 207 (if `quota` in DAV) |
| 12.2 | N | `PUT` exceeding `quota-available-bytes` → 507 | 507 |
| 12.3 | P | RFC 5842 bindings: `BIND` creates a second URI for one resource; both GETs return identical content | 201 (if `bind` in DAV) |
| 12.4 | P | `UNBIND` removes one binding; other still works | 200/204 |
| 12.5 | N | `BIND` creating a loop / binding into own descendant | 403/409 |
| 12.6 | P | RFC 3648 `ORDERPATCH` sets `DAV:ordering` (custom) on collection; `PROPFIND` shows member order | 200/207 (if `ordered-collections` in DAV) |
| 12.7 | N | `ORDERPATCH` with member href not in collection | 409 |
| 12.8 | P | RFC 4437 redirect reference: `MKCOL` with `DAV:redirectref` creates reference resource | 201 (if `redirectrefs` in DAV) |
| 12.9 | P | RFC 7953 VAVAILABILITY: `VAVAILABILITY` component in calendar, `calendar-availability` property | 207 (if advertised) |

---

## 13. WebDAV SEARCH / DASL (RFC 5323) — runs if a DASL grammar token (e.g. `DAV:basicsearch`) appears in the `DAV` header

| # | Type | Test | Expected |
|---|------|------|----------|
| 13.1 | P | `PROPFIND` for `DAV:supported-query-grammar-set` and `DAV:query-grammar` on searchable collections | 207 |
| 13.2 | P | `REPORT` `DAV:basicsearch` with `DAV:eq` on `displayname` → only matching resources | 207 |
| 13.3 | P | `DAV:and` / `DAV:or` / `DAV:not` combinations of `DAV:eq`/`DAV:gt`/`DAV:lt`/`DAV:lte`/`DAV:gte` on `getlastmodified`, `getcontentlength` | 207, correct result set |
| 13.4 | P | `DAV:like` (SQL LIKE with `%`/`_`) and `DAV:contains` on string dead properties | 207 |
| 13.5 | P | `DAV:is-defined` on an optional property | 207 |
| 13.6 | P | `DAV:order-by` with `ascending`/`descending` and `caseless="yes"` | 207, ordered hrefs |
| 13.7 | P | `DAV:limit` (max results) in search → partial results, 507 when truncated | 207/507 |
| 13.8 | P | `DAV:select` limiting returned properties (`DAV:prop` vs `DAV:allprop`) | 207 |
| 13.9 | N | `REPORT` with an unsupported grammar (not in supported-query-grammar-set) | 400/403/422 |
| 13.10 | N | `basicsearch` with malformed `where` (unknown operator, unbalanced and/or) | 400 |
| 13.11 | N | `basicsearch` `select` requesting a property on a resource type that doesn't have it | 404 propstat / 207 |
| 13.12 | N | `REPORT` search on a non-collection resource | 403/409 |
| 13.13 | P | Search on a calendar collection combining DASL `where` with results usable by `calendar-multiget` hrefs | 207 |
| 13.14 | N | `basicsearch` `DAV:literal` containing quotes / SQL metacharacters — no 5xx, no error leak | 207 or 400 |

## 14. iTIP scheduling payload conformance (RFC 5546) — runs with section 6 (scheduling advertised)

| # | Type | Test | Expected |
|---|------|------|----------|
| 14.1 | P | `REQUEST` with all required props (UID, DTSTAMP, ORGANIZER, DTSTART, SUMMARY optional per method) accepted | 202/204 |
| 14.2 | N | `REQUEST` missing ORGANIZER or UID | 400/403 |
| 14.3 | P | `REPLY` with UID, DTSTAMP, ATTENDEE, and `partstat` accepted | 202/204 |
| 14.4 | N | `REPLY` missing ATTENDEE | 400/403 |
| 14.5 | P | `CANCEL` with UID, DTSTAMP, ORGANIZER; `PUBLISH` without attendees — each per RFC 5546 method table | 202/204 |
| 14.6 | N | `COUNTER`/`DECLINECOUNTER` with invalid `cou nter` semantics (missing DTSTAMP/UID) | 400/403 |
| 14.7 | N | iTIP message whose `method` property disagrees with the HTTP-level scheduling method | 400/403 |
| 14.8 | P | `VEVENT` in scheduling message carries `DTEND` or `DURATION` (not both) | 202/204 vs 400 |
| 14.9 | N | iTIP with both `DTEND` and `DURATION` | 400/403 |
| 14.10 | P | `FREEBUSY` iTIP with `FREEBUSY` periods accepted to outbox | 202 |

## 15. Content-negotiation data formats — run only if the server accepts the format (probe via `Accept` / `supported-calendar-data` / `supported-address-data`)

| # | Type | Test | Expected |
|---|------|------|----------|
| 15.1 | P | RFC 7265 jCal: `GET`/`REPORT` calendar-data with `Accept: application/calendar+json` returns valid jCal (array form, `["vcalendar",…]`) | 200/207 (if supported) |
| 15.2 | N | jCal response must round-trip to the same iCalendar when converted back | equal semantic content |
| 15.3 | P | RFC 6351 xCard: `Accept: application/vcard+xml` (or `application/xml`) returns well-formed xCard | 200 (if supported) |
| 15.4 | N | `Accept` with only unsupported media types on a calendar resource | 406 |
| 15.5 | N | `PUT` with `Content-Type: application/calendar+json` when server only advertises `text/calendar` | 415 |

## 16. HTTP-level RFC behaviors (always runs)

| # | Type | Test | Expected |
|---|------|------|----------|
| 16.1 | P | RFC 5397: `current-user-principal` available via PROPFIND on any protected resource, not only the root | 207 |
| 16.2 | P | RFC 8288: responses that carry links include well-formed `Link` headers (`<uri>; rel="..."`) where applicable | valid Link header |
| 16.3 | N | `Link` header with malformed syntax (missing `<>` or rel) — server must not crash; response still valid | valid response |
| 16.4 | P | RFC 9110: error responses (4xx/5xx) include a human-readable body and correct `Content-Type` | per status |
| 16.5 | N | Request with `Expect: 100-continue` and invalid body → 417 or 400, connection handled safely | 400/417 |

---

## 17. Operational & practical HTTP surface (beyond the RFCs — each runs only if detected)

These are not CalDAV/CardDAV conformance items, but they are part of operating a
real server and are common failure points. Detection is heuristic; anything not
detected is `SKIP`.

### 17a. Web UI over HTTP — runs if `GET /` (unauthenticated) returns `text/html`
| # | Type | Test | Expected |
|---|------|------|----------|
| 17.1 | P | Unauthenticated `GET /` returns an HTML login page directly (200, `text/html`) or redirects to it (302) | 200 + HTML or 302 |
| 17.2 | P | Login form contains a CSRF token hidden field and posts to a same-origin URL | token present |
| 17.3 | P | `POST` login with valid credentials sets a session cookie (`Set-Cookie`, `HttpOnly`, `SameSite`) and redirects (303) | 303 + cookie |
| 17.4 | N | `POST` login with wrong password → 401/403, no session cookie | 401/403 |
| 17.5 | N | `POST` login without the CSRF token → 403 | 403 |
| 17.6 | P | Authenticated `GET` of a UI page returns 200; session cookie required (request without it → redirect to login) | 200 / 303 |
| 17.7 | P | Logout invalidates the session; reuse of the old cookie → redirected to login | 303 then 303/401 |
| 17.8 | N | Session fixation: cookie value issued pre-login must change after login | cookie rotates |
| 17.9 | N | UI must not reflect raw input unescaped (stored/reflected XSS probe in a fixture displayname) | escaped output |

### 17b. Transport, sessions & edge behavior — always probed, cheap
| # | Type | Test | Expected |
|---|------|------|----------|
| 17.10 | P | Auth matrix: each offered scheme works — Basic, Digest (RFC 7616), bearer token if advertised; wrong scheme → 401 with matching `WWW-Authenticate` | per scheme |
| 17.11 | P | `Accept-Encoding: gzip` on a compressible response → `Content-Encoding: gzip`, decompresses to identical bytes | 200 + gzip |
| 17.12 | P | HTTP/2 via ALPN when TLS is used (h2 negotiated) — optional; record version in report | h2 or h1.1 (recorded) |
| 17.13 | P | TLS certificate valid for the host (unless `-insecure`); minimum TLS 1.2 | valid cert |
| 17.14 | N | TLS below 1.2 (if server accepts) is recorded as a finding | recorded |
| 17.15 | P | `OPTIONS` advertises `Accept-Post` where POST is supported (inbox/outbox, calendar) with explicit content types | header present |
| 17.16 | N | Excessive rapid requests → 429 with `Retry-After` (rate limiting) or all 2xx (record behavior) | 429+Retry-After or 2xx |
| 17.17 | P | CORS: preflight `OPTIONS` with `Origin` returns sane `Access-Control-*` or no CORS headers — recorded, no crash | valid response |
| 17.18 | N | `Server`/`X-Powered-By` version disclosure on errors — recorded as informational finding, not failure | recorded |
| 17.19 | P | Well-known endpoints `/.well-known/caldav` and `/.well-known/carddav` resolve (redirect or direct) per RFC 6764 §6 / RFC 4791 | 301/302/207 |
| 17.20 | N | Request smuggling probes: conflicting `Content-Length` values, `Transfer-Encoding` + `Content-Length` → rejected | 400 |
| 17.21 | P | Session cookie carries the `Secure` flag when the server is reached over HTTPS | Secure present |

---

## Coverage review note

This roadmap was cross-checked against RFC 4918, 4791, 6352, 6638, 6578, 3744, 3253,
5689, 7232, 7240, 5545, 6350/6764, 7953 plus optional extensions (4331, 5842, 3648,
4437). Gaps found in the first draft and fixed here: DAV compliance classes, `allprop`
conflicts, live-property round-trips, `If-Modified-Since`/`If-Unmodified-Since`,
`supportedlock`/`lockdiscovery`, lock deadlock, 507 quota, ACE precedence and
`need-privileges`, `calendar-user-address-set`, MKCALENDAR body semantics,
min/max-date-time enforcement, comp/prop filter nesting, POST add-member,
iTIP method matrix, `Accept-Post` on inbox/outbox, `addressbook-description`,
sync-token as PROPFIND property, CRLF/folding payload rules, and optional extension
groups. Sections 13–16 add RFC-defined features outside the conformance core:
DASL SEARCH (RFC 5323), iTIP payload rules (RFC 5546), jCal/xCard content
negotiation (RFC 7265/6351), current-principal (RFC 5397), and Link headers
(RFC 8288). Section 17 adds the operational surface (web UI login/CSRF/sessions,
auth matrix, compression, TLS/HTTP2, rate limiting, CORS, smuggling probes) plus
the RFC 5789 PATCH gap found in the core. Final audit additions: `OPTIONS *`
(0.15), empty-body PROPFIND as allprop (0.16), `CALDAV:read-free-busy`
privilege (3.19–3.20), pseudo-principal ACEs (3.21), missing/malformed
`Destination` (1.51–1.52), PROPFIND Depth:1 on a resource (1.53), 207
content-type (1.54), malformed `If` (1.55), XML error bodies (1.56),
LOCK Depth:1/UNLOCK-unlocked/Timeout:Infinite (2.15–2.17), calendar-query
and free-busy-query negatives on wrong collection type / bad time-range
(5.39–5.40), partial calendar-data (5.41), unsupported version param
(5.42), missing METHOD in scheduling POST (6.18), schedule-agent=client
side-effect check (6.19), addressbook-query/multiget negatives (8.26–8.27),
sync-level and expired-token 410 (9.12–9.13), all-day and RDATE/EXDATE
payloads (10.16–10.17), CRLF injection and mixed listing (11.11–11.12),
DASL literal metacharacters (13.14), Secure cookie flag (17.21). Third
audit additions: Allow-vs-implemented method spot-check (1.57), duplicate
Destination (1.58), current-user-privilege-set reflection (3.22),
version-tree/CHECKOUT negatives (4.11–4.12), empty filter (5.43),
VTODO DUE time-range semantics (5.44), MKCALENDAR resourcetype check
(5.45), calendar-timezone PROPPATCH round-trip (5.46), protected
component-set (5.47), schedule-default-calendar-URL (6.20), param-filter
on parameterless property (8.28), VERSION mismatch body vs content-type
(8.29), malformed DURATION and property-name (10.18–10.19), well-known
redirect loop (11.13).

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

## Milestones

- **M1**: client + discovery + core WebDAV group (sections 0–2) green against a reference server (e.g. Radicale).
- **M2**: CalDAV core (section 5) + payload validation (section 10).
- **M3**: CardDAV (section 8) + sync-collection (section 9).
- **M4**: ACL (section 3), DeltaV (section 4), scheduling/proxy (sections 6–7).
- **M5**: robustness (section 11), JUnit reporter, CI matrix across multiple server implementations.
