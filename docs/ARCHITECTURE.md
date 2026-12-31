# Tester Architecture

Design of the Go black-box test suite (`cmd/caldavtest` + `internal/*`). The suite
talks to a running CalDAV/CardDAV server over HTTP(S) only; it never touches server
internals, databases, or configuration files.

## Goals

1. **Black-box**: the server is reached only through its HTTP API with credentials.
2. **Feature-gated**: advertised capabilities and discovered principal/collection
   properties decide which cases run; inapplicable cases report `SKIP`.
3. **Non-destructive and repeatable**: each run creates namespaced fixtures, tracks
   them for cleanup, and verifies removal even after failures.
4. **Deterministic and debuggable**: seeded randomness, recorded seeds, sanitized
   exchanges, and machine-readable reports.

## Component map

```
cmd/caldavtest          CLI entrypoint: flags, wiring, exit code
internal/config         Flags and environment overrides, validation, secret handling
internal/client         HTTP transport: Basic/Digest auth, TLS options, timeouts,
                        retries, redirect/auth controls, request/response logging
internal/discovery      Feature detection -> Features struct gating all groups
internal/dav            WebDAV XML model, multistatus parsing, request-body builders
internal/ical           iCalendar/iTIP builders, parsing, and validation helpers
internal/vcard          vCard builders, parsing, and validation helpers
internal/fixtures       Namespaced fixture registry, path guard, verified cleanup
internal/harness        Group registry, gating, case runner, assertions, results
internal/groups         Registered test cases; groups.Register(runner)
internal/report         Console/JUnit/JSON reporters, sanitized logs, loopback web UI
internal/testdata       Embedded golden payloads under data/
```

Data flow: `config -> client -> discovery -> harness -> (fixtures, dav/ical/vcard) -> report`.
The module uses Go 1.23 and the existing `golang.org/x/text` dependency for RFC 7616
NFC credential handling.

## Execution model

- A **group** declares its feature requirements and registered cases. A case has an
  ID, positive/negative kind, and a Run function with this shape:

  ```go
  func(ctx context.Context, t *harness.T) error
  ```

- The runner schedules **cases** through a semaphore. The default is one concurrent
  case; `-parallel N` permits N concurrent cases. Fixture names are collision-free.
- The global run context applies to the run, and `-req-timeout` applies to each
  request. Fixture cleanup uses a fresh 15-second background context so cancellation
  of the run does not skip teardown.
- Assertion failures are recorded on `harness.T` and take precedence over a returned
  case error. `harness.ErrNotApplicable` and `fixtures.ErrUnsupported` produce
  `SKIP`; other case errors and recovered panics produce `ERROR`.
- Results are `PASS`, `FAIL`, `SKIP`, or `ERROR`. Any failure or error makes the run
  unsuccessful. Cleanup details are added to the case result, and a nominal `PASS`
  can become `ERROR` when teardown fails.

## Feature discovery (`internal/discovery`)

1. `OPTIONS` reads `DAV` and `Allow` tokens, including calendar/access, address book,
   ACL, DeltaV, proxy, synchronization, and DASL capabilities.
2. Discovery resolves `current-user-principal` through the configured root and
   well-known paths, then queries principal properties such as calendar/address-book
   home sets, scheduling Inbox/Outbox URLs, and calendar user addresses.
3. Collection PROPFINDs discover resource types, supported components and payload
   formats, scheduling properties, sync support, limits, and related features.
4. The resulting `Features` struct gates groups and supplies discovered URLs to
   fixtures and cases.

## Test data and fixtures

### Embedded and generated payloads

`internal/testdata/data` contains 21 embedded files across `ical`, `itip`, and
`vcard`. Tests access them through `testdata.MustGet` and enumerate them with
`testdata.List`; the embedded files are immutable. Generated payloads use the
`internal/ical` and `internal/vcard` helpers. XML request bodies are built by
`internal/dav` rather than stored as universal fixture manifests.

Round-trips compare parsed semantics where the format allows it, including decoded
binary values, rather than requiring identical lexical storage. Negative cases
assert only the rollback or partial success required by the governing specification.

### Fixture registry and request guard

The harness constructs fixture state with:

```go
fixtures.NewRun(cl, seed, allowedPrefixes)
```

`fixtures.Run` provides `MKCOL`, `MKCALENDAR`, `PUT`, `PUTGolden`, `GET`, `DELETE`,
`Request`, `RequestNoRedirect`, `Track`, `Propfind`, `Options`, `REPORT`, and
`Cleanup`. Cases normally use the harness-owned `t.Fixtures` value. `Track` registers
a created href; the allowed-prefix guard rejects unintended paths. Direct client use
is reserved for probes that intentionally need different authentication, redirect,
or tracking behavior.

Cleanup releases tracked locks, deletes tracked hrefs in reverse order, accepts
2xx/404 deletion results, and verifies absence with GET 404 and PROPFIND fallback.
It returns teardown details instead of silently ignoring leaks. There is no namespace
adoption or reuse mode: runs create and clean their own namespaced fixtures.

## Secrets and sanitization

Credentials come from flags, the documented environment overrides, netrc, or
`-pass-stdin`; they must never be committed or printed. Log and report sanitization
uses this sensitive-header expression:

```text
(?i)^(authorization|cookie|www-authenticate|proxy-authorization)$|(?i)(token|secret|api[-_]?key)
```

The web UI is loopback-only, and non-loopback listen addresses are refused.

## Reporting

- JSON reports contain `results` and `features` data for tooling.
- JUnit reports contain per-case `testcases` for CI.
- Console output prints results, discovered features, and a summary.
- Log files contain the seed, user, features, results, and sanitized HTTP exchanges.
- The loopback web UI exposes live progress and results without providing a public
  listener.

Reports do not embed credentials or a universal fixture manifest.

## Client retries and failure handling

The client supports Basic and Digest authentication, not bearer authentication.
Transport errors and HTTP 503 are retried up to three times with linear 500 ms
backoff; other HTTP statuses are returned to the case. HTTP 429 honors `Retry-After`
for up to five retries with waits no greater than 90 seconds unless the request sets
`NoThrottleRetry`.

Each case recovers from panics so one case does not terminate the process. The global
watchdog bounds the run, while the fresh cleanup context still allows tracked
fixtures to be removed and teardown failures to be reported.
