# AGENTS.md — rdns-lookup

## What this is

A CLI and local MCP server that queries the free DNS index at [ip.thc.org](https://ip.thc.org) for the relationships around an IP or a domain: the domains associated with an address or octet-boundary block (`rdns`), the subdomains of a domain (`subdomains`), and the domains that CNAME to a domain (`cnames`). THC publishes roughly 6 billion records for free; the monthly bulk dump is 47GB compressed / 72GB uncompressed parquet, which is why this is an API client with a cache rather than a local dataset.

**The name is a compromise and the semantics matter.** Upstream calls its main endpoint "reverse DNS", but it is not PTR — it aggregates PTR names, domains whose A records point at the address, and Certificate Transparency names. `1.1.1.1` has one PTR record and 83,216 index records. Every user-facing surface (usage text, both READMEs, `internal/mcp/usage.md`, the MCP `instructions`) states this explicitly, because a user who assumes PTR will misread every result. The sibling `doh-lookup` is the tool for the authoritative single name.

Because only a third-party index is read, **no packet reaches the target under investigation** — the exact inverse of `doh-lookup`, and the reason this belongs early in a triage. Input is validated before any network I/O. Zero credentials (upstream has no authentication mechanism at all) and no third-party dependencies. The relationship-breadth member of the cybersecurity-series lookup family alongside `asn-lookup`, `whois-lookup`, `abuse-lookup`, `tor-exit-lookup`, `icloud-relay-lookup`, `mac-lookup`, `doh-lookup`, and `urlscan-lookup`.

## Build & test

```bash
make build   # → dist/rdns-lookup  (NEVER `go build` directly — it drops the binary in the repo root)
make test    # go test -race -cover ./...   (fully offline)
make e2e     # live tests against the real API (network required)
make check   # lint + test + build-all
make vuln            # govulncheck over the build; `make package` runs it first and stops on a finding
make verify-release  # gate: notarized, fresh, runs at this version, clean linux archives (run before upload)
```

Go 1.27.4. No third-party dependencies: the standard library, plus the organization's modules `github.com/nlink-jp/mcp` for the MCP protocol (organization ADR-030; ADR-0001) and `github.com/nlink-jp/mcptool` for the tool conventions (organization ADR-031; ADR-0002). Other shared code (the release scripts, `parseTOML`, `writeAtomic`, `internal/idn`) is vendored from sibling projects rather than imported, matching the series.

## Tests

Offline suite: an injected `thc.Doer` / `engine.Fetcher` for unit tests, plus an `httptest.Server` reached through `RDNS_LOOKUP_BASE_URL` for `internal/app` integration tests that exercise the whole flags → config → engine → thc → output path. Every test `t.Setenv`s `XDG_CONFIG_HOME` and the cache dir so the suite never touches real state, and points `RDNS_LOOKUP_BASE_URL` at an unreachable address where no request should happen at all.

Coverage: 72–96% per package, all ten packages tested. `internal/mcp/usage_test.go` holds three meta-tests that pin `usage.md` to the code — every tool name, every tool argument, and every error code must appear in the manual — because the manual is what an agent reads before its first call.

Live suite (`make e2e`, network required, excluded from `go test ./...` by the `e2e` build tag): 11 tagged Go tests in `e2e/live_test.go` plus 17 binary-level checks in `scripts/e2e.sh`. Both isolate the cache and `XDG_CONFIG_HOME` in a tempdir so a stale entry cannot mask a regression. Together they spend at most about 30 requests of upstream's 250-burst budget (fewer since the `all:true` file-spill check went); **keep it that way** — small `--limit` values everywhere except the checks where a large result is the point.

`TestLiveCSVAndJSONFacesAgree` is the one to care about. It queries the same address through both upstream faces and compares every enrichment field record by record. A mock can only prove we parse bytes we wrote ourselves; this proves the positional CSV mapping matches reality, and it is what will catch upstream changing its column order. `TestLiveUpstreamStillRejectsNonOctetBoundary` plays the same role for our local `/25` restriction, asking upstream directly so a change on their side surfaces as a test failure rather than as docs drifting from reality.

## Layout

```
main.go                      Entry point; 23 lines, delegates to internal/app
internal/query/              Input validation gate — IP / octet-boundary CIDR / domain
internal/idn/                RFC 3492 punycode (vendored from doh-lookup)
internal/thc/                Upstream client: 3 JSON endpoints + 3 CSV endpoints
internal/cache/              Fixed-TTL JSON-file cache, atomic writes
internal/config/             Sectioned-TOML subset + RDNS_LOOKUP_* env
internal/engine/             Shared core: route selection, cache, dedup, truncation, pacing
internal/app/                CLI shell: subcommand dispatch, flags, text/JSON rendering
internal/mcp/                MCP tools on nlink-jp/mcptool (protocol: nlink-jp/mcp, both eras; ADR-0001, ADR-0002) + embedded usage.md; codes.go holds the error codes
```

## Key design decisions

- **Three subcommands, not one with auto-detection.** `doh-lookup` classifies its input and picks a lookup, but that cannot work here: given a domain, there is no way to tell whether the question is "enumerate subdomains" or "reverse CNAME lookup". Splitting by question removes the ambiguity. Reversing this would require a `--mode` flag on every invocation.
- **The JSON/CSV asymmetry is hidden in the engine.** The JSON face paginates but **silently caps `limit` at 100** (asking for 5000 returns 100, with no error); the CSV face returns up to 50,000 rows in one request and **cannot paginate**. `engine.fetch` picks the face from the requested count. Callers think only about record counts; the face that answered is reported as provenance. Leaking this choice into the CLI would make every caller re-derive it.
- **50,000 is a hard ceiling and truncation is always explicit.** Walking past the CSV limit through JSON pagination would take hundreds of requests at 0.5 req/sec. So `--all` stops there, and every result carries `matching_records` next to the retrieved count plus a `TRUNCATED` marker and a note. Silently returning a capped set is the failure mode this design exists to prevent.
- **Deduplication on by default.** Upstream emits the same `(domain, ip_address)` twice — once with an empty `tld`, once populated — for roughly 15% of rows on a `/24`. The richer variant survives so no field is lost, and the removed count is reported so the number is never mysterious.
- **Filters are refused on block queries.** Upstream accepts `tld`/`apex_domain` with a block and then ignores them, returning the unfiltered set. Passing them through would mean a caller believes they filtered when they did not, so `engine.LookupRDNS` errors instead. A `tld` that cannot be a top-level domain is refused too, and a Unicode one is sent as its A-label (`query.CanonicalTLDs`, the same encoder a domain target goes through): sent, it comes back as `count: 0`, which reads as a real "nothing indexed". A negative `limit` is refused rather than read as the default.
- **Courtesy to a free service is in the code, not just the docs.** Upstream returns `"Free Service!, Do not abuse"` on every response. Hence the 24-hour cache TTL, the 100-record default, the `--all` ceiling, no retries, and `engine.pace` waiting for replenishment when `x-ratelimit-remaining` drops below `MinRemaining`. Do not "optimize" these away.
- **Single-source dependence is accepted, not abstracted.** No other provider publishes a comparable free dataset, so there is nothing to swap in; a provider abstraction would be dead weight. The dependence is stated in both READMEs and `usage.md` instead. Same trade-off as `urlscan-lookup` with urlscan.io.
- **The engine is the only clock reader** (`Engine.Now`) and `Engine.Sleep` is injected, which is what makes caching and rate-limit pacing deterministic in tests.
- **Fixed-TTL cache, not per-entry expiry.** Unlike `doh-lookup`, which honors each record's own DNS TTL, this upstream carries no freshness of its own, so the store records `fetched_at_unix` and the TTL is applied at read time — changing `ttl_hours` in config takes effect on entries already on disk.
- **Every tool schema is closed and mcptool enforces it.** `closeSchemas` sets `additionalProperties: false` on every tool's top-level schema as one pass over the finished list (organization ADR-021 §10), so a tool added later cannot forget it; `mcptool.Add` refuses to register an open schema or one whose names are not the argument struct's. mcptool decodes every call before the handler runs: an undeclared name (in any other case too) or a wrong type is `invalid_arguments` naming it, and nothing runs (ADR-0002). A misspelled `limit` used to fall back to the default while the result read as the bounded set asked for, and `limit` is this server's only bound on a response.
- **Each lookup tool decodes its own argument struct** (`rdnsArgs` / `subdomainsArgs` / `cnamesArgs`, sharing an embedded `commonArgs`). They were one union struct, which with strict decoding would have kept a hole the schemas do not have: `ip_address` sent to `lookup_subdomains` decodes into a declared field, so decoding accepts it and the tool ignores it. Add a new argument to the tool that declares it, not to `commonArgs`, unless all three take it. Do not merge them back.

## Gotchas

- **The MCP protocol is nlink-jp/mcp's, the tool conventions nlink-jp/mcptool's**
  (ADR-0001, ADR-0002; organization ADR-030, ADR-031). `internal/mcp` never
  handles `initialize` or decodes arguments itself: `New` registers
  `toolsList()` with `mcptool.Add` / `AddNoArgs`, and `cmdMCP` runs it with
  `serve.Run`. An argument error is `invalid_arguments` naming the argument —
  the engine says which argument it refused (`engine.ArgError`: target, tld,
  apex, limit) and `lookup` only maps that to the argument's name. Do not
  copy an engine check into the handler: two copies let the CLI and MCP drift
  apart. Tests run on
  `mcptool/tooltest` (`clienttest_test.go`: `open`, `call`, `toolErr`, `drive`
  for request lines, the probe matrix, the schema contract); compare codes
  and messages whole — `invalid_arguments` contains `invalid_argument` — and
  an engine's message against the engine's own error.

- **The upstream CSV header is rotated by one column.** It declares `ipAddress,apexDomain,subdomain,tld,country,city,asn,organization` while a row actually arrives as `apexDomain,subdomain,tld,country,city,asn,organization,ipAddress` — the IP is **last**, not first. Trusting the header mislabels every single field. Every CSV request therefore pins `hide_header=true` and rows are mapped positionally through `thc.csvColumns`. `TestParseCSVCorrectsRotatedHeader` guards this with real captured bytes; **never** change that mapping without re-verifying against the JSON face for the same query.
- **`matching_records: 0` means unknown, not none.** Upstream says so in a comment for very large blocks, and the CSV face reports no total at all. Code must read `Count` for what is held and treat 0 as "could not count".
- **Upstream's documented subdomains key is wrong.** The docs say `subdomains`; every real response uses `domains`. The observed name is what `internal/thc` decodes.
- **CIDR blocks must sit on an octet boundary.** `/8`, `/16`, `/24`, `/32` work; `/25` and `/29` return HTTP 406 `{"status":"error","error":"invalid ip"}`. `query.ClassifyAddress` rejects them locally with an explanation. A `/32` is canonicalized to the bare address so it shares a cache entry and counts as a single address for filter purposes.
- **Errors can arrive with HTTP 200.** An `{"status":"error","error":...}` envelope appears on 200 as well as 406, and the CSV face returns that JSON envelope despite the `text/csv` Accept. `internal/thc` checks both.
- **A zero `RateLimit.Remaining` is not the same as unknown.** `RateLimit{Limit:-1,Remaining:-1}` means upstream said nothing; `engine.fetch` must seed the result with that, or `pace` reads the zero value as "exhausted" and sleeps ~42s before the very first request of every lookup. This was a real bug caught by `TestPaceSkipsWhenBudgetHealthy`.
- **IPv6 returns 200 with zero records.** Not an error, just no data upstream. Do not turn it into one.
- **Exit-code contract:** `0` records found / `1` nothing indexed anywhere (a real answer) / `2` operational error. A partial failure across bulk targets still prints the successful results and then returns `2`.
- **Status:** RFP complete (`docs/{en,ja}/`), Phase 1 (core CLI) and Phase 2 (MCP) implemented and tested, offline and live suites green (`make test`, `make e2e`). Phase 3 remains: not yet pushed to GitHub, not added as a cybersecurity-series submodule, and no release.

## Roadmap (post-scaffold)

- Subdomain-takeover detection: resolve each `subdomains` result and flag CNAME targets that return NXDOMAIN. Deliberately left out of v1 — the composition currently belongs in the user's pipeline, and building it in would mean this tool starts touching targets.
- Certificate Transparency daily dumps (`cs2.ip.thc.org`, ~400MB gz/day) are explicitly out of scope: bulk data, not an API, and a different problem domain.
