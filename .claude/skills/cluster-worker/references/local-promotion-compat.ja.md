> このファイルは `local-promotion-compat.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 昇格の受付に触れる変更（worker）

昇格の受付（ADR-0603 決定40-52）と、受付の互換の検査（決定50）と2段の順（決定52）の規則は ADR-0603 が持つ。
ここに書くのは、PR を出す worker が事前に見ておくことである。

## 1. なぜ注意が要るか

- 昇格の受付（`promotion-egress-gate`・`promotion-order-gate`・`promotion-lock-gate` と、それが使う
  `scripts/lib/cientry`・`scripts/lib/egressdecl`）は、**デプロイブランチ側（base）の古いコードで走る。** PR の側の
  コードで受付を書き換えられないための設計である。そのため、PR の CI（head のコード）が緑でも、昇格で初めて落ちる
  ことがある。
- 線へ入る PR には `promotion-compat` が required で掛かる（決定50）。env を持つ各デプロイブランチの行が ok で
  あることを、PR の run で確かめる。

## 2. PR を出す前に照らす

- 受付が読むファイル（`.github/egress.toml`・workflows・ci.mk・env の identity root・CODEOWNERS・
  promotion-lock の宣言ほか）を差分が触っていないかを見る。
- 触っているなら、**受付が読む形に新しい種別を足していないか**を、差分が触る宣言の値が base にすでに在るかで確かめる
  （例: egress の新しい job の classes が base の class 名と空の list だけ、workflow が呼ぶ make の入口がすべて既存、
  受付が新しい environment 名をすでに扱う）。その根拠を merge 可の報告に並べる。
- `ops/` だけの変更は、受付の道具が読まないので2段に分けなくてよい。報告に「受付が読むファイルを触っていない」と書く。
- egress の宛先を足すだけの変更（class の追加）は受付を止めない。受付が見るのは「要る宛先を通すか」と「宛先を
  減らさないか」である。

## 3. 2段に分ける（決定52）

受付が読む形を足す変更は、次の順で入れる。

1. 受付のコード（登録簿）だけを足す PR を先に出し、全 env へ昇格させる。
2. その後に、宣言の形を足す本体の PR を出す。

当たる形の例: ci.mk の新しい入口の種別、ci.mk の入口でないターゲット、受付が探す workflow・job・artifact・run-name・
出力の鍵の名前。

- 2段の間は、登録簿に在って入口が無い状態をテストが拒む。テストの中で名指しで外し、除外した種別が実物に入ったら
  落ちる見張りを付ける。除外は本体の PR で消す。
- 統括の束に、この種の PR を普通の PR と混ぜない（統括へ報告に書く）。

## 4. 受付のコードを変えるとき

- 受付の job に permissions を足すときは、`scripts/lib/egressgate` の permissions の表、required-check-lint と
  promotion-egress の fixture、各デプロイブランチの gate の workflow を同じ PR で直す。表は lint と受付の配線の判定が
  共に読む。
- 受付の出力に数を足すときは、「読み切った」の印を別に持つ。0 の既定値では「0件」と「読む前に拒んだ・読めなかった」を
  区別できない。
- 受付の条件を締める変更は、PR 本文に「昇格の注意」の節を置き、昇格の前に何を確かめるかを書く（例: 同じ宛先に PR が
  2件以上 open な間はどの受付も通らない —— 決定46）。
- デプロイブランチの保護に strict（Require branches to be up to date）と merge queue は使えない。strict は昇格の
  到達性を壊し、merge queue は Organization の所有のリポジトリに限られる。再提案しない。

## 5. 管理から外す変更

- removed（`destroy = false`）や forget で管理から外す PR を出すときは、`conftest/plan/decl.json` の
  `stateful_protection.allow` の許可だけを外す小さい PR を先に用意し、昇格の直後に統括が merge できるようにする。
  apply 後は address が state から消え、無関係の PR も含めて identity の plan が落ちる（取り込み直しでは直らない）。
  removed のブロック自体は state に無ければ何も出さないので残してよい。
- その状態に当たったら、落ちた規則の件数を残った宣言と突き合わせて報告し、宣言を外す PR は外した変更の担当へ回す。
  自分の PR では直さない。
- 機能や宣言を外す PR に新しい線を取り込むときは、取り込んだ新しい入口・テストが外したもの（decl.json の欄・
  fixture・address）を読んでいないかを `rg` で探す。CI は型の誤りや validate の警告でしか教えない。

## 6. 昇格の結果を記録するとき

- 「この env の差分は X だけ」を確かめるよう求められたら、identity・workload の各 job のログで変わる resource を数え、
  env ごとの件数を merge 可の連絡に添える。checks の SUCCESS だけでは意図しない差分を見落とす。
- merge の後の CI の apply を記録するときは、merge commit ごとに apply の run を引き、各 env の identity・workload の
  apply の job と precheck・notify が success、failure と revert の job が skipped であることを見てから成功と書く。
  公開の面には run ID（11桁）だけを書き、job ID（12桁）は書かない。
