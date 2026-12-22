# Tester Architecture

Design of the Go black-box test suite (`cmd/caldavtest` + `internal/*`). The suite
talks to a running CalDAV/CardDAV server over HTTP(S) only; it never touches server
internals, databases, or config files.

## Goals

1. **Black-box**: server is reached only through its HTTP API with credentials.
2. **Feature-gated**: advertised capabilities (DAV header, principal/collection
   PROPFIND, Accept negotiation) decide which test groups run; everything else
   reports `SKIP (not advertised)`.
3. **Non-destructive & repeatable**: every run creates its own namespaced fixtures,
   cleans them up even on failure, and leaves the server as it found it.
4. **Deterministic & debuggable**: seeded randomness, recorded requests/responses
   (sanitized), machine-readable reports.

## Component map

```
cmd/caldavtest          CLI entrypoint: flags, wiring, exit code
internal/config         Flags + env (CALDAVTEST_*), validation, secret handling
internal/client         HTTP transport: auth (Basic/Digest/bearer), TLS options,
                        timeouts, retry-with-backoff on 5xx, request/response log
internal/discovery      Feature detection -> Features struct gating all groups
internal/dav            WebDAV XML model: multistatus, PROPFIND/PROPPATCH bodies,
                        REPORT builders (calendar-query, addressbook-query,
                        sync-collection, free-busy-query, basicsearch, ACL...)
internal/ical           iCalendar/iTIP model, parse+serialize, RFC 5545/5546
                        validation helpers (CRLF, folding, required props)
internal/vcard          vCard 3.0/4.0 model, parse+serialize, RFC 2426/6350 checks
internal/fixtures       Test-data management (see below)
internal/harness        Runner: group registry, gating (Requires/RequiresFunc),
                        P/N execution, fixtures lifecycle, result collection,
                        panic recovery per test, OnResult progress callback
internal/groups         Roadmap sections as test groups; groups.Register(runner)
internal/report         Reporters: console, JUnit XML, JSON; sanitized log file;
                        loopback web UI; CLI progress bar; secret redaction
internal/testdata       Embedded golden payloads (go:embed) under data/
```

Data flow: `config -> client -> discovery -> harness -> (fixtures, dav/ical/vcard) -> report`.

## Execution model

- **Groups** implement roadmap sections 0–18 and completed section 19 strict
  cases; unimplemented section 19 rows remain the audit backlog. Each group declares its `Requires`
  (feature predicate over `Features`) and a list of test cases.
- A **test case** is a struct: ID, kind (P/N), fixture dependencies, and a
  `func(t *T, ctx *Context) error` where `T` exposes assertion helpers
  (`ExpectStatus`, `ExpectProp`, `ExpectMultistatus`, …) that record failures
  instead of aborting, so one case reports all violated expectations.
- **Results**: `PASS`, `FAIL`, `SKIP (not advertised)`, `ERROR` (unexpected
  transport/panic). Exit code is non-zero if any FAIL/ERROR.
- **Ordering**: groups run sequentially by default (predictable server load).
  `--parallel N` runs independent groups concurrently; every fixture name embeds
  the test ID, so parallel runs cannot collide.
- **Timeouts**: per-request timeout (default 30s), per-group timeout, global run
  timeout; a hung request fails the case, not the run.

## Feature discovery (`internal/discovery`)

1. `OPTIONS /` → parse `DAV` tokens (compliance classes, `calendar-access`,
   `addressbook`, `acl`, `version-control`/`checkout`/`checkin`, `calendar-proxy`,
   `sync-collection`, DASL grammar tokens) and `Allow`.
2. Resolve `current-user-principal` (`.well-known/caldav|carddav` → `OPTIONS` →
   PROPFIND, or authenticated root PROPFIND), then PROPFIND the principal for
   `calendar-home-set`, `addressbook-home-set`, `schedule-inbox-URL`,
   `schedule-outbox-URL`, `principal-collection-set`, `acl-restrictions`,
   `calendar-user-address-set`.
3. PROPFIND home sets Depth:1 → per-collection `resourcetype`,
   `supported-calendar-component-set`, `supported-calendar-data`,
   `supported-address-data`, `max-resource-size`, `min/max-date-time`,
   `max-instances`, `calendar-timezone`.
4. Probe content negotiation (`Accept: application/calendar+json`,
   `application/vcard+xml`) for section 15.

The result is an immutable `Features` struct; groups read only from it.

## Test data & fixtures (`internal/fixtures`) — the core design

Test data comes from three layers, chosen by what the test needs:

### 1. Static golden payloads (embedded)

`internal/testdata/data/` is embedded with `go:embed` and versioned in git
(accessed via `testdata.MustGet("ical/valid/event.ics")` etc.):

- `data/ical/valid/*.ics` — valid VEVENT/VTODO, recurring events.
- `data/ical/invalid/*.ics` — each file violates exactly one RFC 5545 rule
  (bare LF, >75-octet unfolded line, missing UID, DTEND+DURATION, …) so
  failures map to a known cause.
- `data/vcard/valid|invalid/*.vcf` — vCard 3.0/4.0, one file per RFC 2426/6350
  violation.
- `data/itip/valid|invalid/*.ics` — iTIP REQUEST per RFC 5546 method tables.

Request-body XML (PROPFIND/REPORT filters) is built by `internal/dav` builders,
not stored as files. Static payloads are immutable; tests never write into the
embedded FS.

### 2. Generative fixtures (per run)

Anything that must be unique or server-assigned is generated with a **seeded**
RNG (seed from `--seed`, random if unset; the seed is printed and stored in the
report so any run is reproducible):

- Run ID: `run-<UTC timestamp>-<random hex>-<counter>` (the atomic counter makes
  parallel per-case runs collision-free); every created collection/resource
  name embeds it, e.g. `caldavtest-<runid>-cal-basic/`, `event-<n>.ics`.
- UID/DTSTAMP values for generated iCalendar: `UID: <uuid>@caldavtest.local`.
- Random-but-seeded property values (summaries, emails) for search/filter tests.

### 3. Fixture registry & lifecycle

Every test case declares the fixtures it needs by builder functions:

```go
fx := fixtures.New(t, client, runID)
cal := fx.MustMKCALENDAR("cal-basic")          // creates, registers for cleanup
evt := fx.MustPUTEvent(cal, "event-1.ics", ical.ValidEvent) // PUT golden payload
defer fx.Cleanup()                              // always runs, even on failure/panic
```

- The registry records every created href (collections and resources) in order.
- `Cleanup()` deletes in reverse order (children before parents), tolerates
  already-missing resources, and **verifies** each DELETE returned 204/404 and a
  follow-up GET returns 404. Cleanup failures are reported as `TEARDOWN-FAIL`
  and fail the run, so leaks are visible instead of silent.
- **Isolation guarantee**: the suite only ever touches paths under its own
  `caldavtest-<runid>-*` namespaces inside the discovered home sets. It refuses
  to run with `--root /` targeting pre-existing user collections; destructive
  cases (DELETE of a fixture) only delete fixtures the run created. A guard in
  the client rejects any request whose path does not start with an allowed
  prefix (home-set or fixture namespace).
- **Precondition**: before the run, the harness asserts the namespace prefix is
  absent (PROPFIND → 404); if present (leftover from a killed run), it either
  adopts and cleans it (`--reuse-namespace`) or aborts, so reruns never delete
  another run's data.

### Data flow for a test case

```
declare fixtures -> build requests from golden/golden+generated data
-> send via client (logged, sanitized) -> assert on status/XML/payload
-> fixtures stay registered -> Cleanup() at group end
```

### Payload handling rules

- iCalendar/vCard payloads are read from `testdata/`, optionally templated
  (e.g. `{{UID}}`, `{{DTSTART}}` placeholders) with seeded values, then serialized
  with CRLF endings by `internal/ical`/`internal/vcard` — never hand-concatenated.
- Negative payloads are used verbatim from `testdata/*/invalid/` so the exact
  violation is reviewable in git.
- Large/binary payloads (PHOTO, ATTACH) are generated byte-slices of configured
  size (default small; `--size-large` for max-resource-size boundary tests), with
  hashes recorded for decoded-binary identity assertions. Calendar/contact
  round-trips compare parsed semantics rather than lexical storage or raw encoded
  bytes; negative cases verify only the rollback or partial success that the
  governing specification defines.

## Secrets & sanitization

- Credentials come from flags or env (`CALDAVTEST_USER`/`CALDAVTEST_PASS` or a
  `--netrc` file); never committed, never printed. `--pass-stdin` supported.
- The request/response log and all reports pass through a redactor that strips
  `Authorization`, `Cookie`, `WWW-Authenticate` values, and any header whose
  name matches `*token*|*secret*|*key*` before writing to disk.
- Reports contain no credentials; fixture names contain only the run ID.

## Reporting

- Console: per-group summary with P/N/SKIP counts and failure details.
- JUnit XML (`-report junit -out report.xml`) for CI; JSON for tooling.
- Each report embeds: config (minus secrets), `Features` discovered, seed, run ID,
  fixture manifest (created/deleted), and per-case sanitized request/response.

## Error handling & robustness of the tester itself

- Per-case `recover()`: a panic fails that case only.
- Transport errors are retried with exponential backoff (max 3) only on
  connection errors and 5xx; 4xx are never retried.
- XML parsing is XXE-hardened (the tester parses server responses too).
- Global watchdog: if the whole run exceeds `--timeout`, remaining groups are
  marked `ERROR (timeout)`, cleanup still runs, exit code non-zero.

## Build & layout

```
cmd/caldavtest/            CLI entrypoint
assets/                    logo.svg (embedded, served by the web UI)
internal/
  config/                  flags + env, validation (loopback-only web UI addr)
  client/                  HTTP transport: Basic/Digest auth, cookie jar, retries,
                           NoRedirect/NoAuth per request, exchange log
  discovery/               OPTIONS/well-known/principal -> Features
  dav/                     typed multistatus + request-body builders
  ical/ vcard/             payload builders + validators
  testdata/                embedded golden payloads under data/
  fixtures/                per-run namespaced fixtures, path guard, verified cleanup
  harness/                 runner, gating (Requires/RequiresFunc), P/N, assertions
  groups/                  roadmap sections as test groups (groups.Register)
  report/                  console/junit/json, log file, web UI, CLI progress bar
go.mod                     module caldavtest; stdlib plus x/text/unicode/norm for RFC 7616 NFC credentials
```
