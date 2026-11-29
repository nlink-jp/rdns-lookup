# ADR-0002: ツールの作法を nlink-jp/mcptool にする

| 項目 | 値 |
|-------|-----|
| Status | **Accepted**（2026-11-29） |
| Date | 2026-11-29 |
| Binds | rdns-lookup |
| Decision makers | nlink-jp maintainers |
| Triggered by | 組織 ADR-031（MCP のツールの作法を 1 つのモジュールに置き、サーバは写すのをやめる）。issue nlink-jp/rdns-lookup#2 |

## Context

ADR-0001 で、プロトコル層を nlink-jp/mcp に移した。その上の作法は、このリポに写したままだった。
- `internal/mcp/server.go` の殻（`toolResult`・`textResult`・ディスパッチ）と `errorResult`・`jsonResult`
- `decodeArgs`・`argNames`
- 起動の差し替え口（`notifyContext`・`mcpStdin`・`mcpStdout`）
- 探り 3 種と管の上のクライアントの試験

rdns-lookup は家系 B（構造化されたエラーを持つ lookup）の一員で、参照実装は shodan-lookup（その ADR-0002）である。

## Decision

mcptool の移行の方針（`docs/ja/migration.ja.md`、v0.1.5 まで）に従う。このリポに当てはまる項目は次のとおり。

1. **ツールの登録（方針 §2.1）**:
   - `lookup_rdns`・`lookup_subdomains`・`lookup_cnames` は、それぞれの引数の構造体（共通の `commonArgs` を埋め込む）を `mcptool.Add` で登録する。mcptool の登録は埋め込みを持ち上げる。
   - `get_usage`・`cache_status` は `AddNoArgs` で登録する。いまのスキーマは空の `properties: {}` を持つので、そのまま残す。
   - スキーマと構造体の名前の集合は一致していた（登録が確かめる）。
2. **ハンドラとエラー（方針 §2.2）**: 引数の誤りは、いまの `invalid_input` から mcptool の 2 つのコードにそろえる（利用者の判断、2026-11-28）。

| 失敗 | いまのコード | これからのコード | details |
|---|---|---|---|
| 対象（`ip_address`・`domain`・`target_domain`）が無い・`null` | `invalid_input` | `missing_argument`（mcptool） | `argument: <対象の名前>` |
| 対象が空白だけ・検査を通らない（`/25` のブロック、IP を渡した `domain` など） | `invalid_input` | `invalid_arguments` | `argument: <対象の名前>` |
| ブロックに `tld`・`apex_domain` を付けた | `invalid_input` | `invalid_arguments` | `argument: "tld"`（`tld` が無ければ `"apex_domain"`） |
| `apex_domain` がドメインでない | `invalid_input` | `invalid_arguments` | `argument: "apex_domain"` |
| 索引が対象を断った | `invalid_input` | `invalid_arguments` | `argument: <対象の名前>` |
| 未知の名前・型の誤り | `invalid_input` | `invalid_arguments`（mcptool） | `argument: <名前>` |
| 索引の利用枠を使い切った | `rate_limited` | `rate_limited`（いまのまま） | — |
| 問い合わせの失敗 | `network_error` | `network_error`（いまのまま） | — |
| 結果を書き出せない | `network_error` | `internal_error`（mcptool） | — |

   - 文言は、いまの文をそのまま使う（エンジンの検査の文も、そのまま）。対象の無い呼び出しは mcptool が断るので、文言が `provide '…'` から mcptool の `missing required argument "…"` になる（空白だけの対象は、いまの文のまま）。
   - 対象・`tld`・`apex_domain`・`limit` の検査はエンジンが行い、どの引数を断ったかを `engine.ArgError` で知らせる（文はエンジンの検査の文のまま）。ハンドラはそれを引数の名前に直すだけで、検査を写さない。CLI と MCP は同じ検査を通るので、受け入れるものも文言も分かれない。
   - シェルの e2e（`scripts/e2e.sh`）の、`unknown field`・`invalid_input` を照らす 2 か所を、同じコミットで `unknown argument`・`invalid_arguments` に直す（方針 §3）。e2e は ip.thc.org に問い合わせるので、走らせない。
3. **起動（方針 §2.3）**: `cmdMCP` は `mcp.New(e, cfg, version)` でサーバを作り、`serve.Run` で動かす。`notifyContext`・`mcpStdin`・`mcpStdout` は消す。信号の試験は `serve.NotifyContext` の差し替え口で行い、入出力は `serve.Options` で渡す。mcptool の既定の選択肢（`Workers` 1、`QueueDepth` 256、Warn 以上を stderr に出すログ）は、いままでの値と同じである（ADR-0001 の決定 2）。取り消された `lookup` が最後まで走って答えを捨てるのは、ADR-0001 の決定 5 のまま（エンジンは ctx を取らない）。
4. **試験（方針 §5）**:
   - ツールの試験は `tooltest` の上に置く。手書きの行で書いた試験は、行を `tooltest` のクライアントの呼び出しに変える土台（`drive`）の上で残す。
   - `tooltest.ProbeMatrix` を 1 本と `tooltest.SchemaContract` を 1 本置く（パスを返すツールは無い）。
   - オブジェクトでない引数の試験は消す（nlink-jp/mcp が試験している）。
   - 移行の前後は `mcpsnap` で突き合わせる（前の記録は v0.4.0。送る呼び出しは、どれも引数の読み取りで断られ、索引への問い合わせは起きない）。
5. **依存**: `github.com/nlink-jp/mcptool` v0.1.5 を足す（下限は v0.1.1。ADR-031 §3）。
6. **版**: minor を上げる（v0.5.0）。

## 外から見える変化（mcptool の詳細設計 §5.1 から）

- 値の JSON が 1 行になる（字下げをやめる）。値は同じ。
- `<`・`>`・`&` が逃がされずに届く。結果の値のうち、索引のドメイン名と `raw` の応答の `<`・`>`・`&` が、`\u003c`・`\u003e`・`\u0026` ではなく、そのまま届く。誤りの文も同じで、呼び出し側の文字列を引用する文（誤った `apex_domain` や対象）と、`network_error` の文に入る索引の誤りの本文（最大 200 文字の第三者の文。HTML の誤りのページのこともある）と、CSV の経路の要求の URL（`?hide_header=true&limit=…` で、必ず `&` を含む）がそうである。対象の写しは検査を通った正規の形なので、`<`・`>`・`&` を含まない。値は同じ。
- 引数の誤りのコードが、上の表のとおりになり、`details.argument` に名前が入る。未知の名前・型の誤りの文言は `unknown argument "…"`・`argument "…" must be …` になる。
- 誤りが重なった呼び出しで、最初に返す誤りが変わりうる（未知 → 必須 → 型の順）。
- 結果を書き出せないとき（いまの結果では起きない）は、`network_error` の `encode result: …` ではなく、mcptool の `internal_error` になる。
- 説明書（`usage.md`）の回復の表を、上のコードで書き直す。

これらの変化は 1 つのコミットにまとめる。どれも殻を mcptool に替えたことから生じ、ほかと切り離しては得られない。

## 見つけた不具合（移行で閉じる）

- 結果を書き出せないときのコードが `network_error` だった（方針 §4 の「結果の書き出しの失敗のコードが誤っている」の 1 本）。
- ブロックに付けた `tld`・`apex_domain` の誤りが、対象の誤りと同じ `invalid_input` で返り、どの引数か分からなかった（上の 2）。
- トップレベルドメインになりえない `tld`（使えない文字を含む、すべて数字）が索引に送られ、`count: 0` で返っていた。「何も索引されていない」という本当の答えと見分けられない。送る前に、`tld` を名指しして断るようにした（`fix:` のコミット。CLI は exit 2）。`рф` のような Unicode の TLD は、ドメインの対象と同じ符号器で A-label（`xn--p1ai`）にして送る（独立検証で、断ってしまうと指摘された）。
- 負の `limit` が、何も言わずに既定の 100 として扱われていた。`limit` を名指しして断るようにした（同じコミット）。
- `apex_domain` は、ドメインとして検査したあと、打たれたままの形で送っていた。Unicode の名前や末尾の点つきの名前は `count: 0` でしか返らない。ドメインの対象と同じ正規の形（punycode・小文字・末尾の点なし）で送るようにした（`fix:` のコミット。独立検証で見つかった）。
- 2 つの違うフィルタの組が、1 つのキャッシュの項目を分け合っていた。TLD の並びを `-` で、キーの部品を `_` でつないでおり、どちらもラベルが持ちうる文字だった（`["com-org"]` と `["com","org"]` など）。並びを `,` でつなぎ、部品に `_` を含むキーは部品の並びから作るようにした（`fix(cache)` のコミット。TLD が 1 つ以下で、対象・TLD・apex のどれにも `_` を含まない問い合わせの項目は、名前を変えずに見つかる。ほか（TLD が複数、どこかに `_`、末尾の点つきの TLD や apex、もともと hash だったキー）の項目は、取り直しになる）。

## Consequences

- `internal/mcp` には、ツール・スキーマ・コードの一覧だけが残る。
- 作法の不具合は mcptool の 1 回の修正で直り、下限を上げれば届く。

## Alternatives considered

| 案 | 採らない理由 |
|---|---|
| いまの殻を残し、中で mcptool を呼ぶ | 写しが残る。ADR-031 §6 の検査（`ToolServer` を mcptool の外で作らない）も通らない |
| フィルタの誤りをエンジンに返させ、文言で引数を見分ける | 文言は変わりうる。エンジンが引数の名前を誤りに持たせれば、文言に頼らずに分かる |
| エンジンと同じ検査を、ハンドラがエンジンより先に行う | 同じ検査の写しが 2 つになり、片方だけ直すと CLI と MCP が分かれる（独立検証で指摘） |

## References

- 組織 ADR-031、ADR-030、ADR-021 §4
- nlink-jp/mcptool v0.1.5: `docs/ja/migration.ja.md`、`docs/ja/design.ja.md` §5.1
- ADR-0001、shodan-lookup の ADR-0002
- issue nlink-jp/rdns-lookup#2
