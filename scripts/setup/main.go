// Package main は、手順書の手順のうち人が実行するものの、確認と手順の実行を持つツール（ADR-0702 決定1・26・27）。
// 起動する道具は aws と、environment の secret を置く入口に限り gh で、資格情報を変える環境変数の外し方と
// AWS_PROFILE は make が整える。
// 手順の実行は、資格情報が組織の管理アカウント（bootstrap の手順では一時 IAM user、ops-notification・dns-zone・
// account-baseline・audit-evidence の手順では IAM user か role で、そのアカウントを出すだけ）のものであることと前提と現状を読み取りで確かめ、差分を示し、
// project の名前の打ち込みを受けてから書き込み、読み直して確かめる。
//
//	setup <入口> -project <project> -region <region> [-usecase <dir>] [-env <env>] [-user <user>] [-zone <zone>] [-ids]
//	      [-ou <OU 名>] [-report-id <ReportId>] [-org-profile <profile>] [-deny-profiles <profile>[,...]]
//	      [-users <label>=<user 名>[,...] [-groups <label>=<group 名>[,...]]]
//	      [-environments <env>[,<env>...] -repo <owner>/<repo> [-replace]]
//
// 入口（organization-baseline の手順書。-usecase は usecases/organization-baseline）:
//
//	member-emails          3.8 手順3: メンバーアカウントのメールの parameter を置く（-usecase）
//	member-emails-check    3.8 手順3 の確認（-usecase）
//	member-email-update    3.8 末尾: アカウントのメールを AWS の側で変え、parameter を合わせる（-usecase・-env）
//	account-quota-check    3.8 手順2: アカウント数の上限の確認（-usecase）
//	member-accounts-check  3.8 手順4.1: メンバーアカウントが期待する OU に ACTIVE で在り、共有のアカウントの ID の parameter の env ごとの ID がそのアカウントを指す（-usecase。-ids でアカウントの ID も出す）
//	stacksets-access       3.5: StackSets の信頼アクセスを有効にする
//	stacksets-access-check 3.5 の確認
//	stack-instances-check  3.5 の昇格の後: break-glass の StackSet が在り、project の StackSet がメンバーアカウントのそれぞれに CURRENT の stack instance を持つ（-usecase）
//	service-access         3.9: サービスの信頼アクセスを有効にする
//	service-access-check   3.9 の確認
//	delegated-admin-check  3.9 の昇格の後: サービスの主体のそれぞれで、委任管理者が security のアカウントだけ（-usecase）
//	inspector-preflight-check 3.9: Inspector を Organizations の policy で配る前提。資格情報が組織の管理アカウントのもので、信頼アクセスが有効で、委任管理者が
//	                       Organizations でも、宣言のリージョンのそれぞれの Inspector でも宣言の委任先のアカウントだけで、管理アカウントに
//	                       service-linked role が在る。組織の resource-based policy の有無と INSPECTOR_POLICY の状態は判定せずに出す（-usecase）
//	inspector-status       Inspector の有効化の policy を付ける前と後の観測。委任管理者の資格情報で、リージョンごとの関連づけと scan type
//	                       ごとの状態と自動の有効化の設定を、-org-profile の管理アカウントの資格情報で、INSPECTOR_POLICY の状態と
//	                       アカウントごとの実効の policy の有無を、判定せずに出す（-usecase）
//	inspector-member-status -env のメンバーアカウントの資格情報で、Inspector の service-linked role の有無と、リージョンごとの registry の
//	                       スキャンの設定の種類と規則（頻度と filter）を、判定せずに出す（-usecase）
//	inspector-check        Inspector の有効化の policy を付けた後: policy の付け先と覆うアカウントが宣言と一致し、範囲のアカウントの
//	                       実効の policy と関連づけと scan type ごとの状態が宣言どおりで、範囲の外と管理アカウントに実効の policy が
//	                       無いことを確かめる（-usecase、-org-profile）
//	guardduty-check        GuardDuty の有効化の policy を付けた後: 組織の管理アカウントの資格情報で、Root で GUARDDUTY_POLICY が
//	                       有効で、policy の付け先（宣言の OU と、直に付く管理アカウント）と覆うアカウントが宣言と一致し、範囲の
//	                       アカウントと管理アカウントの実効の policy が宣言のリージョンと保護プランのとおりで、範囲のメンバーが
//	                       宣言の OU の直下に在り、範囲の外に実効の policy が無いことを確かめる。アカウントは組織が共有する
//	                       アカウントの ID の対応表で env へ解く（-usecase）
//	guardduty-member-check -env のメンバーアカウント（対応表の -env の ID と比べる）か管理アカウント（-env admin。組織の管理
//	                       アカウントと比べ、その対応表に宣言のメンバーの env が揃うことを求める）の資格情報で、宣言のリージョンのそれぞれに
//	                       detector がちょうど1つ ENABLED で在り、宣言の保護プランと Runtime Monitoring の agent の管理が ENABLED で、
//	                       GuardDuty の service-linked role が在ることを確かめる。ManagedBy と宣言の外の保護プランは判定せずに出す（-usecase）
//	ram-sharing            3.11: RAM の組織との共有を有効にする
//	ram-sharing-check      3.11 の確認
//	organization-check     3.2: 組織の機能、Root の policy の種類、Root の直下の OU、IAM の組織の機能（-usecase）
//	identity-center-check  3.3 手順1 の確認: 組織の管理アカウントのインスタンスが ACTIVE でただ1つ在る
//	identity-center-user-check 3.3 手順4 の確認: user が在り、その ID を出す。user の名前に環境の接尾辞が無い（-usecase・-user）
//	identity-center-principals 3.3 手順6: 割当の主体の parameter を、label と user 名・group 名から ID を引いて置き直す（-users・-groups）
//	break-glass-login      3.4 手順1: パスワードの無い break-glass の user に、伏せて打ち込んだパスワードを置く（-usecase）
//	break-glass-check      3.4 の確認: パスワードと FIDO の MFA だけが在り、アクセスキーが無く、password policy が宣言どおり（-usecase）
//	break-glass-usage-check 3.6 の忘れ: break-glass の user のサインインと role の引き受けが45日以内（-usecase）
//	staging-placement-check 3.7 手順1 の後: 組織の管理アカウントの資格情報で、sandbox のアカウントの親が PolicyStaging で、
//	                       PolicyStaging に直接付く policy が宣言の一覧と一致する（-usecase）
//	staging-probe          3.7 手順2: PolicyStaging の SCP の拒否を確かめる。配置の確かめに -org-profile を使う。試す要求が
//	                       無ければ前提と試さない一覧を出して 2 で終わる（-usecase・-org-profile）
//	organization-baseline-deny-probe 3.18: 通常の配置の sandbox で、break-glass の role への SCP の明示の拒否を行ごとに確かめる。
//	                       配置の確かめに -org-profile を使う（-usecase・-org-profile）
//	ec2-report             3.15 手順1: report の role の資格情報で、EC2 の account status report を始め、ReportId を出す
//	                       （-usecase。-env か -ou のちょうど1つ）
//	ec2-report-check       3.15 手順2: ec2-report が出した ReportId の report を、終わるまで待ち、要約を ec2-defaults と突き合わせる
//	                       （-usecase・-report-id。-env か -ou は ec2-report と同じ）
//	ec2-report-cancel      3.15: 走っている report を止める
//	ec2-impact             3.15 手順3: -env のメンバーアカウントの資格情報で、使えるすべてのリージョンの、ec2-defaults を付けると
//	                       変わって困る resource（公開の snapshot・AMI、HttpTokens が optional の起動テンプレート・起動設定・
//	                       instance と IMDSv1 の利用）を読む。資格情報のアカウントは、-org-profile（管理アカウントの read-only の
//	                       profile）で組織から引いた <project>-<env> の ID と比べる（-usecase・-env・-org-profile。-ids で ID も出す）
//	ec2-defaults-check     3.15 手順5: ec2-defaults を付けた後に、-env のメンバーアカウントの資格情報で、使えるすべてのリージョンの、
//	                       ec2-defaults が値を課す項目のそれぞれが、課した値であり declarative policy の管理であることを確かめる。
//	                       資格情報のアカウントは ec2-impact と同じく比べる（-usecase・-env・-org-profile）
//	output-read-check      3.12 手順9: -env のアカウントで、plan と apply の出力の全文を、読み手の permission set
//	                       （terraform_plan）の role が取り出せ、-deny-profiles の permission set の role（read_only。
//	                       管理アカウントでは organization_admin も）が AccessDenied で読めず、読み手が identity root の
//	                       state を読めないことを確かめる。資格情報のアカウントは、Bucket の名前（env とアカウントを含む）が
//	                       在ることでだけ確かめる（-usecase・-env・-deny-profiles。-region はその identity root の region）
//	service-handoff-set    サービス基盤への引き渡し: 払い出しの契約の parameter から、受け側の3つの environment に secret を gh で置く（-env・-repo）
//	service-handoff-check  サービス基盤への引き渡しの確認: 受け側の3つの environment に、管理する secret（apply は6つ、ほかは5つ）がそろう（-env・-repo、-since は必須で set が出した基準の時刻）
//	member-env-secrets     メンバーの立ち上げ: メンバーの environment に secret AWS_ACCOUNT_ID（組織の <project>-<env> のアカウントの ID）を gh で置く（-environments・-repo。在れば -replace のときだけ置き直す）
//
// 入口（bootstrap の手順書。資格情報は bootstrap の一時 IAM user）:
//
//	bootstrap-contacts     2-1: 主の連絡先と、BILLING・OPERATIONS・SECURITY の代替連絡先を置く
//	bootstrap-anomaly-tag  2-4: AWS services monitor とその subscription に tag <project>:bootstrap を付ける
//	bootstrap-env-secrets  段4・段5: admin の environment に secret AWS_ACCOUNT_ID を gh で置く（-environments・-repo。在れば -replace のときだけ置き直す）
//
// 入口（ops-notification の手順書。-env はそのアカウントの env、-region はその workload root の provider の region、
// -usecase は usecases/ops-notification）:
//
//	ops-chatbot-role-check   1 の前提: Chatbot の service-linked role が在る
//	ops-workspace-check      3.2 手順4・3.3 手順1: ENABLED の Slack の workspace が在り、その team ID を出す（-usecase）
//	ops-subscriptions-check  3.4 手順1: 2つの Topic のそれぞれに Chatbot の購読がちょうど1つ在る（-usecase）
//	ops-resubscribe          3.4 手順2: 購読の無い Topic を Chatbot の構成から外して保存し、足し直して保存する（-usecase）
//
// 入口（organization-baseline の手順書の、state-backend の旧の出力の鍵の退役。-usecase は usecases/state-backend。-env と
// -region は受けず、env と region は -profiles の env と、その identity root の provider から決める）:
//
//	state-backend-output-key-versions 6つの env の、読み取りの permission set（read_only）の role の資格情報（-profiles）で、
//	                         18の出力の Bucket の既定の鍵と全版の鍵を読み、旧の出力の鍵の版が無いことを判定する。
//	                         -require-switched なら払い出しの Bucket の既定の鍵が払い出しの state の鍵であることを求める
//	state-backend-output-key-retire   6つの env の break-glass の role の資格情報（-profiles）と読み取りの資格情報（-read-profiles）で、
//	                         全 env の前提を読み取りだけで確かめてから、-apply なら旧の出力の鍵9本の削除を予約し alias を消す。
//	                         払い出しの3本は、今の Key Policy を tmp/owner/b3-retire/ に控えてから BreakGlassKeyRetire の文を足す。
//	                         -evidence の統括の記録は、形と揃いだけを確かめ、記録が事実であることは確かめない（gh を起動しない）
//
// 入口（security-tooling の手順書。資格情報は security のアカウントのもの、-region はその workload root の provider の region、
// -usecase は usecases/security-tooling）:
//
//	sectool-notification-check  GuardDuty の finding の通知の rule・target・dead-letter queue・鍵・alarm が在り、alarm が ALARM でない
//	sectool-aggregator-check    Config の組織の aggregator が1つ在り、source の状態が成功で、宣言のアカウントのデータが集まっている
//	                            ことを読み、queue の message の数と、CloudWatch に在る rule の metric の名前を出す（-usecase）
//	sectool-sample-findings     security の break-glass の role の資格情報で、provider の region の detector に sample finding を
//	                            1つ作る。届くことは人が Slack で見る（-usecase）
//	sectool-export-check        使うリージョン（-region と us-east-1）の各リージョンに GuardDuty の detector と finding の書き出し先が
//	                            1つずつ在り、書き出し先が GuardDuty の受けの Bucket へ書き出せている（PUBLISHING）ことを、読み取りだけで確かめる（-usecase）
//	sectool-macie-check         使うリージョン（-region と us-east-1）の各リージョンで、security の Macie の session が ENABLED で、
//	                            委任管理者の組織の設定の autoEnable が true で、共有のアカウントの ID の一覧の security のほかの
//	                            アカウントのそれぞれがメンバーとして Enabled で、自動の機微データ検出が ENABLED かつメンバーへの
//	                            自動の有効化が ALL であることを、読み取りだけで確かめる（-usecase）
//	sectool-access-analyzer-check  使うリージョン（-region と us-east-1）の各リージョンで、type が ORGANIZATION の IAM Access
//	                            Analyzer の analyzer が宣言の名前の1つだけで、ACTIVE であることを、読み取りだけで確かめる（-usecase）
//	sectool-macie-members       security の資格情報と、-org-profile の管理アカウントの資格情報で、使うリージョンの各リージョンの、
//	                            共有のアカウントの ID の一覧の security のほかのアカウントのうち Macie のメンバーでないものを、
//	                            組織の一覧のメールで委任管理者のメンバーに足す。メールは引数にも出力にも載せない（-usecase）
//	sectool-retired-regions-check   security の資格情報で、使うリージョン（-region と us-east-1）の外の各リージョンに GuardDuty の
//	                            detector と Security Hub が無いことを、読み取りだけで確かめる
//	sectool-retired-regions-disable security の break-glass の role の資格情報で、使うリージョンの外の各リージョンの finding の無い
//	                            detector を消し、Security Hub を無効にする。finding の在る detector は消さない
//	sectool-dlq-read            読み手の permission set の role の資格情報で、dead-letter queue の message を受け取り、失敗の理由と
//	                            finding の ID を出す。消さない（-usecase）
//	sectool-alarm-notify        security の break-glass の role の資格情報で、使用の alarm を1つ（-kind <種類>、省けば宣言の先頭）
//	                            ALARM にし、Slack を見るよう促し、OK に戻ったことを確かめる。届くことは人が Slack で見る（-usecase）
//
// 入口（account-baseline の手順書。-env はそのアカウントの env、-region はその workload root の provider の region、
// -usecase は usecases/account-baseline）:
//
//	account-baseline-preflight-check  配線の前: Config の service-linked role が無く、使うリージョン（provider のリージョンと us-east-1）のそれぞれに recorder と delivery channel が無い（Config を置かない env は対象の外）
//	account-baseline-security-contact 配線の前: 代替の連絡先の parameter を、伏せて打ち込んだ値で置く（値は出さない）
//
// 入口（finops の手順書。-env は finops を配線するメンバーアカウントの env、-region はその workload root の provider の
// region、-usecase は usecases/ops-notification）:
//
//	finops-preflight-check  配線の前: そのアカウントに env の ops-notification の Topic が在り、anomaly monitor と subscription と予算が無い（admin は対象の外）
//
// 入口（dns-zone の手順書。-env は zone を置くアカウントの env、-zone は zone の名前、-usecase は usecases/dns-zone）:
//
//	dns-delegation-values  3.2: 子の zone の NS と DS を、prd の delegations に書く形で出す（-env は dev か stg。DS に12桁続く数字が在れば -ids）
//	dns-signing-check      3.5・4 の確認: 署名が SIGNING で、KSK がただ1つ ACTIVE で、その KMS の鍵が要件に合う
//	dns-ksk-activate       4 手順3: ACTION_NEEDED の KSK を有効に戻す
//	dns-registrar-ns       3.4: Route 53 Domains の registrar の NS を zone の NS に替える（-env prd）
//	dns-registrar-ds       3.4: Route 53 Domains の registrar に zone の KSK の DS を足す（-env prd。NS の後）
//
// 入口（audit-evidence の手順書）:
//
//	audit-vault-check        書き手の前の確認: log-archive の資格情報で、保管庫の Object Lock の既定の保持、Bucket Policy の文の
//	                         Sid と Effect、配信の途絶の alarm、アクセスログの delivery と、Config の配信元が在れば受けの Bucket の
//	                         Object Lock が無いこと、Bucket Policy の文の Sid と Effect、保管庫への複製のルール、複製の失敗と
//	                         滞りの alarm、GuardDuty の書き手を渡せば GuardDuty の受けの Bucket の同じ行と、detector のリージョン
//	                         ごとの folder（-usecase は保管庫を呼ぶ workload root の env/log-archive。Bucket Policy の文はその
//	                         module の source の2つの policy.tf から読む）
//	audit-describe-key-check 書き手の前の確認: 組織の管理アカウントの資格情報で、log-archive の証跡の鍵の DescribeKey が alias の
//	                         ARN では通り、key の ARN では拒まれる
//	audit-writer-check       書き手の後の確認: log-archive の資格情報で、組織の trail が配信した object の保持が既定の保持
//	                         （COMPLIANCE・retention_days の日数）で、Config の配信元が在れば、宣言の配信元と受けの Bucket の
//	                         Bucket Policy の配信元が一致し、配信元の env ごとに、配信した object が受けの Bucket に在り、保管庫の
//	                         replica の保持が COMPLIANCE で期限が受けの Bucket での作成から retention_days の日数以上で、複製の
//	                         失敗と滞りの alarm が ALARM でなく、配信の途絶の alarm が OK（-usecase は audit-vault-check と同じ。
//	                         -since <UTC の時刻> を渡せば、Config の配信をその時刻以後のものに限る）
//	audit-config-replication-retry 複製の失敗の後: log-archive の資格情報で、受けの Bucket の複製の状態が FAILED の版を保管庫へ
//	                         運ぶ S3 Batch Replication の job を作り、その ID を出す
//	audit-config-replication-retry-check audit-config-replication-retry の後: log-archive の資格情報で、その入口が作った最新の
//	                         job が Complete で、失敗した task が無く、運んだ版が在る
//	audit-guardduty-replication-retry GuardDuty の受けの Bucket の複製の失敗の後: audit-config-replication-retry と同じ（-usecase
//	  は audit-vault-check と同じ。複製のルールは、対応表から local.guardduty_retired_envs の env を除いたアカウントごと）
//	audit-guardduty-replication-retry-check audit-guardduty-replication-retry の後: audit-config-replication-retry-check と同じ
//	audit-guardduty-replication-backfill GuardDuty の複製のルールが無い間に届いた版の後: log-archive の資格情報で、複製の状態を
//	  持たない版を版ごとに出してから、保管庫へ運ぶ S3 Batch Replication の job を作る（-usecase は retry と同じ）
//	audit-guardduty-replication-backfill-check audit-guardduty-replication-backfill の後: 最新の job と、版ごとの複製の状態と
//	  保管庫の replica の保持（-usecase は retry と同じ）
//	audit-guardduty-retire-drain-check finding のアカウントを外す前: log-archive の資格情報で、-env のアカウントの
//	  AWSLogs/<アカウント>/GuardDuty/ の下の現行・非現行の版（0 byte の版を含む）を終わりまで読み、どれも複製の状態が COMPLETED で、
//	  保管庫に同じ key と version ID の replica が COMPLIANCE の期限内の保持付きで在る（-usecase は retry と同じ。-env は外す env）
//	audit-guardduty-retire-removal-check workload root が -env を外した昇格の後: log-archive の資格情報で、その env の複製の失敗と
//	  滞りの alarm がどの種類にも無く、残すアカウントの複製のルールと、名前の接頭辞で3つの種類とも読んだ複製の alarm（ほかの
//	  alarm が無く、どれもそのルールの metric を見る）が宣言と一致し、外した env のほかの prefix がどれも複製のルールに運ばれる
//	  （-usecase と -env は drain-check と同じ）
//
// 入口（ops-ledger の手順書。-usecase は記録の Bucket を呼ぶ workload root の env/log-archive）:
//
//	ops-ledger-stage2-check  identity root の段2 の前: log-archive の資格情報で、記録の鍵の alias が Enabled の鍵を指し、Key Policy
//	                         の CrossAccountDescribeKey の文が log-archive のほかの env のアカウントの root に alias を指した
//	                         DescribeKey だけを許し、記録の Bucket の既定の保持が COMPLIANCE・retention_days の日数（その module の字面）
//
// env の一覧、OU の階層、メールの形、break-glass の user と role と password policy、委任管理者のサービスの主体、
// ops-notification の Topic と Chatbot の構成の名前と Chatbot の region、dns-zone の env の一覧と zone の名前と
// 委任の NS と DS の形、audit-evidence の保管庫の保持の日数と Config の配信元の数と Bucket Policy の文、account-baseline の
// Config を置く env と既定のリージョンの集合と代替の連絡先の key と validation は、-usecase の Terraform から毎回読む。
//
// 終了コードは、0 が完了か確認の一致、1 が確認の NG か、実環境の状態が前提に合わず書かなかったこと（OU や
// Root が決まらない、同じ名前のアカウント、使われているメール、在るアカウントのメールの変更、Chatbot の構成や
// zone や KSK や registrar の状態、String でない代替の連絡先の parameter、Config の受けの Bucket と複製のルールと
// Batch Replication の role の状態、sandbox の break-glass の role のセッションでない資格情報、ec2-impact・ec2-defaults-check の
// -env のアカウントでない資格情報、output-read-check の permission set の role でない資格情報と足りない -deny-profiles、
// member-email-update・ec2-report・ec2-impact・ec2-defaults-check の対応表に無い env）、2 がそれ以外（引数の誤り、ほかの入口の宣言に無い
// env や zone の名前、Config を置かない env、PolicyStaging で試す SCP の文が無いこと、入力したメールや連絡先や確認コードの形の誤り、伏せた2回の入力の
// 不一致、確認の入力の不一致、aws の失敗、読めない応答）。-ids を付けない限り、12桁の数字（アカウント ID）は伏せる。
package main

import (
	"crypto/rand"
	"errors"
	"flag"
	"io"
	"os"
	"regexp"
	"sync"
	"time"

	"golang.org/x/term"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	accountPattern = regexp.MustCompile(`[0-9]{12}`)

	errUsage = xerrors.New("使い方: setup <入口> -project <project> -region <region> [-usecase <dir>] [-env <env>] [-user <user>] [-users <label>=<名前>,...] [-groups <label>=<名前>,...] [-zone <zone>] [-ou <OU 名>] [-report-id <ReportId>] [-org-profile <profile>] [-deny-profiles <profile>,...] [-kind <種類>] [-ids]（入口は scripts/setup/main.go の冒頭）")
)

type deps struct {
	aws      awsFunc
	getenv   func(string) string
	readFile func(string) ([]byte, error)
	// writeFile は、入口が後の確認のために残す記録を、setupRecordDir の下の名前へ書く。
	writeFile func(string, []byte) error
	stdin     io.Reader
	isTTY     bool
	hidden    func() ([]byte, error)
	begin     func() (func(), error)
	gh        ghFunc
	now       func() time.Time
	sleep     func(time.Duration)
	// plan は、SCP の試しの一覧を差し替える。nil なら scpProbePlan を使う。
	plan *scpPlan
	// readBackup・writeBackup は、払い出しの鍵の Key Policy の控えを retireBackupDir の下で読み書きする。
	readBackup  func(string) ([]byte, bool, error)
	writeBackup func(string, []byte) error
}

type options struct {
	entry   string
	project string
	region  string
	usecase string
	env     string
	user    string
	users   string
	groups  string
	zone    string
	showIDs bool
	// ou は、Root の直下の OU の名前。reportID は、ec2-report が出した ReportId。
	ou       string
	reportID string
	plan     scpPlan
	// orgProfile は、組織の管理アカウントの profile。orgAWS は、その profile で aws を起動する client。
	orgProfile string
	orgAWS     *client
	// denyProfiles は、全文を読めないことを確かめる相手の profile（コンマ区切り）。denyAWS は、その profile ごとの client。
	denyProfiles string
	denyAWS      []*client
	// profiles は、perProfile の入口が受ける「<env>=<profile>」の空白区切りの並び。
	profiles string
	// readProfiles は、state-backend-output-key-retire が版の照合と読み取りに使う「<env>=<profile>」の並び（read_only の
	// permission set）。evidence は、その入口が受ける統括の記録の file。
	readProfiles string
	evidence     string
	// requireSwitched は、state-backend-output-key-versions が「予約の前」の判定をするか。
	requireSwitched bool
	// readBackup・writeBackup は、払い出しの鍵の Key Policy の控えを読み、初回だけ書く。
	readBackup  func(string) ([]byte, bool, error)
	writeBackup func(string, []byte) error
	// since は、audit-writer-check が Config の配信を「この時刻以後」に限る UTC の時刻。空なら限らない。
	since string
	// kind は、sectool-alarm-notify が状態を倒す使用の alarm の種類。空なら宣言の先頭。
	kind string

	environments string
	repo         string
	replace      bool
	// apply は、-apply を受ける入口が書くか（無ければ読み取りの結果を出すだけ）。
	apply bool

	readFile  func(string) ([]byte, error)
	writeFile func(string, []byte) error
	getenv    func(string) string
	gh        ghFunc
	now       func() time.Time
	sleep     func(time.Duration)
}

// entry は、1つの入口。writes はその入口が起動してよい書き込みの操作（"<service> <operation>"）で、確認は空。
// namedReads は、その入口が名指しした、動詞が get-・list-・describe- でない読み取りの操作（ADR-0702 決定26）。
// usecase は、その入口が organization-baseline の Terraform を読むか。terraform は、その入口がほかのユースケースの
// Terraform を -usecase から自分で読むか（run は読まない）。
type entry struct {
	writes            []string
	namedReads        []string
	usecase           bool
	terraform         bool
	needsEnv          bool
	needsUser         bool
	needsPrincipals   bool
	needsZone         bool
	needsEnvironments bool
	// needsRepo は、-environments を受けずに -repo を必ず受けるか（service-handoff- の入口）。
	needsRepo bool
	// quietCaller は、書き込みの前提の確認の aws の失敗を、センチネルと操作の名前だけにするか。
	quietCaller bool
	// needsTarget は、-env か -ou のちょうど1つを受けるか（-env は needsEnv の代わりにここで受ける）。
	needsTarget   bool
	needsReportID bool
	// ids は、その入口が -ids（12桁の数字を伏せない）を受けるか。
	ids bool
	// needsOrgProfile は、-org-profile を必ず受けるか。
	needsOrgProfile bool
	// needsDenyProfiles は、-deny-profiles を必ず受けるか。
	needsDenyProfiles bool
	// since は、その入口が -since（省ける）を受けるか。
	since bool
	// kind は、その入口が -kind（省ける）を受けるか。
	kind bool
	// apply は、その入口が -apply（省ける。無ければ書かない）を受けるか。
	apply bool
	// perProfile は、-env・-region と make の AWS_PROFILE の代わりに、-profiles（<env>=<profile> の並び）を必ず受け、入口が
	// profile ごとの client で回るか。資格情報の主体の確かめも、入口が profile ごとに行う。
	perProfile bool
	// readProfiles・evidence は、-read-profiles・-evidence を必ず受けるか。requireSwitched は、-require-switched（省ける）を
	// 受けるか。
	readProfiles    bool
	evidence        bool
	requireSwitched bool
	// bootstrap は、組織より前の bootstrap の手順で、資格情報が一時 IAM user であることを書き込みの前提にするか。
	bootstrap bool
	// account は、各アカウントで行う手順で、資格情報の主体とアカウントを出すことだけを書き込みの前提にするか
	// （組織の管理アカウントであることを求めない）。
	account bool
	// sandbox は、資格情報が sandbox のアカウントの break-glass の role のセッションであることを、書き込まない入口でも
	// 前提にするか。
	sandbox bool
	// ec2Report は、資格情報が組織の管理アカウントの report の role のセッションであることを、書き込まない入口でも
	// 前提にするか。
	ec2Report bool
	// orgDeny は、資格情報が ACTIVE の sandbox の break-glass の role のセッションで、sandbox が通常の配置に在ることを前提に
	// するか（organization-baseline-deny-probe）。
	orgDeny bool
	run     func(o options, c *client, t *terminal, org organization) error
}

var entries = map[string]entry{
	"member-emails": {
		writes: []string{"ssm put-parameter"}, usecase: true,
		run: putMemberEmails,
	},
	"member-emails-check": {
		usecase: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkMemberEmails(o, c, t.out, org)
		},
	},
	"member-email-update": {
		writes:  []string{"organizations enable-aws-service-access", "account start-primary-email-update", "account accept-primary-email-update", "ssm put-parameter"},
		usecase: true, needsEnv: true,
		run: updateMemberEmail,
	},
	"account-quota-check": {
		usecase: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkAccountQuota(o, c, t.out, org)
		},
	},
	"member-accounts-check": {
		usecase: true, ids: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkMemberAccounts(o, c, t.out, org)
		},
	},
	"stacksets-access": {
		writes: []string{"cloudformation activate-organizations-access"},
		run: func(o options, c *client, t *terminal, _ organization) error {
			return enableStackSetsAccess(o, c, t)
		},
	},
	"stacksets-access-check": {
		run: func(_ options, c *client, t *terminal, _ organization) error {
			return checkStackSetsAccess(c, t.out)
		},
	},
	"stack-instances-check": {
		usecase: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkStackInstances(o, c, t.out, org)
		},
	},
	"service-access": {
		writes: []string{"organizations enable-aws-service-access"},
		run: func(o options, c *client, t *terminal, _ organization) error {
			return enableServiceAccess(o, c, t)
		},
	},
	"service-access-check": {
		run: func(_ options, c *client, t *terminal, _ organization) error {
			return checkServiceAccess(c, t.out)
		},
	},
	"ram-sharing": {
		writes: []string{"ram enable-sharing-with-aws-organization"},
		run: func(o options, c *client, t *terminal, _ organization) error {
			return enableRAMSharing(o, c, t)
		},
	},
	"ram-sharing-check": {
		run: func(_ options, c *client, t *terminal, _ organization) error {
			return checkRAMSharing(c, t.out)
		},
	},
	"delegated-admin-check": {
		usecase: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkDelegatedAdmin(o, c, t.out)
		},
	},
	"inspector-preflight-check": {
		terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkInspectorPreflight(o, c, t.out)
		},
	},
	"inspector-status": {
		namedReads: []string{inspectorStatusRead}, usecase: true, needsOrgProfile: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return showInspectorStatus(o, c, t.out, org)
		},
	},
	"inspector-member-status": {
		terraform: true, needsEnv: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return showInspectorMemberStatus(o, c, t.out)
		},
	},
	"inspector-check": {
		namedReads: []string{inspectorStatusRead}, usecase: true, needsOrgProfile: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkInspector(o, c, t.out, org)
		},
	},
	"guardduty-check": {
		usecase: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkGuardDuty(o, c, t.out, org)
		},
	},
	"guardduty-member-check": {
		usecase: true, needsEnv: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkGuardDutyMember(o, c, t.out, org)
		},
	},
	"organization-check": {
		usecase: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkOrganization(o, c, t.out)
		},
	},
	"identity-center-check": {
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkIdentityCenter(o, c, t.out)
		},
	},
	"identity-center-user-check": {
		usecase: true, needsUser: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkIdentityCenterUser(o, c, t.out, org)
		},
	},
	"identity-center-principals": {
		writes: []string{"ssm put-parameter"}, needsPrincipals: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return putPrincipals(o, c, t)
		},
	},
	"break-glass-login": {
		writes: []string{"iam create-login-profile"}, usecase: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return setBreakGlassLogin(o, c, t)
		},
	},

	"break-glass-check": {
		usecase: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkBreakGlass(o, c, t.out)
		},
	},
	"bootstrap-contacts": {
		writes: []string{"account put-contact-information", "account put-alternate-contact"}, bootstrap: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return setContacts(o, c, t)
		},
	},
	"bootstrap-anomaly-tag": {
		writes: []string{"ce tag-resource"}, bootstrap: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return tagAnomaly(o, c, t)
		},
	},
	"bootstrap-env-secrets": {
		writes: []string{"gh secret set"}, bootstrap: true, needsEnvironments: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return setEnvSecrets(o, c, t, o.gh, false)
		},
	},
	"member-env-secrets": {
		writes: []string{"gh secret set"}, needsEnvironments: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return setEnvSecrets(o, c, t, o.gh, true)
		},
	},
	"ops-ledger-env-secrets": {
		writes: []string{"gh secret set"}, account: true, needsEnvironments: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return setOpsLedgerSecrets(o, c, t, o.gh)
		},
	},
	"service-handoff-set": {
		writes: []string{"gh secret set"}, account: true, needsEnv: true, needsRepo: true, quietCaller: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return setServiceHandoffEntry(o, c, t)
		},
	},
	"service-handoff-check": {
		needsEnv: true, needsRepo: true, since: true,
		run: func(o options, _ *client, t *terminal, _ organization) error {
			return checkServiceHandoffEntry(o, t.out)
		},
	},
	"break-glass-usage-check": {
		usecase: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkBreakGlassUsage(o, c, t.out)
		},
	},
	"ops-chatbot-role-check": {
		needsEnv: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkChatbotRole(o, c, t.out)
		},
	},
	"ops-workspace-check": {
		terraform: true, needsEnv: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkSlackWorkspaces(o, c, t.out)
		},
	},
	"ops-subscriptions-check": {
		terraform: true, needsEnv: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkChatbotSubscriptions(o, c, t.out)
		},
	},
	"ops-us-east-1-retire": {
		writes: []string{"sns delete-topic", "kms schedule-key-deletion", "kms delete-alias"}, terraform: true, apply: true, perProfile: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return retireOpsUsEast1All(o, c, t)
		},
	},
	"state-backend-output-key-versions": {
		namedReads: []string{headObjectRead}, terraform: true, perProfile: true, requireSwitched: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkOutputKeyVersions(o, c, t)
		},
	},
	"state-backend-output-key-retire": {
		writes: []string{"kms put-key-policy", "kms schedule-key-deletion", "kms delete-alias"}, namedReads: []string{headObjectRead},
		terraform: true, apply: true, perProfile: true, readProfiles: true, evidence: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return retireOutputKeys(o, c, t)
		},
	},
	"ops-resubscribe": {
		writes: []string{"chatbot update-slack-channel-configuration"}, terraform: true, needsEnv: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return resubscribeChatbot(o, c, t)
		},
	},
	"sectool-notification-check": {
		terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkFindingNotification(o, c, t.out)
		},
	},
	"sectool-aggregator-check": {
		terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkAggregator(o, c, t.out)
		},
	},
	"sectool-sample-findings": {
		writes: []string{"guardduty create-sample-findings"}, terraform: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return createSampleFinding(o, c, t)
		},
	},
	"sectool-export-check": {
		terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkFindingExport(o, c, t.out)
		},
	},
	"sectool-macie-check": {
		terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkMacie(o, c, t.out)
		},
	},
	"sectool-access-analyzer-check": {
		terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkOrgAnalyzers(o, c, t.out)
		},
	},
	"sectool-macie-members": {
		writes: []string{macieCreateMember}, terraform: true, account: true, needsOrgProfile: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return addMacieMembers(o, c, t)
		},
	},
	"sectool-retired-regions-check": {
		terraform: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkRetiredRegions(o, c, t.out)
		},
	},
	"sectool-retired-regions-disable": {
		writes: []string{"guardduty delete-detector", "securityhub disable-security-hub"}, terraform: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return disableRetiredRegions(o, c, t)
		},
	},
	"sectool-alarm-notify": {
		writes: []string{"cloudwatch set-alarm-state"}, terraform: true, account: true, kind: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkUsageAlarmNotify(o, c, t)
		},
	},
	"sectool-dlq-read": {
		writes: []string{"sqs receive-message"}, terraform: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return readDLQ(o, c, t)
		},
	},
	"audit-vault-check": {
		terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkAuditVault(o, c, t.out)
		},
	},
	"audit-writer-check": {
		terraform: true, since: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkAuditWriter(o, c, t.out)
		},
	},
	"audit-describe-key-check": {
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkAuditDescribeKey(o, c, t.out)
		},
	},
	"audit-config-replication-retry-check": {
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkReplicationRetry(o, c, t.out, configLanding, failedRetry)
		},
	},
	"audit-config-replication-retry": {
		writes: []string{"s3control create-job"}, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return retryReplication(o, c, t, configLanding, failedRetry)
		},
	},
	"audit-guardduty-replication-retry-check": {
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkReplicationRetry(o, c, t.out, guarddutyLanding, failedRetry)
		},
	},
	"audit-guardduty-replication-retry": {
		writes: []string{"s3control create-job"}, terraform: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return retryReplication(o, c, t, guarddutyLanding, failedRetry)
		},
	},
	"audit-guardduty-replication-backfill-check": {
		namedReads: []string{headObjectRead}, terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkGuardDutyBackfill(o, c, t.out)
		},
	},
	"audit-guardduty-replication-backfill": {
		writes: []string{"s3control create-job"}, namedReads: []string{headObjectRead}, terraform: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return retryReplication(o, c, t, guarddutyLanding, noneBackfill)
		},
	},
	"audit-guardduty-retire-drain-check": {
		namedReads: []string{headObjectRead}, terraform: true, needsEnv: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkGuardDutyRetireDrain(o, c, t.out)
		},
	},
	"audit-guardduty-retire-removal-check": {
		terraform: true, needsEnv: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkGuardDutyRetireRemoval(o, c, t.out)
		},
	},
	"ops-ledger-stage2-check": {
		terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkOpsLedgerStage2(o, c, t.out)
		},
	},
	"staging-placement-check": {
		terraform: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkStagingPlacement(o, c, t.out)
		},
	},
	"staging-probe": {
		writes: scpProbeWrites, terraform: true, sandbox: true, needsOrgProfile: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return probeStagingPolicies(o, o.plan, c, t)
		},
	},
	"organization-baseline-deny-probe": {
		writes: scpProbeWrites, terraform: true, orgDeny: true, needsOrgProfile: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return probeOrganizationDeny(o, o.plan, c, t)
		},
	},
	"ec2-report": {
		writes: []string{"ec2 start-declarative-policies-report"}, usecase: true, needsTarget: true, ids: true, ec2Report: true,
		run: startEc2Report,
	},
	"ec2-report-check": {
		usecase: true, needsTarget: true, needsReportID: true, ids: true, ec2Report: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkEc2Report(o, c, t.out, org)
		},
	},
	"ec2-report-cancel": {
		writes: []string{"ec2 cancel-declarative-policies-report"}, ids: true, ec2Report: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return cancelEc2Report(o, c, t)
		},
	},
	"ec2-impact": {
		usecase: true, needsEnv: true, ids: true, needsOrgProfile: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkEc2Impact(o, c, t.out, org)
		},
	},
	"ec2-defaults-check": {
		usecase: true, needsEnv: true, needsOrgProfile: true,
		run: func(o options, c *client, t *terminal, org organization) error {
			return checkEc2Defaults(o, c, t.out, org)
		},
	},
	"output-read-check": {
		terraform: true, needsEnv: true, needsDenyProfiles: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkOutputRead(o, c, t.out)
		},
	},
	"account-baseline-preflight-check": {
		terraform: true, needsEnv: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkAccountBaselinePreflight(o, c, t.out)
		},
	},

	"finops-preflight-check": {
		terraform: true, needsEnv: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkFinopsPreflight(o, c, t.out)
		},
	},
	"account-baseline-default-vpc": {
		writes: defaultVpcWrites, terraform: true, needsEnv: true, account: true, apply: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return deleteDefaultVpcs(o, c, t)
		},
	},
	"account-baseline-security-contact": {
		writes: []string{"ssm put-parameter"}, terraform: true, needsEnv: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return putSecurityContact(o, c, t)
		},
	},
	"dns-delegation-values": {
		terraform: true, needsEnv: true, needsZone: true, ids: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return printDelegationValues(o, c, t.out)
		},
	},
	"dns-signing-check": {
		terraform: true, needsEnv: true, needsZone: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return checkSigning(o, c, t.out)
		},
	},
	"dns-ksk-activate": {
		writes: []string{"route53 activate-key-signing-key"}, terraform: true, needsEnv: true, needsZone: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return activateKSK(o, c, t)
		},
	},
	"dns-registrar-ns": {
		writes: []string{"route53domains update-domain-nameservers"}, terraform: true, needsEnv: true, needsZone: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return updateRegistrarNS(o, c, t)
		},
	},
	"dns-registrar-ds": {
		writes: []string{"route53domains associate-delegation-signer-to-domain"}, terraform: true, needsEnv: true, needsZone: true, account: true,
		run: func(o options, c *client, t *terminal, _ organization) error {
			return associateRegistrarDS(o, c, t)
		},
	},
}

func main() {
	begin, hidden := passwordReader(os.Stdin)

	os.Exit(execute(os.Args[1:], os.Stdout, deps{
		aws: hostAWS("aws"), getenv: os.Getenv, readFile: os.ReadFile, writeFile: writeSetupRecord, stdin: os.Stdin, isTTY: isTerminal(os.Stdin),
		hidden: hidden, begin: begin, now: time.Now, sleep: time.Sleep, gh: hostGH("gh"),
		readBackup: readRetireBackup, writeBackup: writeRetireBackup,
	}))
}

var errTerminalState = xerrors.New("端末の状態を読めません")

func passwordReader(f *os.File) (func() (func(), error), func() ([]byte, error)) {
	fd := int(f.Fd())

	return newHiddenReader(
		func() (func() error, error) {
			state, err := term.GetState(fd)
			if err != nil {
				return nil, err
			}

			return func() error { return term.Restore(fd, state) }, nil
		},
		func() ([]byte, error) { return term.ReadPassword(fd) },
	)
}

// newHiddenReader は、端末の状態を控えて戻す関数を返す begin と、打ち込みを表示せずに1行を読む read を組む。
// 戻した後の read は読まない（中断の後に表示を止め直さない）。read が戻されていないことを確かめてから
// readPassword が表示を止めるまでの間に中断が済むと、表示は止まったまま残る。readPassword の中を挟めないので、
// その窓は閉じられない。
func newHiddenReader(getState func() (func() error, error), readPassword func() ([]byte, error)) (func() (func(), error), func() ([]byte, error)) {
	var (
		mu      sync.Mutex
		stopped bool
	)

	begin := func() (func(), error) {
		restoreState, err := getState()
		if err != nil {
			return nil, xerrors.Join(errTerminalState, err)
		}

		mu.Lock()
		stopped = false
		mu.Unlock()

		return func() {
			mu.Lock()
			stopped = true
			mu.Unlock()

			// 中断の後始末で、戻せなくても続きの終了は止めない。
			_ = restoreState()
		}, nil
	}

	read := func() ([]byte, error) {
		mu.Lock()
		s := stopped
		mu.Unlock()

		if s {
			return nil, errInterrupted
		}

		return readPassword()
	}

	return begin, read
}

// isTerminal は、f が端末か。文字デバイスでも /dev/null は端末として扱わない（< /dev/null で起動した書き込みを
// 端末からの入力と取り違えない）。
func isTerminal(f *os.File) bool {
	stat, err := f.Stat()
	if err != nil || stat.Mode()&os.ModeCharDevice == 0 {
		return false
	}

	null, err := os.Stat(os.DevNull)

	return err == nil && !os.SameFile(stat, null)
}

// execute は、出力を伏せて stdout へ書き、終了コードを返す。問いは入力を待つ前に人へ見えるよう、
// 伏せる処理を通して書いたものから順に出す。
func execute(args []string, stdout io.Writer, d deps) int {
	o, _, perr := parseArgs(args)
	w := &maskWriter{w: stdout, mask: perr != nil || !o.showIDs}

	err := run(args, w, d)
	if err != nil {
		_, _ = io.WriteString(w, "❌ "+err.Error()+"\n")
	}

	return exitCode(err)
}

func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case xerrors.Is(err, errNG), xerrors.Is(err, errPrecondition), xerrors.Is(err, errEmailInUse), xerrors.Is(err, errEmailChangeNeedsUpdate),
		xerrors.Is(err, errAccountName), xerrors.Is(err, errOUNotFound), xerrors.Is(err, errNoRoot):
		return 1
	default:
		return 2
	}
}

// maskWriter は、書かれたものの12桁の数字を伏せる。問いの行は改行で終わらないので、行に分けずにそのまま伏せる。
type maskWriter struct {
	w    io.Writer
	mask bool
}

func (m *maskWriter) Write(p []byte) (int, error) {
	out := p
	if m.mask {
		out = accountPattern.ReplaceAll(p, []byte("<account>"))
	}

	if _, err := m.w.Write(out); err != nil {
		return 0, err
	}

	return len(p), nil
}

func parseArgs(args []string) (options, entry, error) {
	if len(args) == 0 {
		return options{}, entry{}, errUsage
	}

	o := options{entry: args[0]}

	e, ok := entries[o.entry]
	if !ok {
		return options{}, entry{}, xerrors.Wrap(errUsage, "入口 "+o.entry+" はありません")
	}

	fs := flag.NewFlagSet(o.entry, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.project, "project", "", "")
	fs.StringVar(&o.region, "region", "", "")
	fs.StringVar(&o.usecase, "usecase", "", "")
	fs.StringVar(&o.env, "env", "", "")
	fs.StringVar(&o.user, "user", "", "")
	fs.StringVar(&o.users, "users", "", "")
	fs.StringVar(&o.groups, "groups", "", "")
	fs.StringVar(&o.zone, "zone", "", "")
	fs.StringVar(&o.environments, "environments", "", "")
	fs.StringVar(&o.repo, "repo", "", "")
	fs.BoolVar(&o.replace, "replace", false, "")
	fs.BoolVar(&o.showIDs, "ids", false, "")
	fs.StringVar(&o.ou, "ou", "", "")
	fs.StringVar(&o.reportID, "report-id", "", "")
	fs.StringVar(&o.orgProfile, "org-profile", "", "")
	fs.StringVar(&o.denyProfiles, "deny-profiles", "", "")
	fs.StringVar(&o.since, "since", "", "")
	fs.BoolVar(&o.apply, "apply", false, "")
	fs.StringVar(&o.profiles, "profiles", "", "")
	fs.StringVar(&o.readProfiles, "read-profiles", "", "")
	fs.StringVar(&o.evidence, "evidence", "", "")
	fs.BoolVar(&o.requireSwitched, "require-switched", false, "")

	// make は省いた KIND も -kind "" で渡すので、受ける入口にだけ定義し、ほかの入口では空でも使い方の誤りにする。
	if e.kind {
		fs.StringVar(&o.kind, "kind", "", "")
	}

	if err := fs.Parse(args[1:]); err != nil {
		return options{}, entry{}, xerrors.Wrap(errUsage, err.Error())
	}

	// 空の値で渡された flag も、渡されたものとして数える。
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })

	switch {
	case fs.NArg() != 0:
		return options{}, entry{}, xerrors.Wrap(errUsage, "余分な引数があります")
	case o.project == "", o.region == "" && !e.perProfile:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-project と -region は必須です")
	case e.perProfile && (given["region"] || given["env"]):
		return options{}, entry{}, xerrors.Wrap(errUsage, "ops-us-east-1-retire と state-backend-output-key- の入口は -region と -env を受けず、env と region を -profiles の env から決めます")
	case e.perProfile != (o.profiles != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-profiles は ops-us-east-1-retire と state-backend-output-key- の入口にだけ必ず渡します")
	case !e.readProfiles && given["read-profiles"]:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-read-profiles は state-backend-output-key-retire にだけ渡します")
	case !e.evidence && given["evidence"]:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-evidence は state-backend-output-key-retire にだけ渡します")
	case !e.requireSwitched && given["require-switched"]:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-require-switched は state-backend-output-key-versions にだけ渡します")
	case e.readProfiles != (o.readProfiles != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-read-profiles は state-backend-output-key-retire にだけ必ず渡します")
	case e.evidence != (o.evidence != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-evidence は state-backend-output-key-retire にだけ必ず渡します")
	case o.requireSwitched && !e.requireSwitched:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-require-switched は state-backend-output-key-versions にだけ渡します")
	case (e.usecase || e.terraform) != (o.usecase != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-usecase は Terraform を読む入口にだけ渡します")
	case e.needsTarget && (o.env == "") == (o.ou == ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "ec2-report と ec2-report-check には -env か -ou のちょうど1つを渡します")
	case !e.needsTarget && !e.perProfile && e.needsEnv != (o.env != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-env は member-email-update と ops-・account-baseline-・finops-・dns-・ec2-report・ec2-impact・ec2-defaults-check・output-read-check・inspector-member-status・guardduty-member-check・service-handoff-・audit-guardduty-retire- の入口にだけ渡します")
	case !e.needsTarget && o.ou != "":
		return options{}, entry{}, xerrors.Wrap(errUsage, "-ou は ec2-report と ec2-report-check にだけ渡します")
	case e.needsReportID != (o.reportID != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-report-id は ec2-report-check にだけ必ず渡します")
	case e.needsOrgProfile != (o.orgProfile != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-org-profile は ec2-impact・ec2-defaults-check・inspector-status・inspector-check・sectool-macie-members・staging-probe・organization-baseline-deny-probe にだけ必ず渡します")
	case e.needsDenyProfiles != (o.denyProfiles != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-deny-profiles は output-read-check にだけ必ず渡します")
	case e.needsUser != (o.user != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-user は identity-center-user-check にだけ渡します")
	case e.needsPrincipals != (o.users != ""), o.groups != "" && !e.needsPrincipals:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-users は identity-center-principals にだけ必ず渡し、-groups もそこにだけ渡します")
	case e.needsZone != (o.zone != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-zone は dns- の入口にだけ渡します")
	case e.needsEnvironments != (o.environments != ""), (e.needsEnvironments || e.needsRepo) != (o.repo != ""):
		return options{}, entry{}, xerrors.Wrap(errUsage, "-environments と -repo は bootstrap-env-secrets・member-env-secrets・ops-ledger-env-secrets にだけ、両方を渡します（-repo は service-handoff- の入口にも、-environments なしで渡します）")
	case o.replace && !e.needsEnvironments:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-replace は bootstrap-env-secrets・member-env-secrets・ops-ledger-env-secrets にだけ渡します")
	case o.since != "" && !e.since:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-since は audit-writer-check と service-handoff-check にだけ渡します")
	case o.apply && !e.apply:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-apply は account-baseline-default-vpc と ops-us-east-1-retire と state-backend-output-key-retire にだけ渡します")
	case o.showIDs && !e.ids:
		return options{}, entry{}, xerrors.Wrap(errUsage, "-ids は member-accounts-check と dns-delegation-values と ec2-report・ec2-impact の入口にだけ渡します")
	}

	return o, e, nil
}

// newClients は、入口の書き込みの一覧と名指しの読み取りを、make が渡した profile の client にだけ与える。-org-profile の
// client（o.orgAWS）と -deny-profiles の client（o.denyAWS）には与えない。
func newClients(e entry, o *options, aws awsFunc, profile string) (*client, error) {
	if e.needsOrgProfile {
		o.orgAWS = &client{aws: aws, region: o.region, profile: o.orgProfile}
	}

	if e.needsDenyProfiles {
		deny, err := denyClients(aws, o.region, profile, o.denyProfiles)
		if err != nil {
			return nil, err
		}

		o.denyAWS = deny
	}

	return &client{aws: aws, region: o.region, writes: e.writes, namedReads: e.namedReads}, nil
}

func run(args []string, out io.Writer, d deps) error {
	o, e, err := parseArgs(args)
	if err != nil {
		return err
	}

	if e.perProfile {
		if err := noStaticCredentials(d.getenv); err != nil {
			return err
		}

		return runEntry(e, o, "", out, d)
	}

	profile, err := awsProfile(d.getenv)
	if err != nil {
		return err
	}

	return runEntry(e, o, profile, out, d)
}

// runEntry は、入口 e を走らせる。主の client は make が渡した AWS_PROFILE を引き継ぎ、profile はその名前（前提の確認の表示と、
// -deny-profiles との重なりの検査に使う）。
func runEntry(e entry, o options, profile string, out io.Writer, d deps) error {
	var err error

	o.readFile, o.writeFile, o.getenv, o.gh, o.now, o.sleep = d.readFile, d.writeFile, d.getenv, d.gh, d.now, d.sleep
	o.readBackup, o.writeBackup = d.readBackup, d.writeBackup

	o.plan = scpProbePlan
	if d.plan != nil {
		o.plan = *d.plan
	}

	var org organization

	if e.usecase {
		if org, err = readOrganization(d.readFile, o.usecase, o.project); err != nil {
			return err
		}
	}

	c, err := newClients(e, &o, d.aws, profile)
	if err != nil {
		return err
	}

	t := newTerminal(d.stdin, out, d.isTTY)
	t.hidden, t.begin = d.hidden, d.begin

	if !e.perProfile && (len(e.writes) > 0 || e.ec2Report || e.sandbox || e.orgDeny) {
		check := requireManagementAccount

		switch {
		case e.ec2Report:
			check = func(c *client, profile string, w io.Writer) error { return requireEc2ReportRole(o, c, profile, w) }
		case e.bootstrap:
			check = requireBootstrapUser
		case e.account:
			check = requireAccountCaller
		case e.orgDeny:
			check = func(c *client, profile string, w io.Writer) error { return requireOrgDenyCaller(o, c, profile, w) }
		case e.sandbox:
			check = func(c *client, profile string, w io.Writer) error {
				return requireSandboxBreakGlass(o, o.plan, c, profile, w)
			}
		}

		if err := check(c, profile, out); err != nil {
			if e.quietCaller {
				return quietHandoffAWS("sts get-caller-identity", err)
			}

			return err
		}
	}

	return e.run(o, c, t, org)
}

// setupRecordDir は、入口が後の確認のために残す記録を置く、リポジトリの tmp/ の下の directory（git が追わない）。
const setupRecordDir = "tmp/setup"

// writeSetupRecord は、作業ディレクトリ（リポジトリの直下）を os.Root として開き、その中だけで setupRecordDir を作り、
// その下の name（directory を含まない名前）へ、本人だけが読み書きできる file として b を書く。tmp と tmp/setup が
// symlink なら書かない（git が追う場所へ記録を書かない）。記録の directory を一度開き、作成・付け替え・削除をその
// handle に対して行う。一時 file は名前の衝突を避けて排他的に作り、閉じてから付け替え、どのエラーでも消す。
func writeSetupRecord(name string, b []byte) (err error) {
	root, err := os.OpenRoot(".")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()

	if err := root.MkdirAll(setupRecordDir, 0o700); err != nil {
		return err
	}

	for _, d := range []string{"tmp", setupRecordDir} {
		info, err := root.Lstat(d)
		if err != nil {
			return xerrors.Wrap(err, d)
		}

		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return xerrors.New(d + " が symlink か directory でないので、記録を書きません")
		}
	}

	dir, err := root.OpenRoot(setupRecordDir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()

	f, partial, err := createPartial(dir, name)
	if err != nil {
		return err
	}

	// umask に寄らず、付け替える前に 0600 にする。
	if err := errors.Join(f.Chmod(0o600), writeAll(f, b)); err != nil {
		return errors.Join(err, f.Close(), dir.Remove(partial))
	}

	if err := f.Close(); err != nil {
		return errors.Join(err, dir.Remove(partial))
	}

	if err := dir.Rename(partial, name); err != nil {
		return errors.Join(err, dir.Remove(partial))
	}

	return nil
}

// createPartial は、dir の中に name の一時 file を、乱数の接尾辞で排他的に作る。名前が衝突すれば別の接尾辞で数回まで
// 作り直す。
func createPartial(dir *os.Root, name string) (*os.File, string, error) {
	var err error

	for range 5 {
		partial := name + "." + rand.Text() + ".partial"

		var f *os.File

		f, err = dir.OpenFile(partial, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			return f, partial, nil
		}

		if !errors.Is(err, os.ErrExist) {
			return nil, "", err
		}
	}

	return nil, "", err
}

// writeAll は、b を w へ書く。
func writeAll(w io.Writer, b []byte) error {
	_, err := w.Write(b)

	return err
}
