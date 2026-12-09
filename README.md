# caldavtest

<img src="assets/logo.svg" alt="caldavtest logo" width="160">

The logo is derived from the Go gopher, originally designed by [Renée French](https://reneefrench.blogspot.com/) and licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

A black-box conformance and interoperability test suite for **CalDAV** and **CardDAV**
servers, written in Go. The suite requires only a running server instance and valid
credentials; it performs no server-side changes beyond the fixtures it creates and
cleans up.

## Scope

The suite validates servers against the WebDAV / CalDAV / CardDAV family of RFCs:

| RFC | Title | Relevance |
|-----|-------|-----------|
| RFC 9110 | HTTP Semantics | Base HTTP method/status semantics used by WebDAV |
| RFC 4918 | HTTP Extensions for Web Distributed Authoring and Versioning (WebDAV) | Core methods: OPTIONS, PROPFIND, PROPPATCH, MKCOL, COPY, MOVE, LOCK, UNLOCK, GET, PUT, DELETE |
| RFC 7232 | Conditional Requests in HTTP | If-Match / If-None-Match / If-Modified-Since / If-Unmodified-Since precondition handling |
| RFC 7240 | Prefer Header Field in WebDAV | `Prefer: return=minimal` / `return=representation` on PUT/POST/PATCH |
| RFC 5689 | Extended MKCOL for WebDAV | Collection creation with a request body |
| RFC 3744 | WebDAV Access Control Protocol (ACL) | Principals, privileges, ACL REPORT, ACEs |
| RFC 3253 | Versioning Extensions to WebDAV (DeltaV) | VERSION-CONTROL, CHECKOUT/CHECKIN, MKWORKSPACE, version REPORTs (optional) |
| RFC 4791 | Calendaring Extensions to WebDAV (CalDAV) | Calendar collections, MKCALENDAR, calendar-query / calendar-multiget / free-busy-query REPORTs |
| RFC 6638 | Scheduling Extensions to CalDAV | Schedule in/outbox, iTIP scheduling messages, free/busy, schedule-agent negotiation |
| RFC 6578 | Collection Synchronization for WebDAV | sync-collection REPORT with sync tokens |
| RFC 6352 | CardDAV: vCard Extensions to WebDAV | Address book collections, addressbook-query / addressbook-multiget REPORTs |
| RFC 5545 | Internet Calendaring and Scheduling (iCalendar) | Validation of calendar object data |
| RFC 6350 / RFC 6764 | vCard 3.0 / vCard 4.0 | Validation of address book object data |
| RFC 7953 | Calendar Availability (VAVAILABILITY) | Optional availability extension |
| RFC 4331 | WebDAV Quota | Optional: quota-available-bytes / quota-used-bytes, 507 on overflow |
| RFC 5842 | Binding Extensions to WebDAV | Optional: BIND/UNBIND multiple URIs per resource |
| RFC 3648 | Ordered Collections | Optional: ORDERPATCH member ordering |
| RFC 4437 | Redirect References | Optional: redirect reference resources |
| RFC 5397 | WebDAV Current Principal Extension | `current-user-principal` discovery on any resource |
| RFC 5323 | WebDAV SEARCH (DASL) | `basicsearch` REPORT, query grammars, ordering, limits |
| RFC 5546 | iCalendar Transport-Independent Interoperability (iTIP) | Per-method required properties of scheduling messages |
| RFC 7265 | jCal (JSON iCalendar) | `application/calendar+json` content negotiation |
| RFC 6351 | xCard (XML vCard) | XML vCard content negotiation |
| RFC 8288 | Web Linking | `Link` header syntax on responses |
| RFC 5789 | PATCH Method for HTTP | XML patch documents on resources |
| RFC 7616 | HTTP Digest Access Authentication | Auth scheme matrix |

Beyond the RFCs, the roadmap also covers the practical HTTP surface of real
servers (web UI login/CSRF/session handling, compression, TLS/HTTP2, rate
limiting, CORS, request-smuggling probes) — see roadmap section 17, all
gated on detection and reported as `SKIP` when absent.

## How it works

1. **Discovery** — the suite starts with `OPTIONS` on the server root and reads the
   `DAV` response header, plus `PROPFIND` on the current-user principal for
   `calendar-home-set`, `addressbook-home-set`, schedule inbox/outbox URLs and
   principal-collection-set. The advertised feature set drives which test groups run.
2. **Feature-gated test groups** — every test group is tied to a server-advertised
   capability (e.g. `calendar-access`, `addressbook`, `acl`, `sync-collection`,
   `calendar-proxy`, `version-control`). Groups whose feature is not advertised are
   skipped and reported as such, so the suite can run against any compliant subset.
3. **Positive and negative tests** — each feature area contains positive tests
   (happy-path behavior must succeed and return spec-mandated status codes and
   properties) and negative tests (malformed requests, wrong content types, missing
   preconditions, unauthorized access, invalid iCalendar/vCard payloads must be
   rejected with the spec-mandated 4xx codes and must not corrupt state).
4. **Fixtures** — each group creates its own collections/objects, exercises them, and
   deletes them on teardown, so runs are repeatable and non-destructive.

See [docs/ROADMAP.md](docs/ROADMAP.md) for the full, feature-sorted test plan.

## Usage

```sh
go run ./cmd/caldavtest -server https://dav.example.com -user alice -pass secret
go run ./cmd/caldavtest -server https://dav.example.com -user alice -pass secret -report junit -out report.xml
# sanitized run log (requests/responses) to a file:
go run ./cmd/caldavtest -server https://dav.example.com -user alice -pass secret -log-file run.log
# live results web UI, loopback only (refuses non-loopback addresses):
go run ./cmd/caldavtest -server https://dav.example.com -user alice -pass secret -webui -webui-addr 127.0.0.1:8080
```

Configuration is via flags or environment variables (`CALDAVTEST_SERVER`,
`CALDAVTEST_USER`, `CALDAVTEST_PASS`). TLS verification can be relaxed for lab
servers with `-insecure`.
