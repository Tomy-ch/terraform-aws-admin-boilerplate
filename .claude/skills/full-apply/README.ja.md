> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# full-apply

`full-verify`（読み取り専用のリポジトリ全体の検証）と**対になる「適用」のスキル**。`full-verify` が
`tmp/skills/reviews/` へ出した所見を、重大度の高い順に実際のコードへ反映する。

```txt
full-verify  ──generates──▶  tmp/skills/reviews/mod_*.md / architecture.md / _index.md
                                   │
                                   ▼
full-apply   ──applies──────▶  code fixes + commits
                          ├─ tmp/skills/reviews/working.md          (ledger: done/deferred and commit hash)
                          └─ tmp/skills/reviews/mod_*.md top comment (per-finding status + commit hash)
```

## 役割

- 所見を1件ずつ、「実際のコードを読む → 設計判断が要らないか、疑わしいかを判断する → 直す／保留する →
  検証する（build／test）→ commit する → 台帳と mod へ記録する」のループで処理する。
- **疑わしい所見は飛ばし（保留し）**（設計判断／方針の選択／公開 API の破壊／影響が不明）、理由を残す。
  直すのは「明確で局所的で、設計判断の要らない」ものだけである。
- 中断に強い（Claude Code の /clear を含む）。未処理の部分は、台帳 `working.md` と各 `mod_*.md` の
  状況コメントから組み立て直して再開できる。

## 使い方

```text
/full-apply                          # target tmp/skills/reviews/, all up to Low, stop per directory
/full-apply --reviews-dir tmp/skills/reviews-config
/full-apply --severity high          # stop at up to High
/full-apply --pace all               # run continuously up to the threshold
/full-apply --dry-run                # judgment only (no fixing)
```

起動時に、対象ディレクトリ、重大度のしきい値、止まる粒度を1度だけ確かめる。

## 設計の規則（要点）

- 処理の順は **Critical → High → Medium → Low** で、各帯の中はパスの順である。`_index.md` は途中で
  切れていることがあるので、優先順位は毎回 `mod_*.md` の `重大度` から組み立て直す。
- **衝突は先着順**（先の修正を優先する。後の所見は評価し直し、保留か解決済みとして扱う）。
- **同じ md の中の連なる所見**は、公開 API を壊さない範囲で、1つの commit にまとめて直す。
- **保護対象を変えない**: 生成物（`*.gen.go` / `*.sql.go` / `*_mock.go` /
  `openapi.gen.yaml` / `docs/` の生成された内容）、`AGENTS.md`、deny の下にあるもの。生成物への
  所見は、生成元を直すか保留する。
- 既定のスコープは CLAUDE.md の AI が変更してよい範囲（`internal/` `pkg/` `database/` `openapi/`）である。
  `cmd/` `scripts/` `internal/cli/` `internal/system/` を含めるには、ユーザーの明示の同意を要する。
- commit は日本語で `Co-Authored-By` を付け、push せず、保護ブランチへ直接 commit しない。

## go の toolchain についての注意

このリポジトリは mise で管理している。環境によっては goenv の shim が `go` を先取りしたり、
`mise.toml` の pin が導入済みの version とずれて `go`/`make` が失敗したりする。その場合は、
mise が管理する go を明示して使う（SKILL.md の手順 0 を参照）。
