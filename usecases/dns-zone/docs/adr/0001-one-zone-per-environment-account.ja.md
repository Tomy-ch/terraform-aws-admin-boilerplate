> このファイルは `0001-one-zone-per-environment-account.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0001: 各環境のアカウントに公開の zone を1つ置き、prd を apex とする

- Status: Accepted
- Date: 2026-11-20
- Scope: dns-zone
- Related: repository-wide/ADR-0102, repository-wide/ADR-0301, repository-wide/ADR-0401, repository-wide/ADR-0604, dns-zone/ADR-0101

## Context

各アカウントは自分の state と apply の経路を持ち、ユースケースは環境ごとにそのアカウントの root から呼ばれる（repository-wide/ADR-0604 (state-split-by-apply-role)）。Route 53 の Hosted Zone は公開面を持つユースケースが共有するので、それらより先に、アプリケーションの有無に関わらず置く。zone の名前を環境ごとに入力で受けると、子の zone の名前と、親が書く委任の NS の名前が食い違いうる。

## Decision

1. 各環境のアカウント（dev・stg・prd）の workload root が、このユースケースを1回呼び、公開の zone を1つ持つ。
2. zone の名前は入力 `apex_domain` と `env` から導く。prd は `apex_domain`、ほかは `<env>.<apex_domain>`。zone の名前を入力に取らない。
3. prd の zone が dev と stg の zone へ委任する（dns-zone/ADR-0101）。

## 検討した代替案

### 案A: 入力 `zone_name` で zone の名前を受ける

子の zone の名前と、prd の委任の NS の名前の組み立てが別の値になり、食い違っても plan で分からない。

### 案B: prd の親の zone を別のユースケースに分ける

zone の持ち主が2つになり、`force_destroy` と置換の保護を二重に持つ。親の zone の中身（委任）はこのユースケースの契約として一般化できる（repository-wide/ADR-0102 (use-case-centric-scope) 決定5 の1）。

### 案C: 全環境の zone を1つの root で持つ

1つの apply の role が複数のアカウントへ書く（repository-wide/ADR-0301 (least-privilege-policy) 決定18 が既定で許さない）。

## 意図的に捨てるもの

- 環境の数と名前を利用者が変えること（`env` の3つに限る）。

## 保証範囲

- zone の名前の導出は `tests/composition.tftest.hcl` と `tests/contract.tftest.hcl` が mock の plan で見る。
- zone の作成が実際の AWS で通ることは、env の workload root がこのユースケースを呼んだときに、prd より先に apply される dev・stg のデプロイブランチの apply で確かめる。委任の作成は、その出力を写した後の prd の apply で確かめる（repository-wide/ADR-0401 (testing-policy) 決定5）。
- 保証しないこと: destroy が実際の AWS で通ること、destroy の後に削除待ちの鍵（us-east-1 のクエリログの鍵と DNSSEC の鍵）のほかに resource が残らないこと（repository-wide/ADR-0401 (testing-policy) 決定12）。

## 検証方法

- `tests/composition.tftest.hcl`・`tests/contract.tftest.hcl`・`tests/validation.tftest.hcl`

## 影響

- record を書くユースケースは、環境ごとに `zone_id` と `zone_name` を受ける。

## 見直し条件

- 環境の集合が変わるとき。
