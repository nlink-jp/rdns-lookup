# ADR-0002: The tool conventions come from nlink-jp/mcptool

| Field | Value |
|-------|-------|
| Status | **Accepted** (2026-11-29) |
| Date | 2026-11-29 |
| Binds | rdns-lookup |
| Decision makers | nlink-jp maintainers |
| Triggered by | Organization ADR-031 (the MCP tool conventions live in one module, and the servers stop copying them). Issue nlink-jp/rdns-lookup#2 |

## Context

ADR-0001 moved the protocol layer onto nlink-jp/mcp. The conventions above it stayed copied into this repository:
- the shell in `internal/mcp/server.go` (`toolResult`, `textResult`, the dispatch), with `errorResult` and `jsonResult`;
- `decodeArgs` and `argNames`;
- the serving hooks (`notifyContext`, `mcpStdin`, `mcpStdout`);
- the tests of the three probe clients and of a client over a pipe.

rdns-lookup is in family B (lookups with structured errors); its reference is shodan-lookup (its ADR-0002).

## Decision

Follow mcptool's migration policy (`docs/en/migration.md`, up to v0.1.5). What applies here:

1. **Registering the tools (policy §2.1)**:
   - `lookup_rdns`, `lookup_subdomains` and `lookup_cnames` are registered with `mcptool.Add`, each over its own struct of arguments (embedding the shared `commonArgs`); mcptool's registration promotes embedded fields.
   - `get_usage` and `cache_status` are registered with `AddNoArgs`. Their schemas carry an empty `properties: {}`, kept as they are.
   - The schema and the struct name the same set (registration checks it).
2. **Handlers and errors (policy §2.2)**: the argument errors move from today's `invalid_input` to mcptool's two codes (the operator's decision, 2026-11-28).

| Failure | Today's code | From now on | details |
|---|---|---|---|
| The target (`ip_address`, `domain`, `target_domain`) left out or `null` | `invalid_input` | `missing_argument` (mcptool) | `argument: <the target's name>` |
| The target blank, or failing validation (a `/25` block, an IP given as `domain`, …) | `invalid_input` | `invalid_arguments` | `argument: <the target's name>` |
| `tld` or `apex_domain` with a block | `invalid_input` | `invalid_arguments` | `argument: "tld"` (`"apex_domain"` without `tld`) |
| `apex_domain` not a domain | `invalid_input` | `invalid_arguments` | `argument: "apex_domain"` |
| The index refused the target | `invalid_input` | `invalid_arguments` | `argument: <the target's name>` |
| An unknown name or a wrong type | `invalid_input` | `invalid_arguments` (mcptool) | `argument: <name>` |
| The index's budget is spent | `rate_limited` | `rate_limited` (as today) | — |
| The query failed | `network_error` | `network_error` (as today) | — |
| A result that cannot be encoded | `network_error` | `internal_error` (mcptool) | — |

   - The messages are today's, the engine's checks' included. A call without its target is refused by mcptool, so its message changes from `provide '…'` to mcptool's `missing required argument "…"` (a blank target keeps today's).
   - The engine runs the target, `tld`, `apex_domain` and `limit` checks and says which argument it refused with `engine.ArgError` (the message stays the check's own). The handler only turns that into the argument's name and copies no check, so the CLI and MCP go through one check and cannot come to differ in what they accept or how they word it.
   - The shell e2e's (`scripts/e2e.sh`) two checks of `unknown field` and `invalid_input` become `unknown argument` and `invalid_arguments` in the same commit (policy §3). The e2e queries ip.thc.org, so it is not run.
3. **Serving (policy §2.3)**: `cmdMCP` builds the server with `mcp.New(e, cfg, version)` and runs it with `serve.Run`. `notifyContext`, `mcpStdin` and `mcpStdout` go; the signal test uses the `serve.NotifyContext` hook, and the streams go in through `serve.Options`. mcptool's default options (`Workers` 1, `QueueDepth` 256, a logger of Warn and above to stderr) are today's values (ADR-0001's decision 2). A cancelled `lookup` still runs to its end and its answer is dropped, as ADR-0001's decision 5 has it (the engine takes no context).
4. **Tests (policy §5)**:
   - The tool tests run on `tooltest`. The tests written as hand-made request lines stay, over a helper (`drive`) that turns each line into a call of a `tooltest` client.
   - One `tooltest.ProbeMatrix` and one `tooltest.SchemaContract` (no tool returns a path).
   - The test of arguments that are not an object goes (nlink-jp/mcp tests it).
   - Before and after are compared with `mcpsnap` (the before is v0.4.0; every call it sends is refused at decoding, so the index is not asked).
5. **Dependency**: add `github.com/nlink-jp/mcptool` v0.1.5 (the floor is v0.1.1; ADR-031 §3).
6. **Version**: a minor bump (v0.5.0).

## What a client sees change (from mcptool's detailed design §5.1)

- The value's JSON is one line (no more indentation). The values are the same.
- `<`, `>` and `&` arrive unescaped in result values: the index's domain names and the `raw` answers carry them as they are, not as `\u003c`, `\u003e` or `\u0026`. So do error messages: those that quote the caller's text (a bad `apex_domain` or target), the index's error body in a `network_error` message (up to 200 characters of third-party text, sometimes an HTML error page), and the request URL of the CSV route (`?hide_header=true&limit=…`, which always contains `&`). The echoed target is the validated canonical form and cannot hold `<`, `>` or `&`. The values are the same.
- The argument errors' codes are as in the table above, with the name in `details.argument`; an unknown name or a wrong type is worded `unknown argument "…"` / `argument "…" must be …`.
- With several problems in one call, the first one reported may change (unknown → missing → type).
- A result that cannot be encoded (none of today's results can fail to) is mcptool's `internal_error`, not `network_error` with `encode result: …`.
- The manual's (`usage.md`) recovery table is rewritten with the codes above.

These changes share one commit: each follows from swapping the shell for mcptool, and none can be had without the others.

## Defects found (closed by the migration)

- A result that could not be encoded was coded `network_error` (one of policy §4's "wrong code for a failure to write the result").
- A `tld` or `apex_domain` error on a block came back as the same `invalid_input` as a bad target, so the caller could not tell which argument was at fault (2 above).
- A `tld` that cannot be a top-level domain (a character it cannot hold, all digits) was sent to the index and came back as `count: 0`, which cannot be told from a real "nothing indexed". It is now refused before anything is sent, naming `tld` (the `fix:` commit; the CLI exits 2). A Unicode TLD such as `рф` is sent as its A-label (`xn--p1ai`), through the encoder a domain target goes through (the independent pass found it refused at first).
- A negative `limit` meant the default of 100 without a word. It is now refused, naming `limit` (the same commit).
- `apex_domain` was checked as a domain and then sent as typed, so a Unicode name or one with a trailing dot could only come back as `count: 0`. It is now sent in the canonical form a domain target gets (punycode, lowercase, no trailing dot) (a `fix:` commit; found by the independent pass).
- Two different filter sets shared one cache entry: the TLD list was joined with `-` and the key's parts with `_`, both characters a label may hold (`["com-org"]` and `["com","org"]`, for one). The list is now joined with `,`, and a key whose parts hold `_` is built from the parts as a list (the `fix(cache)` commit; entries for a lookup with one TLD or none and no `_` in its target, TLD or apex keep their names and are found; the others — several TLDs, a `_` anywhere, a TLD or apex written with a trailing dot, a key that was already hashed — are fetched again).

## Consequences

- `internal/mcp` keeps only the tools, their schemas and the list of codes.
- A defect in a convention is fixed once in mcptool and reaches this server by a floor raise.

## Alternatives considered

| Option | Why not |
|---|---|
| Keep the shell and call mcptool inside it | The copy stays, and ADR-031 §6's check (no `ToolServer` built outside mcptool) fails |
| Let the engine return the filter errors and tell the argument by wording | Wording changes; an engine error that carries the argument's name says which without reading the wording |
| Let the handler run the engine's checks before the engine | Two copies of one check; fixing one leaves the CLI and MCP apart (found by the independent pass) |

## References

- Organization ADR-031, ADR-030, ADR-021 §4
- nlink-jp/mcptool v0.1.5: `docs/en/migration.md`, `docs/en/design.md` §5.1
- ADR-0001, shodan-lookup's ADR-0002
- Issue nlink-jp/rdns-lookup#2
