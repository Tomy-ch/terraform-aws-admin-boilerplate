# Release 手順書

## 1. 概要

Release のタグを打つ。タグの前に、基点のブランチ（`production`）の先頭の commit を固定し、その commit について、管理側の usecase ごとに宣言した必須の検査（`.github/settings/release-checks.json`）を走らせた結果を確かめ、すべて満たしたときに限りタグを打つ（[ADR-0601](../adr/0601-change-delivery-path.md) 決定25）。記録は Release に asset として添え、達否の表を本文に載せる。

| 実施者 | 担当 |
| --- | --- |
| 所有者 | リリースノートの用意、デプロイブランチを揃えること、`make tag-*` の実行、未達の原因の対処 |

エージェントは `make tag-*` を起動しない。タグの push と Release の作成は取り消しが効かない。

前提:

- 手元の `gh` が、対象のリポジトリへ書き込める利用者として認証されていること。`make tag-*` は workflow を起動し（`gh workflow run`）、Release を作って asset を添える。起動の前に照らすのは、利用者がリポジトリへ書き込めること（`permissions.push`）だけで、token の scope は照らさない。token の権限で起動が拒まれればタグの前に止まり、Release の作成か添付が拒まれれば 5 の手順で足す
- git の `origin` の fetch と push のすべての URL と、`gh` の対象（`GH_REPO` の上書きを含む）が、同じ GitHub のリポジトリであること。違えば、起動の前に止まる
- `gh workflow run` が、起動した run の URL を出すこと。出さなければ、どの run が自分の起動かを決められないので、起動の後に止まる（起動した run は残る）
- 版のリリースノート `.github/release/<版>.md` が、`production` の先頭に在ること（`release-notes` のスキルで作る）

## 2. 6つのデプロイブランチを揃える

drift の検査は、各 env のデプロイブランチの先頭を plan する。記録は、各 root が実際に plan した commit の木が、固定した commit の木と同じときに限り、その root を満たしたとする。そのため、打つ前に6つのデプロイブランチ（`admin`・`security`・`log-archive`・`develop`・`staging`・`production`）の先頭を同じ木に揃える。

リリース線の同じ commit を、6つの env すべてへ昇格し、昇格の Pull Request がすべて merge されてから打つ。`make tag-*` は起動の前に、6つのデプロイブランチの先頭の木を固定した commit の木と照らし、違うブランチを名指して止まる。

## 3. タグを打つ

| 版の決め方 | コマンド |
| --- | --- |
| パッチ・マイナー・メジャーを上げる | `make tag-patch` / `make tag-minor` / `make tag-major` |
| 版を名指す（タグが無い初回） | `make tag-version VERSION=vX.Y.Z` |

`make tag-*` は次の順に進む。1〜5 のどこかで止まれば、タグを打たない。

1. `production` を origin の先頭へ合わせ、リリースノートを確かめる。同じ版の別の実行が無いことを確かめ（`tmp/release/<版>.lock` を作る。7 の公開まで持つ）
2. git の `origin` と `gh` の対象が同じリポジトリであることと、利用者がそこへ書き込めることを確かめる
3. `production` の先頭の commit と木を固定し、6つのデプロイブランチの先頭の木を照らす。宣言と対象とノートは、作業ツリーでなく、固定した commit の木から読む（`git archive` で取り出し、`git ls-tree` の通常のファイルと path と中身を照らす）
4. scheduled-verify を `production` で、drift を既定のブランチ（リリース線）で起動し、`gh` が返した run を、workflow・event・ref（scheduled-verify は commit も）を照らしてから完了まで待つ。所要は約20〜30分（scheduled-verify が最も長い）
5. scheduled-verify の job と、対象の単位ごとの結果の artifact と、drift の記録の artifact を集め、宣言と突き合わせる。記録と表を `tmp/release/<版>/` に書く。未達なら止まる
6. `production` の先頭が固定した commit から動いていないことを確かめ、その commit に手元でタグを作って push する。push で止まったときは、`git ls-remote --exit-code --tags origin refs/tags/<版>` で origin にタグが在るかを確かめる。終了コードが 0（在る。通信が切れても push は届いていることがある）なら 5 の手順で Release を足す。2（無い）なら、手元のタグを `git tag -d <版>` で消して、同じ版を `make tag-version VERSION=<版>` で打ち直す（`make tag-patch` などは次の版へ進む）。それ以外（照会できない）なら、手元のタグを消さず、照会できるようになってから確かめ直す
7. ノートの後に達否の表を連ねた本文で Release を作り、記録（`release-record.json`）を添え、読み戻して判定した記録と同じことを確かめる。ここで止まったときは、push したタグが残る（5 の手順で足す）

前の実行が異常終了して `tmp/release/<版>.lock` が残ったときは、ほかの実行が無いことを確かめてから消す。

## 4. 未達のとき

`tmp/release/<版>/table.md` の「未達の理由」と、`tmp/release/<版>/release-record.json` の各行の `reason` を読む。

| 理由 | 対処 |
| --- | --- |
| job が success でない、単位が `failure`・`not-run` | scheduled-verify の run のログを読み、原因を直す。直した commit を昇格してから打ち直す |
| 単位の結果・artifact が無い | 固定した commit の木に、単位の結果を上げる terraform-gates の workflow が入っているかを確かめる |
| drift の木が違う | 2 の手順でデプロイブランチを揃えてから打ち直す |
| drift の判定が `drift`・`inconclusive`・`failed` | drift の run のログを読む。`inconclusive`（apply と重なった）なら、apply が終わってから打ち直す |
| 起動の出力から run を決められない、run が起動と合わない | `gh` の版と、`gh workflow run` が run の URL を出すかを確かめ、打ち直す |
| run の attempt が1でない | 待つ間に run が再実行された。再実行の attempt は前の attempt の成功した job の結果を引き継ぐので、記録に使わない。打ち直す |

打ち直しは同じ `make tag-*` で行う。記録はそのたびに作り直す。

## 5. タグの後に止まったとき

タグを push した後に Release の作成か asset の添付が失敗したら、`make tag-resume VERSION=vX.Y.Z` で欠けを足す。手元の `tmp/release/<版>/release-record.json` が、その版の、タグの commit と木に結びつき、run が最初の attempt で、すべての行が達成の記録でなければ、何もせずに止まる。記録の行が宣言の求めるすべての行かは、記録を作った判定が確かめたもので、再開では照らし直さない。Release が無ければ、タグの commit のノートと、その記録から作り直した表で作る。asset が無ければ添え、在れば置き換えずに読み戻して記録と照らす。タグは打ち直さない。

## 6. 記録が示さないこと

- 記録は、固定した commit の木の実環境への apply の成功を示さない。apply の結果は、各 env の apply の run で確かめる
- drift の行の達成は、plan の時点で差が無いことだけを示す。drift の plan は Policy を掛けないので、Policy の結果は tf-policy の行（mock の plan）による
- 記録が読むのは、`make tag-*` が起動した scheduled-verify と drift の run だけである。定期の run や Pull Request の run の結果は読まない
