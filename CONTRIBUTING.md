# Contributing to caldavtest

Guide for humans and AI coding assistants. Read [README.md](README.md) first,
then [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the design,
[docs/ROADMAP.md](docs/ROADMAP.md) for the test plan (sections 0–19), and
[docs/FEATURES.md](docs/FEATURES.md) for the existing case inventory, each
mapped to its case ID. Roadmap section 19 lists missing tests and existing
cases that must be tightened; inclusion in FEATURES.md alone does not establish
strict standards coverage.

## Rules of the road

- All code is Go. Use the standard library except `golang.org/x/text/unicode/norm` for RFC 7616 NFC credentials; no new dependencies without discussion.
- `go build ./...`, `go vet ./...`, `gofmt -l .`, and `go test ./...` must all
  pass before pushing.
- No code comments; keep code self-explanatory, docs in Markdown.
- Never commit credentials; the tester redacts auth headers from logs/reports.
- The web UI must only ever bind loopback (enforced in `internal/config`).
- Work happens on a `vibe/<slug>-<suffix>` branch with a draft PR; see the
  GitHub workflow (PRs via `gh pr create --draft --body-file`).

## Implementing a roadmap section

Each roadmap section maps to one file in `internal/groups/` (e.g. `caldav.go`
for section 5), registered from `groups.Register` in `groups.go`:

```go
func registerCalDAV(r *harness.Runner) {
    r.Register(harness.Group{Name: "caldav-core", Cases: []harness.Case{
        {
            ID: "5.11-put-valid-event", Group: "caldav-core", Kind: harness.Positive,
            Requires: []string{"calendar-access"},
            RequiresFunc: func(f *discovery.Features) bool { return f.CalendarHome != "" },
            Run: func(ctx context.Context, t *harness.T) error {
                cal := t.Fixtures.HomePath(t.Feats.CalendarHome, "cal")
                if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(cal, "/"), "t", "VEVENT"); err != nil {
                    return err
                }
                obj := strings.TrimPrefix(cal+"/ev.ics", "/")
                if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
                    return err
                }
                resp, err := t.Fixtures.GET(ctx, obj)
                if err != nil { return err }
                t.ExpectStatus(resp.Status, 200)
                t.ExpectBodyContains(resp.Body, "UID:valid-event-1@caldavtest.local")
                return nil
            },
        },
    }})
}
```

Conventions for cases:

- `ID` = roadmap number + short slug (e.g. `5.11-put-valid-event`), so failures
  map back to [docs/ROADMAP.md](docs/ROADMAP.md).
- Gate with `Requires` (DAV tokens) and/or `RequiresFunc` (any feature predicate:
  home sets, schedule URLs, jCal support, web UI presence).
- Use `t.Fixtures` for everything the case creates (MKCOL/MKCALENDAR/PUT/GET/
  DELETE/REPORT/Propfind/Request) so cleanup and the path guard apply
  automatically. Use `t.Client` only for requests that must not be guarded or
  tracked (e.g. unauthenticated 401 probes with `client.Request{NoAuth: true}`).
- Assert with `t.ExpectStatus` / `t.ExpectStatusIn` / `t.ExpectHeader` /
  `t.ExpectBodyContains` / `t.ExpectMultistatus` / `t.ExpectHref` /
  `t.ExpectResourcetype`; assertions record failures instead of aborting.
- For section 19 compliance cases, assert the exact status and named
  DAV/CS/CALDAV/CARDDAV precondition where the specification defines them.
  Where rejection is required but no unique status is assigned, require non-2xx
  with the named XML error when one is specified and record the actual status;
  do not invent a status or error element. Verify that negative
  requests cause no state change except specification-defined partial success,
  and demand atomic rollback only where normative. Handle RFC 7232's verified
  already-succeeded 2xx exception and validator restriction explicitly; never
  accept a generic 2xx for a required rejection. Report SHOULD-level checks
  separately from MUST-level failures and feature-gate MAY/optional behavior.
  Entries marked **Tighten** replace the older permissive case rather than
  duplicating it.
- PROPPATCH property-processing failures use 207 with failing propstat(s), commonly
  424 for dependent instructions; top-level 403 is for high-level rejection, not
  the default property-error shape. Compare payload semantics and decoded binary
  values rather than lexical storage or raw encoded bytes. Controlled DNS/Digest
  cases use injected resolver/transport fixtures so the suite still needs only a
  live server and credentials.
- Golden payloads live in `internal/testdata/data/...` and are loaded with
  `testdata.MustGet("...")`; generated payloads via `ical.EventAt` /
  `vcard.Card`. Add new golden files under `data/<format>/{valid,invalid}/` —
  one RFC violation per invalid file.
- Keep cases independent: each creates its own calendar/addressbook via
  `t.Fixtures.HomePath(...)`; never assume another case's fixtures.

## Testing the tester

- Unit tests live next to the code (`*_test.go`) and cover every helper.
- End-to-end tests of the framework itself use in-process fake servers
  (`httptest`); see `internal/groups/e2e_test.go` and
  `internal/discovery/discovery_test.go` for the pattern. Loopback only —
  never bind or dial non-loopback addresses in tests.
- Run everything: `go test -count=1 ./...`.

## Typical workflow

```sh
git checkout -b vibe/<slug>-<suffix>
# implement one roadmap section in internal/groups/<section>.go
# add/extend golden payloads if needed
go build ./... && go vet ./... && gofmt -l . && go test -count=1 ./...
git add <changed files> && git commit -m "Implement roadmap section N (<name>)"
git push -u origin <branch>
gh pr create --draft --head <branch> --title "..." --body-file /tmp/pr-body.md
```
