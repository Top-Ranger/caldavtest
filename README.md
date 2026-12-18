# caldavtest

<img src="assets/logo.svg" alt="caldavtest logo" width="160">

The logo is derived from the Go gopher, originally designed by [Renée French](https://reneefrench.blogspot.com/) and licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

A black-box conformance and interoperability test suite for **CalDAV** and **CardDAV**
servers, written in Go. The suite needs only a running server and valid credentials;
it never touches server internals, and it creates and cleans up all of its own test
data, so runs are repeatable and non-destructive.

**Status:** the full roadmap (sections 0–18, including the draft-level sections 7,
13a, and 18) is implemented — 404 test cases in `internal/groups/`, each listed with
its case ID in [docs/FEATURES.md](docs/FEATURES.md). New work extends existing
sections or adds newly frozen specifications.

## Documentation map

| Document | Contents |
|----------|----------|
| [docs/ROADMAP.md](docs/ROADMAP.md) | The test plan: feature-gated sections 0–18 (incl. draft-level sections 7, 13a, 18), each mapped to its RFC or draft; fully implemented — implemented cases are moved out to FEATURES.md |
| [docs/FEATURES.md](docs/FEATURES.md) | Implemented tests: every case now in `internal/groups/`, each row mapping the roadmap test to its case ID used in reports |
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Design of the tester: packages, discovery, execution model, fixture/test-data lifecycle, secrets handling |
| [CONTRIBUTING.md](CONTRIBUTING.md) | How to add a roadmap section or test case, run the suite, and open a PR |

## RFC coverage

| RFC | Title | Relevance |
|-----|-------|-----------|
| RFC 9110 | HTTP Semantics | Base HTTP method/status semantics used by WebDAV |
| RFC 4918 | WebDAV | Core methods: OPTIONS, PROPFIND, PROPPATCH, MKCOL, COPY, MOVE, LOCK, UNLOCK, GET, PUT, DELETE |
| RFC 7232 | Conditional Requests in HTTP | If-Match / If-None-Match / If-Modified-Since / If-Unmodified-Since |
| RFC 7240 | Prefer Header in WebDAV | `Prefer: return=minimal` / `return=representation` |
| RFC 5789 | PATCH Method for HTTP | XML patch documents on resources |
| RFC 5689 | Extended MKCOL | Collection creation with a request body |
| RFC 3744 | WebDAV ACL | Principals, privileges, ACEs, ACL REPORT, need-privileges |
| RFC 3253 | DeltaV | VERSION-CONTROL, CHECKOUT/CHECKIN, MKWORKSPACE (optional) |
| RFC 4791 | CalDAV | MKCALENDAR, calendar-query / multiget / free-busy-query, calendar properties |
| RFC 6638 | CalDAV Scheduling | Schedule in/outbox, iTIP over HTTP (calendar proxy is an Apple extension — see the drafts table below) |
| RFC 6578 | Collection Synchronization | sync-collection REPORT, sync tokens |
| RFC 6352 | CardDAV | Address books, addressbook-query / multiget |
| RFC 5545 | iCalendar | Calendar payload validation |
| RFC 5546 | iTIP | Scheduling message payload rules per method |
| RFC 6350 / RFC 6764 | vCard 3.0 / 4.0 | Address book payload validation |
| RFC 7265 / RFC 6351 | jCal / xCard | JSON and XML content negotiation |
| RFC 5397 | Current Principal Extension | `current-user-principal` discovery |
| RFC 5323 | WebDAV SEARCH (DASL) | basicsearch REPORT (optional) |
| RFC 5785 | Well-Known URIs | `/.well-known/caldav`, `/.well-known/carddav` |
| RFC 8288 | Web Linking | `Link` headers |
| RFC 7616 | HTTP Digest Auth | Auth scheme matrix |
| RFC 4331 / 5842 / 3648 / 4437 / 7953 | Optional extensions | Quota, bindings, ordered collections, redirect refs, VAVAILABILITY |

Beyond the RFCs, roadmap section 17 covers the practical HTTP surface of real servers
(web UI login/CSRF/sessions, compression, TLS/HTTP2, rate limiting, CORS,
request-smuggling probes) — detection-gated, reported as `SKIP` when absent.

## Drafts and vendor extensions

Beyond the RFCs, the suite covers extensions that are **pinned by a frozen,
published document AND implemented by more than one independent server family**,
so the wire format is stable in practice even though it never became an RFC.
Each is gated on its advertised `DAV` token and reports `SKIP` when absent.

| Draft / extension | Document | Covered | Why included / excluded |
|---|---|---|---|
| Apple CalDAV Sharing and Publishing + notifications (Sept 2012, `CS:` namespace) | [caldav-sharing.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-sharing.txt), [caldav-notifications.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-notifications.txt) | Yes — section 18a | Included: frozen Apple spec, unchanged for over a decade, implemented by Apple CalendarServer and sabre/dav; used by shipping clients (Apple Calendar). Only the draft-defined surface is asserted; server-specific extras (public links, per-object permissions) stay out of scope |
| WebDAV resource sharing (2016, `DAV:` namespace) | [draft-pot-webdav-resource-sharing-04](https://datatracker.ietf.org/doc/html/draft-pot-webdav-resource-sharing-04) | Yes — section 18b | Included: frozen IETF draft, stable for ~a decade, implemented by shipping servers |
| Apple CalDAV Proxy (Nov 2012, `CS:` namespace) | [caldav-proxy.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-proxy.txt) | Yes — section 7 | Included: frozen Apple spec; `calendar-proxy` token implemented by Apple CalendarServer and sabre/dav ≥ 1.4 (hence Nextcloud, ownCloud, Baikal) — two independent families, ~15 years stable. Not an RFC 6638 feature |
| Apple principal property search (`calendarserver-principal-property-search` token, `CS:email-address-set`) | [RFC 3744](https://datatracker.ietf.org/doc/html/rfc3744) base `principal-property-search` REPORT + Apple's DAV token | Yes — section 13a | Included: token advertised by Apple CalendarServer and sabre/dav ≥ 1.7.2 (2012; visible in real Nextcloud `DAV` headers), stable for over a decade |
| Apple private events (`calendarserver-private-events` token, `X-CALENDARSERVER-ACCESS`) | [caldav-privateevents.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-privateevents.txt) | No | Excluded: Apple CalendarServer only — the sabre/dav family does not advertise the token, so cases would `SKIP` on every non-Apple server |
| Apple private comments (`X-CALENDARSERVER-PRIVATE-COMMENT`, `X-CALENDARSERVER-ATTENDEE-REF` iTIP behavior) | [caldav-privatecomments.txt](https://github.com/apple/ccs-calendarserver/blob/master/doc/Extensions/caldav-privatecomments.txt) | No | Excluded: single-vendor server behavior (server auto-sends iTIP REPLYs); not a wire surface other servers implement, and only testable via a full scheduling round-trip |
| WebDAV-Push (`webdav-push` DAV token) | [draft-bitfire-webdav-push](https://datatracker.ietf.org/doc/draft-bitfire-webdav-push) | No (yet) | Excluded: still-active independent draft, not an RFC, and unlike the frozen documents above its wire format can still change with new revisions. Once it is published as an RFC (or otherwise frozen), add a section covering SUBSCRIBE/UNSUBSCRIBE, push registration with the VAPID key, and the `push-register` / `push` REPORT and property semantics |

## How it works

1. **Discovery** — `OPTIONS` reads the `DAV` header; `/.well-known` is probed;
   `current-user-principal` is resolved and queried for `calendar-home-set`,
   `addressbook-home-set`, schedule inbox/outbox URLs, etc. The result is a
   `Features` struct that gates every test group.
2. **Feature-gated groups** — a group runs only if its feature is advertised
   (`DAV` token or predicate); otherwise its cases report `SKIP (not advertised)`.
3. **Positive and negative cases** — positives assert spec-mandated status codes and
   properties; negatives assert malformed/unauthorized/invalid requests are rejected
   with the spec-mandated 4xx codes without corrupting state.
4. **Fixtures** — every case gets a per-run namespaced fixture set under the
   discovered home sets, guarded by a client-side path allow-list, and torn down
   with verification (404 checks) even on failure.

## Usage

```sh
# build / run
go build ./cmd/caldavtest
go run ./cmd/caldavtest -server https://dav.example.com -user alice -pass secret

# machine-readable report for CI
go run ./cmd/caldavtest -server ... -report junit -out report.xml

# sanitized run log (all HTTP exchanges, credentials redacted)
go run ./cmd/caldavtest -server ... -log-file run.log

# live results web UI (loopback only; non-loopback bind is refused)
go run ./cmd/caldavtest -server ... -webui -webui-addr 127.0.0.1:8080

# web UI only — configure everything in the browser, then tests start automatically
go run ./cmd/caldavtest -webui

# list all test/section IDs (no server needed)
go run ./cmd/caldavtest -list-tests

# run only selected tests by ID
go run ./cmd/caldavtest -server ... -only 0.1-options-dav-header,5.2-mkcalendar-creates
```

All flags have env equivalents (`CALDAVTEST_SERVER`, `CALDAVTEST_USER`,
`CALDAVTEST_PASS`, `CALDAVTEST_AUTH`):

| Flag | Default | Meaning |
|------|---------|---------|
| `-server` | — (required unless `-webui` without server) | Server base URL |
| `-user` / `-pass` | — (required unless `-webui` without user) | Credentials (falls back to `-netrc` / `~/.netrc` when unset) |
| `-pass-stdin` | `false` | Read the password from the first line of stdin |
| `-netrc` | `~/.netrc` if present | netrc file with `machine`/`login`/`password` entries |
| `-user2` / `-pass2` | — | Optional second account for multi-user ACL/proxy tests |
| `-auth` | `auto` | `auto`, `basic`, or `digest` (RFC 7616) |
| `-insecure` | `false` | Skip TLS verification (lab servers only) |
| `-req-timeout` | `30s` | Per-request timeout |
| `-timeout` | `30m` | Global run timeout |
| `-parallel` | `1` | Parallel test cases (fixture names are collision-free) |
| `-seed` | random | RNG seed for generated fixtures (recorded in reports) |
| `-report` / `-out` | `console` / stdout | `console`, `junit`, or `json` |
| `-log-file` | — | Sanitized run log file |
| `-webui` / `-webui-addr` | off / `127.0.0.1:8080` | Live web UI, loopback only. When started without `-server`/`-user`, the web UI opens a configuration form first; all settings can be entered there and the run starts on submit |
| `-list-tests` | `false` | List all test/section IDs and exit (no server required) |
| `-only` | — | Comma-separated test IDs to run (default: all) |
| `-well-known` | `true` | Probe `/.well-known` endpoints during discovery |
| `-files-home` | auto-detected | Path of a plain WebDAV area for the generic RFC 4918 cases (env `CALDAVTEST_FILES_HOME`). Discovery probes the calendar/address book homes and common file areas such as `/dav/file/<user>/`; when found it is preferred for plain-collection cases, otherwise they fall back to the calendar/address book home |

Exit codes: `0` all pass/skip, `1` failures, `2` usage/config error.
During a run, stderr shows a live progress bar (counts of pass/fail/skip/error);
with `-webui` the same progress is a stacked bar in the browser, together with the
per-case results table and `/results.json`.

## Repository layout

```
cmd/caldavtest/         CLI entrypoint (flags -> discovery -> run -> report)
assets/                 logo (embedded via go:embed, served by the web UI)
internal/
  config/               flags + env, validation (incl. loopback-only web UI)
  client/               HTTP transport: Basic/Digest auth, cookie jar, retries,
                        per-request NoRedirect/NoAuth, sanitized exchange log
  discovery/            OPTIONS/well-known/principal PROPFIND -> Features
  dav/                  typed multistatus model + all request-body builders
  ical/ vcard/          payload builders + RFC 5545/6350/6764 validators
  testdata/             embedded golden payloads (valid/invalid ics, vcf, iTIP)
  fixtures/             per-run namespaced fixtures, path guard, verified cleanup
  harness/              group/case runner, feature gating, P/N kinds, assertions
  groups/               roadmap sections as test groups (registration point)
  report/               console/junit/json, log file, web UI, CLI progress bar
docs/                   ROADMAP.md (test plan), FEATURES.md (implemented tests),
                        ARCHITECTURE.md (design)
```

## Development

```sh
go build ./... && go vet ./... && go test ./...   # all must pass
gofmt -l .                                          # must print nothing
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for how to add or extend test cases.
