> このファイルは `0001-workload-root-in-each-environment-account.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0001: 各環境のアカウントの workload root に repository を置き、アカウントを越えて push・pull しない

- Status: Accepted
- Date: 2026-12-24
- Scope: image-registry
- Related: repository-wide/ADR-0301, repository-wide/ADR-0604

## Context

共有の基盤を持つユースケースを資源ごとに分け、各環境のアカウントに置き、共有基盤用のアカウントを設けないことは決まっている（#94）。このユースケースの置き場所は README の冒頭と入力 `env` が述べているが、それを選んだ判断と捨てた案は記録されていない。

state は apply する role ごとに root を分ける（repository-wide/ADR-0604 (state-split-by-apply-role) 決定2-5）。このユースケースは bootstrap の構成物ではないので、identity root ではなく workload root に置く。

## Decision

1. dev・stg・prd のアカウントの workload root から呼ぶ。管理・security・log-archive のアカウントには置かない（入力の `env` がこの3つだけを受ける）。
2. 各アカウントの repository は、そのアカウントへ push する発火側と、そのアカウントの Compute の pull のためだけに置く。別のアカウントからの push と pull、アカウント間の複製を持たない（README の unsupported）。同じイメージを複数の環境で使うときは、発火側が環境ごとに push する。

## 検討した代替案

### 案A: 共有基盤用のアカウントに repository を置き、各環境のアカウントから pull する

共有基盤の持ち主の判断（#94）で採らなかった。repository policy が別のアカウントの pull を許すことになり、cross-account access を既定で許容しない方針（repository-wide/ADR-0301 (least-privilege-policy) 決定18）の例外を、環境が3つで共有の利点が小さいところに作ることになる。

### 案B: 管理アカウントに置く

管理アカウントにワークロードを置かない。案A と同じく、各環境のアカウントからの越境の pull を要る。

## 意図的に捨てるもの

- 1つの環境の repository のイメージを、別の環境のアカウントから直接 pull して使うこと。使う環境ごとに push する
- 別のアカウントからの pull と push、アカウント間の複製（README の unsupported）

## 保証範囲

- `env` が dev・stg・prd のどれかであることは validation が見る。
- どのアカウントに apply するかは env の root と apply の経路が決める。このユースケースは見ない。
- アカウント間の複製を持たないことを直接照らす検査は無い。apply の role の権限の列挙（deployment-identity/ADR-0201 (enumerated-permissions) 決定13）に ECR の複製の操作が無いことに依る。

## 検証方法

- `tests/validation.tftest.hcl` が、`env` に `admin` と `sandbox` を渡すと落ちることを固定する。
- Policy Test: `PLAN-ECR-07` が、repository policy が Deny 以外の文を持たない（別のアカウントの pull と push を許さない）ことを reference の plan で見る。

## 影響

- 環境ごとに repository と暗号化の鍵が1組ずつ増える。
- 発火側は、環境ごとに push の role を assume して push する。

## 見直し条件

- 共有基盤用のアカウントを設けると決めたとき。
- 1つの repository のイメージを、複数の環境のアカウントから pull する要求が現れたとき。
