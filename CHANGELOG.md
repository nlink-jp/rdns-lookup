# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.5.1] - 2026-12-31

### Fixed

- Release archives no longer contain the absolute paths of the machine that built
  them (`go build -trimpath`), and `make verify-release` refuses an
  archive that does.
- Linux archives record `root:root` as the owner of every file. They named the
  account that built them.
- Built with Go 1.27.5, which `go.mod` now requires (it was 1.27.4). The
  published binaries were built with Go 1.27.4, whose standard library has
  GO-2026-7038, GO-2026-7049, GO-2026-7051 and GO-2026-7052.

## [0.5.0] - 2026-11-29

### Changed

- **The MCP tools run on the organization's tool-conventions module,
  nlink-jp/mcptool** (ADR-0002, organization ADR-031): arguments are decoded
  before a tool runs and the server is run by mcptool's `serve.Run`. What a
  client sees:
  - **Argument errors have mcptool's two codes**: a target (`ip_address`,
    `domain`, `target_domain`) left out (or `null`) is `missing_argument`; a
    blank or invalid target, a filter combined with a block, a bad
    `apex_domain`, an unknown argument or a wrong type is `invalid_arguments`
    — in place of `invalid_input`. `details.argument` names the argument
    (`tld` or `apex_domain` for a filter error); the messages are today's,
    except that a missing target is worded `missing required argument "…"`
    and an unknown or wrong-typed argument `unknown argument "…"` /
    `argument "…" must be …`. `rate_limited` and `network_error` stay.
  - Results are JSON on one line (no indentation), and `<`, `>` and `&` arrive
    unescaped in result values (the index's domain names, `raw`) and in error
    messages: those that quote the caller's text (a bad `apex_domain` or
    target), and a `network_error`, which carries the index's error body and
    the CSV route's request URL (always holding `&`). The values are the same.
  - With several problems in one call, the first one reported may change
    (unknown → missing → type).

### Fixed

- A result that could not be encoded was coded `network_error`; it is
  `internal_error`.
- **A `tld` that cannot be a top-level domain is refused**, naming `tld`
  (CLI: exit 2). It used to be sent upstream and come back as `count: 0`,
  which reads like a real "nothing indexed". An entry with a character
  outside letters, digits, `-` and `_`, or an all-numeric one, is refused; a
  multi-label suffix such as `co.uk` is accepted as before. A Unicode TLD
  such as `рф` is now sent in its punycode form (`xn--p1ai`), as a domain
  target always was, and a trailing dot is dropped as a leading one was.
- **`apex_domain` is sent in its canonical form.** It was checked as a domain
  and then sent as typed, so a Unicode apex (`пример.рф`) or one with a
  trailing dot could only come back as `count: 0`. It is now sent as a
  domain target is: the punycode form, lowercase, without the trailing dot.
- **Two different filter sets no longer share a cache entry.** The TLD list
  was joined with `-` and the key's parts with `_`, both of which a label may
  hold, so `tld: ["com-org"]` and `tld: ["com", "org"]` (or a `_` moved
  between `tld` and `apex_domain`) read each other's answer. The list is now
  joined with `,`, and a key whose parts hold `_` is hashed from its parts.
  Entries cached for a lookup with one TLD or none, and no `_` in its target,
  TLD or apex, keep their names and are still found; the others (several
  TLDs, a `_` anywhere, a TLD or apex written with a trailing dot, a key that
  was already hashed) are fetched again, and are still counted and cleared.
- **A negative `limit` is refused**, naming `limit` (CLI `--limit`: exit 2).
  It used to mean the default of 100 without a word. `0` still means the
  default.

## [0.4.0] - 2026-11-28

### Added

- **The MCP server speaks both eras of the protocol** (ADR-0001): the
  2026-07-28 revision, whose clients probe with `server/discover`, as well as
  the earlier `initialize` handshake (2025-11-25, 2025-06-18, 2024-11-05). The
  protocol layer is now the organization's shared module nlink-jp/mcp
  (organization ADR-030); the tools, their arguments and their results are
  unchanged.

### Changed

- Protocol details now follow the module:
  - `tools/list`, `tools/call` and unknown methods before `initialize` are
    refused with -32602 (an unknown method was -32601);
  - `arguments` that is not an object is refused with -32602 before reaching
    the tool;
  - a request with `"id":null`, or without `"jsonrpc":"2.0"`, gets -32600;
  - messages are read one per line (up to 16 MiB) instead of as a JSON stream;
  - a parse error or a batch no longer ends the server (a batch gets -32600);
  - a panic in a tool is answered -32603 and the server goes on (it crashed);
  - up to 256 calls wait behind a running one; more are refused with -32603
    "server busy";
  - `notifications/cancelled` now cancels the call.
    A cancelled lookup still runs to its end — the engine takes no context —
    and its answer is dropped; the cache is written whole to a temporary file
    and renamed, so no entry is ever partial; a temp file left by a process
    ended part-way (a SIGTERM past the shutdown grace) is removed by `cache
    clear`.

  Requests piped in are still all answered before the server exits at end of
  input.
- `mcp.Serve` takes a context first, cancelled by SIGINT and SIGTERM in the
  `mcp` subcommand.

### Fixed

- An argument spelt in another case (`{"IP_Address": ...}`, or `Limit` of the shared arguments) was accepted as the declared one; it is now refused by name.
- SIGINT or SIGTERM ended the MCP server by killing the process; a signal now ends it through its context, so its cleanup runs.
- `scripts/e2e.sh` still checked the file spill retired in v0.2 (`workspace_root`, `records_file`), so it could not pass; it now checks that `workspace_root` is refused by name and that records come back inline with no file written.
- `scripts/e2e.sh`'s "nothing indexed" check used 203.0.113.9, which the index now holds a record for; it uses 233.252.0.77 (MCAST-TEST-NET).
- `cache clear` left behind the temp file a write leaves when the process ends part-way (a SIGTERM past the shutdown grace, a crash); it now removes it too.

## [0.3.2] - 2026-11-27

### Changed

- `make vuln` — and so `make package` — scans every platform in `PLATFORMS`,
  with the environment `build-all` builds each with. It scanned the host's
  build alone, so an advisory in a Linux- or Windows-only package could not
  stop a release.

### Fixed

- **`initialize` no longer echoes back whichever protocol version the client
  asks for.** The server answers with the requested revision only when it
  satisfies it (2025-11-25, 2025-06-18 or 2024-11-05), and with 2025-11-25
  otherwise, as the MCP lifecycle requires. A client asking for 2026-07-28 was
  told the server spoke it, while the server went on speaking the
  handshake-based protocol. 2025-03-26 is not offered: it requires accepting
  JSON-RPC batches, which this server does not.

## [0.3.1] - 2026-11-14

### Security

- **Rebuilt with Go 1.27.4, which `go.mod` now requires** (it was `go 1.25.0`).
  No code of the tool changed. v0.3.0 was built with Go 1.27.1; `govulncheck
  -mode binary` finds 10 standard-library advisories in its darwin-arm64
  binary, in `crypto/tls`, `crypto/x509`, `net/http` and `net/textproto`:
  GO-2026-6603, GO-2026-6605, GO-2026-6607, GO-2026-6608, GO-2026-6610,
  GO-2026-6611, GO-2026-6613, GO-2026-6617, GO-2026-6809, GO-2026-6859. All are
  fixed by Go 1.27.4. Binary mode shows that an affected function is linked
  into the binary, not that the tool calls it; each advisory is described at
  `https://pkg.go.dev/vuln/<ID>`.

### Changed

- `make package` runs `govulncheck ./...` first (`make vuln`) and stops on a
  finding, so a release cannot be built past one.

### Fixed

- **`make verify-release` now fails closed.** Its last block chained unzip, the
  packaged binary's `--version` and `spctl` with `&&` and ended the whole chain
  in `|| true`, so a zip that did not unpack or a binary that did not run exited
  0 and the upload proceeded. Each step is now judged on its own, the packaged
  binary's `--version` must contain the tag being released, and only the
  informational `spctl` line may be ignored. Matches the org template
  (CONVENTIONS.md §Code Signing → Verifying a release).
- **The Linux archives no longer carry macOS file metadata.** macOS `tar` wrote
  each bundled file's extended attributes (`com.apple.provenance`, and a Dropbox
  attribute where the tree is synced) into the `.tar.gz` twice: as AppleDouble
  `._` members, which GNU tar extracts as stray `._<name>` files beside the real
  ones, and as `LIBARCHIVE.xattr.*` / `SCHILY.xattr.*` pax headers, which it
  reports as unknown keywords. `make package` now archives with
  `COPYFILE_DISABLE=1 tar --no-xattrs`; each setting stops one of the two.
  Archives already published still carry them; the files themselves are
  unaffected.

### Internal

- `make verify-release` also judges each Linux archive: no AppleDouble or other
  macOS metadata members — listed with `--options 'tar:!mac-ext'`, because a
  plain macOS listing folds `._` members away — no extended attributes as pax
  headers, and exactly the canonical binary, `README.md` and `LICENSE`, compared
  in the C locale.
- The Linux-archive check in `make verify-release` reads each archive's pax
  headers with Python's `tarfile` instead of grepping the decompressed stream,
  which also matched file text that names the keywords (a bundled CHANGELOG,
  for one).

## [0.3.0] - 2026-09-21

### Changed

- **An MCP tool call carrying an argument the tool does not declare now fails
  instead of being quietly ignored.** This is a deliberate behaviour change,
  required by org ADR-021 §4, and it is the one the previous release recorded
  as still outstanding. Until now an unrecognized argument was accepted and
  dropped, and `limit` is what made that costly: misspell it and the lookup
  falls back to the default record count while the result reads as the bounded
  set that was asked for — and `limit` is this server's only bound on a
  response, because every record retrieved comes back inline. Every tool —
  including `get_usage` and `cache_status`, which take no arguments — now
  decodes with `DisallowUnknownFields` and refuses the call, naming the
  offending field:
  `{"code":"invalid_input","message":"arguments: json: unknown field \"limitt\""}`.

  **Each lookup tool now also refuses the other lookups' arguments**, which its
  schema always excluded but the decoder did not: the three tools shared one
  union argument struct, so `ip_address` sent to `lookup_subdomains` was
  accepted and ignored. They now decode their own arguments.

  Nothing runs before the arguments decode, so a rejected call spends no
  upstream budget. Omitting `arguments`, or sending `{}` or `null`, still means
  "no arguments": a genuinely absent target still gets the message that names
  it. There is no compatibility shim: an argument name this server does not
  declare has never meant anything, so the only fix is to correct it.

### Fixed

- Every MCP tool schema now sets `additionalProperties: false`, as
  organization ADR-021 §10 requires, so a client validating arguments against
  the schema refuses a mistyped parameter instead of forwarding it. Applied as
  one pass over the tool list (`closeSchemas`) rather than per literal, so a
  tool added later cannot omit it, and pinned by
  `TestEveryToolSchemaIsClosed` reading the schemas back off `tools/list`.

## [0.2.0] - 2026-08-31

### Changed

- **Every record retrieved is returned inline.** The MCP tools no longer write
  a JSONL file past an inline cap, and no longer cap the list when there is
  nowhere to write. `limit` (and `all`) is what bounds a response: it is the
  number of records fetched from upstream, and every one of them comes back.

  This costs no reachability. The file only ever held what `limit` had already
  fetched, so it never reached past `limit` either — `truncated` and
  `matching_records` remain the signal that the index holds more, and raising
  `limit` remains the way to get it.

### Removed

- `workspace_root` from `lookup_rdns`, `lookup_subdomains` and `lookup_cnames`,
  and the `records_file` / `records_count` / `format` response shape.
- The `workspace_error` error code.
- `[mcp] inline_max_records` / `RDNS_LOOKUP_MCP_INLINE_MAX` and `[mcp] workspace`
  / `RDNS_LOOKUP_WORKSPACE`. The server has no output directory: it touches no
  filesystem, so it works unchanged against a client that has none.

## [0.1.0] - 2026-07-30

### Added

- Initial release. `rdns-lookup` queries the free DNS index at ip.thc.org for the relationships
  around an IP or a domain, as a CLI and a local MCP server. It reads only a third-party index,
  so no packet reaches the target under investigation.
- Three lookup commands, one per upstream relationship. `rdns <ip|cidr...>` returns the domains
  associated with an address or octet-boundary block; `subdomains <domain...>` enumerates a
  domain's subdomains; `cnames <domain...>` returns the domains that CNAME to a target. They are
  separate commands rather than one auto-detecting command because a domain input cannot
  distinguish subdomain enumeration from reverse CNAME lookup.
- Shared lookup flags: `--limit`, `--all`, `--tld`, `--apex` (the last two for `rdns` on a single
  address), `--json`, `--raw`, `--refresh`, `--timeout`, `--input`, and `-c/--config`. Bulk input
  via multiple arguments, a file, or stdin, with output as JSONL when several targets are given.
- Automatic selection between upstream's two faces. The JSON face paginates but silently caps
  `limit` at 100; the CSV face returns up to 50,000 rows and cannot paginate. The engine chooses
  from the requested record count and reports which face answered.
- Explicit truncation reporting. Every result carries upstream's `matching_records` next to the
  count actually retrieved, marks a partial answer `TRUNCATED`, and explains how to get more.
  A `matching_records` of 0 means unknown — upstream declines to count very large blocks — rather
  than none.
- Deduplication of upstream's repeated rows, on by default. The same `(domain, ip_address)` can
  arrive twice, once with an empty `tld` and once populated (roughly 15% of rows on a `/24`); the
  richer variant survives and the removed count is reported.
- Correction of upstream's rotated CSV header. It declares `ipAddress` first while the value
  arrives last, so every CSV request pins `hide_header=true` and columns are mapped positionally.
  Reading the declared header would mislabel every field.
- Validation before any network I/O: octet-boundary CIDR blocks only (`/8`, `/16`, `/24`, `/32` —
  upstream answers others with HTTP 406), RFC hostname checks with IDN punycode conversion, and a
  control-character gate. `--tld`/`--apex` combined with a block is rejected, because upstream
  accepts those filters for blocks and then silently ignores them.
- Rate-limit pacing for bulk runs, reading `x-ratelimit-remaining` from each response and waiting
  for replenishment below a configurable floor. Together with the 24-hour result cache, the
  100-record default, and the `--all` ceiling, this honors a free service that asks not to be
  abused.
- Local MCP server (`rdns-lookup mcp`, stdio JSON-RPC 2.0, no SDK) exposing `lookup_rdns`,
  `lookup_subdomains`, `lookup_cnames`, `cache_status`, and `get_usage`, with structured
  `{code, message}` tool errors. Results above 200 records are written as JSONL under
  `workspace_root` and only the path plus a count summary is returned, keeping an agent's context
  intact.
- `cache status` and `cache clear`, with a fixed-TTL cache under `$XDG_CACHE_HOME/rdns-lookup`
  whose TTL is applied at read time, so changing it in config affects entries already on disk.
- Configuration via an optional sectioned TOML file and `RDNS_LOOKUP_*` environment variables,
  with precedence flag > env > file > default. No credentials anywhere: ip.thc.org has no
  authentication mechanism.
- Exit-code contract for the lookup commands: `0` records found, `1` nothing indexed for any
  target (a successful answer, not a failure), `2` usage, validation, or network error.

[0.5.1]: https://github.com/nlink-jp/rdns-lookup/releases/tag/v0.5.1
[0.5.0]: https://github.com/nlink-jp/rdns-lookup/releases/tag/v0.5.0
[0.4.0]: https://github.com/nlink-jp/rdns-lookup/releases/tag/v0.4.0
[0.3.2]: https://github.com/nlink-jp/rdns-lookup/releases/tag/v0.3.2
[0.3.1]: https://github.com/nlink-jp/rdns-lookup/releases/tag/v0.3.1
[0.3.0]: https://github.com/nlink-jp/rdns-lookup/releases/tag/v0.3.0
[0.2.0]: https://github.com/nlink-jp/rdns-lookup/releases/tag/v0.2.0
[0.1.0]: https://github.com/nlink-jp/rdns-lookup/releases/tag/v0.1.0
