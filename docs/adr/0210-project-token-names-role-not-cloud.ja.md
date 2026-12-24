> このファイルは `0210-project-token-names-role-not-cloud.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0210: project の token は役割を名指し、クラウドの種類の名前を含めない

- Status: Accepted
- Date: 2026-12-23
- Scope: repository-wide
- Related: ADR-0001, ADR-0102, ADR-0201, ADR-0202, ADR-0203, ADR-0205, ADR-0209, ADR-0401

## Context

usecase は、資源の名前の先頭に project の token を置く（`<project>-<env>-...`）。token は英小文字と数字だけで、区切りの文字を持たない。token は S3 の Bucket や IAM の role など、名前を変えると置換になる資源の名前に入る。token を変えることは、それらの資源を作り直すことである。

同じ役割（組織の管理の側、サービス基盤の側）を、別のクラウドでも Terraform で持つことがありうる。同じ役割を同じ token で名指せれば、どのクラウドの資源かは置き場所（アカウント、プロジェクト、サブスクリプション）から分かる。token がクラウドの種類の名前（`aws` など）を含むと、別のクラウドの同じ役割は別の token を要し、token で役割を対応づけられなくなる。後から外すには、上のとおり資源を作り直すことになる。

token は区切りの文字を持たないので、語の境目で照らせない。部分一致で照らすと、拒む語を部分に含む普通の語も拒む。

## Decision

1. project の token は、その構成が担う役割を名指す。クラウドの種類を表す語を、token のどの位置にも含めない。
2. 拒む語は、一般 module `modules/project-token` の出力 `cloud_words`（literal の list）として1つだけ持ち、Terraform のほかの場所に literal で書かない。語は、Terraform Registry に事業者の公式 provider を持つパブリッククラウドについて、その略称・事業者名・provider の名前とする。普通の英単語に広く現れる語（`oci`）は置かない。ADR-0205 (module-dependency-policy) 決定1・2 が採らないのは外部の module であり、リポジトリの中の一般 module（同 決定3・12）はこれに当たらない。
3. 照合は部分一致とする。拒む語を部分に含む普通の語（`laws` は `aws` を含む）の token も拒む。
4. project の token を受ける usecase の公開 variable は、`validation` で、決定2 の語のどれかを部分に含む値を拒む。対象は、`project` のほか、別のリポジトリが project の token として使う値を受ける入力（払い出す token、共有する資源の token のキーなど）とする。usecase の `internal/` の module は、usecase の root の `validation` を通った値だけを受けるので、これを要さない（ADR-0202 (internal-topology-as-implementation-detail) 決定1）。この拒否は token が受ける値の集合の制約であり、セキュリティ上の invariant ではないので、`validation` だけで ADR-0203 (typed-configuration-policy) 決定11 を満たし、Policy Test を要さない。
5. usecase の root が `variable "project"` を宣言するときは、同じディレクトリから `modules/project-token` を呼ぶ。その `validation` の条件は、`cloud_words` の各語について token が含まないことを `alltrue` で確かめる形とする。

## 検討した代替案

### 案A: 各 usecase の `validation` に語の一覧を literal で写す

写しが usecase と入力の数だけでき、揃っていることを見る検査が別に要る。共通化の単位を一般 module とする ADR-0205 決定12 と合わない。

### 案B: env の root が渡す値だけを、HCL のソースの検査で見る

usecase の公開契約は何も拒まない。reference の root、利用者の root、テストの値を見ず、落ちるのも plan ではなく静的な検査の段になる。

### 案C: 語の境目で照らす

token は区切りの文字を持たないので、境目が無い。

### 案D: 一覧に `oci` を置く

`social`・`associate`・`society` など、役割の名前に使う普通の語を広く拒む。Oracle Cloud は `oracle` で拒める。

### 案E: token を一般 module に渡し、判定も module に持つ

失敗が子 module の variable で起きる。usecase の公開 variable を指して落ちないので、公開契約の Unit Test で固定できない。

### 案F: 文書の規則だけにし、検査を置かない

検査を持たない規則は保証にならない（ADR-0401 (testing-policy) 決定3）。

### 評価

| 評価軸 | 案A | 案B | 案D | 案F | 採用案 |
| --- | --- | --- | --- | --- | --- |
| Security | 中 | 中 | 中 | 低 | 中（名前の規則で、権限を変えない） |
| Testability | 中（写しごとの検査） | 低（env の root だけ） | 高 | 低 | 高 |
| Contract Clarity | 中 | 低 | 中（偽陽性が多い） | 低 | 高 |
| Maintainability | 低（写しが増える） | 中 | 高 | 高 | 高 |
| Scope Control | 中 | 中 | 中 | 高 | 高 |

評価軸の定義は ADR-0101 (architecture-principles) を参照する。

## 意図的に捨てるもの

- 拒む語を部分に含む普通の語の token（`laws`・`paws`・`draws` など）
- `oci` を含む token と、一覧に無いクラウドの名前を含む token を拒むこと
- Terraform 1.9.0 より前で usecase の root を使うこと（`validation` が module の出力を読むため）

## 保証範囲

- 保証すること: usecase の root の `variable "project"` が、決定2 の語のどれかを部分に含む値を拒むこと。`validation` の条件が決定5 の形（`cloud_words` の各語について、token が含まないことの `alltrue`）であることは層の検査（`LY601`）が見る。語ごとに拒むことと、語を含まない token を通すことは Unit Test が見る
- 保証すること: 語の一覧が module の宣言のとおりであること（module の Unit Test）
- 保証しないこと: 一覧が、すべてのクラウドの名前を含むこと
- 保証しないこと: 語を略した文字（頭文字など）でクラウドを表す token を拒むこと
- 保証しないこと: `project` 以外の名前で token を受ける入力（決定4）が `validation` を持つこと。`LY601` は見ず、その usecase の Unit Test だけが見る

## 検証方法

- Unit Test: `modules/project-token/tests/`（`cloud_words` の完全一致）、token を受ける各 usecase の負例（決定2 の語を含む token を `expect_failures` で落とす）、env と reference の root の値が通ること（それらの root のテスト）
- Static Analysis（`make layer-check` の `LY601`）: usecase の root の `variable "project"` が、同じディレクトリの `modules/project-token` の `cloud_words` を反復の対象にし、`var.project` だけを照らす `alltrue` の `validation` を持つこと。条件の式は `contains([false], strcontains(var.project, w))` の形に限り、反復の語 `w` を照らすことまで層の検査が見る

## 影響

- token を受ける usecase は `modules/project-token` を呼び、Terraform の下限は 1.9.0 以上になる
- Terraform 1.9.0 より前の版の呼び手と、決定2 の語を含む token をすでに使っている呼び手にとっては、公開契約を壊す変更である。後者は token を変えるので、決定の Context のとおり資源を作り直すことになる
- 新しく `variable "project"` を持つ usecase は、決定5 の `validation` を足す。足さなければ `LY601` が落とす

## 見直し条件

- 主要なクラウドが加わるか、名前を変えたとき
- 偽陽性が、利用者の token の選択を実際に妨げたとき
- token に区切りの文字を持たせるとき
