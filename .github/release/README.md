# リリースノート

`vX.Y.Z.md` を1つのリリースにつき1つ置く。**説明のための置き場所ではなく、タグの本文そのものである。**

`scripts/release/release` が `git tag -a <v> -F .github/release/<v>.md` で読む（`notePath` / `tagSteps`）。
**対応するファイルが無ければタグが打てない。** タグの本文はノートだけである。GitHub Release の本文は、
ノートの後に、必須の検査の記録から作った達否の表を連ねたものである（[ADR-0601](../../docs/adr/0601-change-delivery-path.md)
決定25、手順は [`docs/setup/release.md`](../../docs/setup/release.md)）。表は道具が足すので、ノートに書かない。

書き方の手順と節の構成は `.claude/skills/release-notes` が持つ。ここに再掲しない。
