// oidc-job-lint は、AWS の role を OIDC で assume する job（job の permissions に `id-token: write` を持つ job）が、
// ADR-0602・ADR-0601・ADR-0604 の制約を満たすことを検査します。
//
// 解いている問題:
//
// role の信頼条件は environment の名前で job を限る（ADR-0602 決定14）。その限定が効くのは、job の側が
// environment を字面で宣言し、役割に合った role だけを取り、plan と apply の起動条件が分かれている
// 間だけである。どれが崩れても、AWS の側の検査はすべて緑のまま通る。
//
// どの workflow にも:
//
//   - workflow 全体の permissions に id-token を置かない —— すべての job が token を取れるようになる
//   - 長期のアクセスキーを参照しない（ADR-0602 決定12）
//
// 対象の job に:
//
//   - environment を字面で宣言し、その名前が environments.json に在る
//   - `make ci-aws-credentials CI_ENV=<env> CI_ROLE=<役割> RUNNER_MODE=host` だけの run: をちょうど1回持ち、
//     `<env>-<役割>` が environment の名前と一致する。CI_ENV と CI_ROLE は、job のちょうど1つの入口
//     `make ci-<種別>-<env>-<root>` の env と、root と種別が決める role（entryCredential。ADR-0604 決定3・4・8）に一致する。
//     入口を2つ以上持てるのは下の plan の job だけで、そのときはすべての入口がこれに一致する
//   - `needs` に、同じ workflow の中で `make infra-code-gate` を走らせる job を持ち、job の if: を持つなら
//     その job の成功を条件に含め、status の関数・論理和・否定を置かない（ADR-0601 決定9）。検出の job は
//     needs:・if:・continue-on-error:・working-directory:・defaults:・env:・shell:・container:・services: を持たず、
//     run: は `make infra-code-gate`（-k と RUNNER_MODE=host だけ）に限る。ただし起動が workflow_call だけの workflow の
//     needs: を持たない job は、検出の待ちを呼び出し元へ委ねられる（delegate.go）。呼ばれた workflow は呼び出し元の
//     job の needs と if: が許すまで始まらないので、委ねてよいのは、job の直下の uses: でその workflow を呼ぶ job が
//     ./.github/workflows/ の下に1つ以上在り、そのすべてが、needs に自分の workflow の検出の job D（上の検出の job の
//     規則と、下の workflow 全体と検出の job の MAKEFLAGS・PATH・GITHUB_ENV・アンカー・defaults:・env: の規則を、呼び出し元の
//     workflow で満たすもの）を持ち、if: を持たないか、if: の値の全体がちょうど1つの ${{ }} の式で、その中身を括弧と
//     引用符の外の && で切った項の1つが空白を除いてそのまま `needs.D.result == 'success'` であるときに限る。if: が無ければ
//     needs の暗黙の success() が D の成功を待つ。呼び出し元の needs と if: は YAML の構造から読み、if: のブロックスカラー、
//     式の外の字面、2つ以上の ${{ }}、括弧と引用符の外に || を持つ式、否定した項、括弧の中だけの項は待つと数えない。ほかの
//     項（!cancelled() や括弧で包んだ論理和）は問わない。D が別の workflow に在る呼び出し元、呼び出し元が1つも無い
//     workflow、workflow_call のほかの起動を持つ workflow は委ねられず、同じ workflow の検出の job を待つ規則で見る
//   - workflow 全体と対象の job と検出の job に MAKEFLAGS・MAKEFILES・PATH を書かず、GITHUB_PATH と
//     GITHUB_ENV に書き込まず、YAML のアンカーとエイリアスを使わない。workflow 全体に defaults: と env: を、job に
//     continue-on-error:・container:・services:・defaults:・env: を、資格情報を取る step と CI の入口の step に
//     if:・continue-on-error:・shell:・working-directory: を、拒否の step に shell:・working-directory: を置かない。
//     step の env: は拒否の step と入口が読む名前（stepEnvKeys）に限り、run: を持つ step は資格情報より前の
//     役割の拒否の step・資格情報を取る step・CI の入口に限る —— どれも
//     入口を実行させないか、道具を替えるか、失敗を成功として報告させる
//   - workflow は YAML の構造でも読み、行で読む検査が読む形と一致することを確かめる（checkCanonical）。キーは
//     どこでも、デコードした名前と字面が同じ素の名前で、同じ mapping に2つ置かない。素の値は同じ行で終え（列の要素とフロー形式の中の値も）、引用符の
//     値は同じ行で閉じる。workflow・job・step・step の env: と with: の直下のキーは決まった桁に置き、その直下の値の
//     ブロックスカラーは step の run: と job の if: に限り、job の中のより深い値（step の env: と with: の下を除く）には
//     置かない。フロー形式の mapping と列は1行に収め、workflow・job・step の直下のキーは小文字で書く。step は `      - ` で始め、行の検査と YAML とで step の
//     始まりが一致する。BOM・CR・NEL・LS・PS と2つ目の文書を置かない —— これが無いと、YAML と GitHub が if: や
//     run: と読むキーや、続きの行に書いた値や、引用符の中の step を、行の検査は違う形に読む
//   - 拒否の step（refuse-untrusted・refuse-stale）は YAML の構造で読む。run: の値は literal の block scalar
//     （`run: |`）で、決まった形の行だけから成る（refuse-untrusted は untrustedCompares と untrustedOptional、
//     refuse-stale は staleLines の並び、refuse-off-default は種別の起動のイベントで組む offDefaultLines の並び）。env: はちょうど1つの mapping で、
//     比べる値の出所（refusalEnv）の名前と文字列の値をちょうど1つずつ持ち、ほかには ACCOUNT_ID の secret だけを持つ。
//     step のキーは name・id・env・run だけ（refusalKeys）で、CR を含む行を持たない —— 行で読むと、ほかのキーの値や
//     別の mapping に書いた行を env: と取り違え、エスケープや明示のキーで書いた if: を見落とす
//   - plan の job は、workflow の起動が workflow_call だけか、deploy-gate-<env>.yaml（<env> は資格情報の CI_ENV）の、
//     印 `# branch-set: deploy-env:<env>` の branches を持つ pull_request だけで、id が refuse-untrusted で if: と continue-on-error: を持たない step を
//     資格情報の取得より前に置き（ADR-0602 決定14）、terraform を `make ci-plan-*` でだけ、ちょうど1回走らせる
//     （lock を取らない経路。ADR-0604 決定8）。起動が workflow_call だけの workflow の plan の job に限り、同じ env の
//     root ごとに1つの `make ci-plan-<env>-<root>` を複数走らせてよい（checkPlanEntries）。そのときどの入口の env と
//     root が決める role も資格情報の CI_ENV と CI_ROLE に一致し、資格情報は最初の入口より前に取り、拒否の確認は資格情報の
//     後で最初の入口より前に1回だけ置く。root の網羅は、この job をその入口のすべての root で数える。
//     deploy-gate-<env>.yaml の plan の job は受付の job を待てる（ADR-0603 の
//     admin の受付の決定）。資格情報を取った後で plan の入口より前に
//     `make ci-assume-denied CI_ENV=<env> RUNNER_MODE=host` だけの run: をちょうど1回持ち、その CI_ENV は資格情報と
//     同じである —— この job の token で apply 系の role の assume が拒否されることを確かめる。この step は
//     plan と drift の job のほかに置かない
//   - apply の job は、workflow の起動が push と入力の無い workflow_dispatch だけで（ADR-0602 決定14）、
//     push に paths を持たず、concurrency を持ち、workflow 全体と job に在る concurrency が
//     すべて cancel-in-progress: false で —— 後から起動した run が、実行中の apply を途中で止めない ——、id が refuse-stale で
//     if: と continue-on-error: を持たない step を資格情報の取得より前に置き
//     （古い commit の再実行を拒む。その step は先頭を git ls-remote で取って比べ、REST API を呼ぶ道具を書かない）、terraform を `make ci-apply-*` でだけ、ちょうど1回走らせる（Policy を通った plan だけを
//     apply する経路。ADR-0604 決定11）
//   - lock の解除の job（`make ci-unlock-*` を持つ job）は、外す root の lock の解除の role（identity root は
//     unlock-identity、ほかの root は unlock）を取り、workflow の起動が
//     入力の無い workflow_dispatch だけで、cancel-in-progress: false の concurrency と refuse-stale の step を持ち、
//     terraform も他の CI の入口も走らせず、同じ workflow に plan と apply の job を置かない。concurrency の group は
//     字面で書き、`make ci-unlock-<env>-<root>` に対して `make ci-apply-<env>-<root>` を走らせるただ1つの apply の job の、
//     字面の group と一致しない —— group はリポジトリの中で workflow をまたいで共有され、同じ group では lock の解除の
//     起動が待機中の apply の run を取り消す
//   - lock を残す job（`make ci-hold-*` を持つ job）は、残す root の apply の job と同じ role（identity root は
//     apply-identity、ほかの root は apply）を取り、workflow の起動が入力の無い workflow_dispatch だけで、
//     cancel-in-progress: false の concurrency と refuse-stale の step を持ち、terraform を `make ci-hold-*` でだけ
//     1回走らせ、同じ workflow に他の CI の入口を持つ job を置かない。environment と concurrency の group は
//     字面で書き、`make ci-hold-<env>-<root>` に対して `make ci-apply-<env>-<root>` を走らせるただ1つの apply の job の
//     environment と、字面の group に一致する —— 同じ group なので apply と並んで lock を奪い合わない（ADR-0604 決定8）
//   - plan と apply と lock を残す job は lock の解除の role を取らない —— lock file を消す権限は lock の解除の job だけが持つ
//   - drift の job（`make ci-drift-*` を持つ job。ADR-0601 決定12）は、plan の role を取り、workflow の起動が schedule と
//     入力の無い workflow_dispatch だけで、id が refuse-off-default で if: と continue-on-error: を持たない step を資格情報より
//     前に置き、plan の job と同じく資格情報の後で入口より前に `make ci-assume-denied` をちょうど1回持ち、terraform を
//     `make ci-drift-*` でだけ1回走らせる。job の id は `drift-<env>-<root>` で、needs は同じ workflow の
//     `drift-target-<env>`（`make ci-target-drift CI_ENV=<env>` だけを走らせる、資格情報を持たない job）と
//     `drift-infra-code-gate-<env>`（needs をその job だけに限った検出の job）で、if: は両方の成功と
//     `needs.drift-target-<env>.outputs.promoted-<env>-<root> == 'true'` を含み、status の関数・論理和・否定を置かない。
//     drift の job と検出の job の actions/checkout は `ref: ${{ needs.drift-target-<env>.outputs.sha }}` を持つ。concurrency は字面の group で cancel-in-progress: false とし、
//     apply・lock の解除・lock を残す job の group と一致しない。drift の job を持つ workflow は、報告の job `report`
//     （`if: ${{ !cancelled() }}`、needs にすべての drift の job とその needs、`make ci-report-drift` を1回）と、
//     失敗の通知 `notify-failure` と drift の通知 `notify-drift`（どちらも needs に report、if: は決めた形だけ）と、drift の通知が
//     届いた後に issue の印を書く `mark-report`（needs に report と notify-drift、if: は決めた形だけ、資格情報を持たず
//     upsert-report-issue を使う）を持つ
//   - ops-migrate の job（`make ci-ops<mode>-<env>` を持つ job。ADR-0606 決定12）は、ci-aws-credentials と
//     ci-assume-denied を使わず（role は ops-migrate が実行 ID を session 名にして引き受ける）、入口をちょうど1回走らせ、
//     environment を字面の `<env>-<入口の role>` とし、workflow の起動は workflow_dispatch だけで、permissions は
//     contents: read と id-token: write（apply の job だけ actions: read も）に限り、検出の job を待ち、run: は入口だけで、
//     その env: は入口が読む名前（opsEnvKeys）に限り、terraform を走らせない（ops.go）。approve の行の再確認の
//     environment（`<env>-ops-approve`）の job は id-token と CI の入口を持たない。ops の job を持つ workflow は1つの env の
//     ops の入口と再確認だけを持つ
//   - 資格情報を取らない job の environment も、字面で宣言に在る
//
// job の直下の uses: で reusable workflow を呼び、permissions に id-token: write を持つ job は対象の job に数えず、
// このリポジトリの ./.github/workflows/ の下の、workflow_call だけで起動する workflow を呼び、permissions を
// contents: read と id-token: write に限ることを要求する。呼ばれた側の job が、それ自身として上の規則を受ける
// （検出の待ちだけは、上のとおり呼び出し元の job へ委ねられる）。
//
// CI の入口（登録簿の種別の `make ci-<種別>-*`）を走らせる job が対象でなければ違反にし、
// 入口の行をファイル全体で別に数えて、job の行として読めない行があれば落とす。root の網羅も、対象の job だけを数える。
//
// Pull Request の必須検査の workflow は、検査の宣言（checks.json）の required: true の検査の workflow である。
//
// 対象の job が1つも無いときと、検査の宣言に required: true の検査が無いときは、違反とは別の終了コード 2 で
// 失敗します（ADR-0702 決定13）。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/checksdecl"
	"scripts/lib/checkset"
	"scripts/lib/cientry"
	"scripts/lib/gomodules"
	"scripts/lib/harden"
	"scripts/lib/lintreport"
	"scripts/lib/workflow"
	"scripts/lib/xerrors"

	"gopkg.in/yaml.v3"
)

const (
	defaultWorkflowsDir     = ".github/workflows"
	defaultEnvironmentsFile = ".github/settings/environments.json"
	defaultRootsDir         = "env"
	refuseUntrusted         = "refuse-untrusted"
	refuseStale             = "refuse-stale"
	refuseOffDefault        = "refuse-off-default"
	eventWorkflowCall       = "workflow_call"
	revertPlanJob           = "revert-plan"
	// contentsRead は、permissions の contents の読み取りだけの行の値。
	contentsRead = "contents: read"
	// causeFormat は、読めないファイルのパスと原因を誤りへ添える文言。readFormat は、読み取りに失敗したパスを誤りへ添える文言。
	causeFormat = "%s: %v"
	readFormat  = "%s の読み取り"
	// identitySuffix と workloadSuffix は、入口の `<env>-<root>` の root の部分。env/<env>/identity/ と env/<env>/ の root を表す。
	identitySuffix = "-identity"
	workloadSuffix = "-workload"
	// jobChildIndent は、job の直下のキー（4桁の字下げ）より深い、そのキーの値の続きの行の字下げ。
	jobChildIndent = "      "
	// needsSuccessFormat は、job の if: が needs の先の job（引数）の成功を含まない違反の文言。
	needsSuccessFormat = "job の if: に needs.%s.result == 'success' を含めてください"
)

var (
	idToken = regexp.MustCompile(`^["']?id-token["']?:[ \t]*["']?write\b`)
	// idTokenKey と writeAll は、permissionsBlock とは別の経路で token を得うる行を数える。値が次の行に続く形も
	// 拾うために、値が read か none と読めない id-token の行はすべて数える。
	idTokenKey    = regexp.MustCompile(`(?:^|[\s{,])["']?id-token["']?[ \t]*:(.*)$`)
	tokenDenied   = regexp.MustCompile(`^[ \t]*["']?(?:read|none)["']?[ \t]*(?:[,}#].*)?$`)
	writeAll      = regexp.MustCompile(`\bpermissions:[ \t]*["']?write-all\b`)
	permissionsAt = regexp.MustCompile(`^( *)permissions:[ \t]*(.*?)[ \t]*(?:#.*)?$`)
	longKey       = regexp.MustCompile(`(?i)aws_access_key_id|aws_secret_access_key|aws-access-key-id|aws-secret-access-key`)
	envScalar     = regexp.MustCompile(`^ {4}environment:[ \t]*(.*?)[ \t]*(?:#.*)?$`)
	envName       = regexp.MustCompile(`^ {6}name:[ \t]*(.*?)[ \t]*(?:#.*)?$`)
	credentials   = regexp.MustCompile(`\bmake\b.*\bci-aws-credentials\b`)
	credRun       = makeRun(`ci-aws-credentials\s+CI_ENV=` + envWord + `\s+CI_ROLE=[a-z-]+`)
	ciEnv         = regexp.MustCompile(`\bCI_ENV=(` + envWord + `)\b`)
	ciRole        = func() *regexp.Regexp {
		roles := cientry.Roles()
		for i, r := range roles {
			roles[i] = regexp.QuoteMeta(r)
		}
		return regexp.MustCompile(`\bCI_ROLE=(` + strings.Join(roles, "|") + `)(?:\s|$)`)
	}()
	// makeRun の形以外を拒む理由は scripts/README.md の oidc-job-lint の行が持つ。
	deniedRun  = makeRun(`ci-assume-denied\s+CI_ENV=` + envWord)
	deniedLine = regexp.MustCompile(`\bmake\b.*\bci-assume-denied\b`)
	ciApply    = entryRuns[cientry.Apply]
	ciEntry    = cientry.MustPattern(`\bmake\b.*\bci-`, `-[a-z0-9-]+`, cientry.Kinds()...)
	// entryToken は make の有無も名前の形も問わない。行継続・$(MAKE)・式で組んだ名前の入口も数える。
	entryToken    = cientry.MustPattern(`\bci-`, `-`, cientry.Kinds()...)
	unlockEntry   = cientry.MustPattern(`\bmake\b.*\bci-`, `-([a-z0-9-]+)`, kindOf[cientry.Unlock])
	holdEntry     = cientry.MustPattern(`\bmake\b.*\bci-`, `-([a-z0-9-]+)`, kindOf[cientry.Hold])
	otherEntry    = cientry.MustPattern(`\bmake\b.*\bci-`, `-[a-z0-9-]+`, slices.DeleteFunc(cientry.Kinds(), func(k cientry.Kind) bool { return k.Name == cientry.Hold })...)
	reimportEntry = cientry.MustPattern(`\bmake\b.*\bci-`, `-([a-z0-9-]+)`, kindOf[cientry.Reimport])
	// jobStrategy は、job の直下の strategy（matrix の展開）の行。
	jobStrategy = regexp.MustCompile(`^ {4}["']?strategy["']?\s*:`)
	applyEntry  = cientry.MustPattern(`\bmake\b.*\bci-`, `-([a-z0-9-]+)`, kindOf[cientry.Apply])
	planEntry   = cientry.MustPattern(`\bmake\b.*\bci-`, `-[a-z0-9-]+`, kindOf[cientry.Plan])
	runEntry    = cientry.MustPattern(`\bmake\b.*\bci-`, `-[a-z0-9-]+`, kindOf[cientry.Plan], kindOf[cientry.Apply], kindOf[cientry.Drift])
	driftEntry  = cientry.MustPattern(`\bmake\b.*\bci-`, `-([a-z0-9-]+)`, kindOf[cientry.Drift])
	ciDrift     = entryRuns[cientry.Drift]
	targetRun   = makeRun(`ci-target-drift\s+CI_ENV=(` + envWord + `)`)
	reportRun   = makeRun(`ci-report-drift`)
	detection   = makeRun(`infra-code-gate`)
	orderCheck  = makeRun(`resource-order-check`)
	layerCheck  = makeRun(`layer-check`)
	rootCheck   = makeRun(`root-check`)
	sourceCheck = makeRun(`deploy-source-check`)
	lockRun     = makeRun(`promotion-lock-gate`)
	// egressRun は、egress の許可の受付（ADR-0603 決定46）。
	egressRun = makeRun(`promotion-egress-gate`)
	lockCheck = regexp.MustCompile(sourceCheck.String() + `|` + lockRun.String() + `|` + egressRun.String())
	// 論理和と否定は、status の関数（workflow.StatusFunc）と同じく、検出の失敗を越えて job を走らせうる。!= は比較なので除く。
	orNot     = regexp.MustCompile(`\|\||!(?:[^=]|$)`)
	pushPaths = regexp.MustCompile(`^\s+["']?paths(?:-ignore)?["']?[ \t]*:`)
	// tf-job-lint と同じく、サブコマンドを列挙しない。terraform を入れる行（mise の tools）は起動ではないので含めない。
	// init-* / plan-* と、local.mk の init と plan の入口も terraform を走らせる。それ以外の名前の make のターゲットは字面からは選べない。
	runsTerraform = regexp.MustCompile(`\bmake\b.*\s(?:(?:tf|init|plan)-|setup-bootstrap-admin-identity-(?:init|plan)\b)|(?:^|[\s;&|(/"'])(?:terraform|tofu)["']?(?:\s|$)`)
	nameLine      = regexp.MustCompile(`^\s+(?:- )?name:`)
	// installsTF は、mise の tools: で terraform を入れる行。run: の行は、同じ字面を含んでも起動として検査する。
	installsTF   = regexp.MustCompile(`^\s+["']?tools["']?[ \t]*:.*\baqua:hashicorp/terraform\b`)
	onKey        = regexp.MustCompile(`^["']?on["']?:[ \t]*(.*?)[ \t]*(?:#.*)?$`)
	triggerKey   = regexp.MustCompile(`^ {2}([a-z_]+):[ \t]*([^#]*?)[ \t]*(?:#.*)?$`)
	inputsKey    = regexp.MustCompile(`^\s+["']?inputs["']?[ \t]*:`)
	needsScalar  = regexp.MustCompile(`^ {4}needs:[ \t]*(.*?)[ \t]*(?:#.*)?$`)
	jobKeyAt     = regexp.MustCompile(`^ {4}["']?([a-z-]+)["']?[ \t]*:[ \t]*(.*?)[ \t]*$`)
	skipsOrHides = regexp.MustCompile(`^\s+(?:- )?["']?(?:if|continue-on-error|working-directory|defaults|env|shell|container|services)["']?[ \t]*:`)
	makeFlags    = regexp.MustCompile(`\b(?:GNU)?MAKEFLAGS\b|\bMFLAGS\b|\bMAKEFILES\b`)
	pathKey      = regexp.MustCompile(`(?:^|[\s{,])["']?PATH["']?[ \t]*:`)
	stepFiles    = regexp.MustCompile(`\bGITHUB_(?:PATH|ENV)\b`)
	// restCall は REST API を呼ぶ道具と、その host を指す名前。refuse-stale はブランチの先頭を REST ではなく git で
	// 取る。字面を見るだけで、別の道具や組み立てた URL からの呼び出しまでは見えない。
	restCall = regexp.MustCompile("(?:^|[\\s;&|(/\"'$`{=:\\-\\\\])(?:gh|curl|wget)(?:[\\s;&|)\"'`}\\\\]|$)|\\bapi\\.github\\.com\\b|\\bGITHUB_(?:API|GRAPHQL)_URL\\b|\\bgithub-script\\b|\\boctokit\\b")
	// refusalFail は拒否の行の終わり。exit 1 するか、引用符の中に置換と逆引用符と逆斜線を持たない echo の後で exit 1 する。
	// echoText は、拒否の失敗の echo の引数。引用符の中に置換・逆引用符・逆斜線を持たない。
	echoText    = `"(?:[^"$` + "`" + `\\]|\$[A-Za-z_][A-Za-z0-9_]*|\$\{[A-Za-z_][A-Za-z0-9_]*\})*"`
	refusalFail = `\|\|\s*(?:exit\s+1|\{\s+echo\s+` + echoText + `\s*;\s*exit\s+1\s*;\s*\})`
	// untrustedCompares は refuse-untrusted の run: に必ず置く行、untrustedOptional は置いてよい行。比べる内容は
	// checkUntrustedBody が持つ。
	untrustedCompares = []*regexp.Regexp{refusalLine(`test "$HEAD_REPO_ID" = "$REPO_ID"`), refusalLine(`test "$ACTOR" != "dependabot[bot]"`)}
	untrustedOptional = []*regexp.Regexp{accountRefusal}
	accountRefusal    = refusalLine(`test -n "$ACCOUNT_ID"`)
	// staleLines は refuse-stale の run: の行の並び。ブランチの先頭を git ls-remote で1つに決めて head に取り、run の
	// commit と違えば失敗する。行を継ぐ3行は1つの文なので、並びごと一致させる。
	staleLines = []*regexp.Regexp{
		bodyLine(`auth=$(printf 'x-access-token:%s' "$GH_TOKEN" | base64 -w0)`),
		refusalLine(`test -n "$auth"`),
		bodyLine(`echo "::add-mask::$auth"`),
		bodyLine(`head=$(git -c "http.https://github.com/.extraheader=AUTHORIZATION: basic $auth" ls-remote "https://github.com/$REPO.git" "refs/heads/$REF" \`),
		bodyLine(`| awk -v ref="refs/heads/$REF" '$2 == ref { n++; sha = $1 } END { if (n != 1) exit 1; print sha }') \`),
		refusalLine(""),
		refusalLine(`test "$SHA" = "$head"`),
	}
	// offDefaultTail は refuse-off-default の run: の、起動の case の行の後の並び。デフォルトブランチを git ls-remote
	// --symref で1つに決めて、起動した ref と違えば失敗する。
	offDefaultTail = []*regexp.Regexp{
		bodyLine(`auth=$(printf 'x-access-token:%s' "$GH_TOKEN" | base64 -w0)`),
		refusalLine(`test -n "$auth"`),
		bodyLine(`echo "::add-mask::$auth"`),
		bodyLine(`default=$(git -c "http.https://github.com/.extraheader=AUTHORIZATION: basic $auth" ls-remote --symref "https://github.com/$REPO.git" HEAD \`),
		bodyLine(`| awk '$1 == "ref:" && $3 == "HEAD" { n++; ref = $2 } END { if (n != 1) exit 1; print ref }') \`),
		refusalLine(""),
		refusalLine(`test "$REF" = "$default"`),
	}
	// アンカーとエイリアスは、別の場所に書いた値をこの行へ持ち込む。行ごとの読み方では追えない。
	yamlAlias     = regexp.MustCompile(`(?:^|[:\-][ \t]+)[&*][A-Za-z0-9_-]+(?:[ \t]|$)|<<[ \t]*:`)
	envAt         = regexp.MustCompile(`^["']?env["']?[ \t]*:`)
	stepEnv       = regexp.MustCompile(`^ {6}(?:- | {2})["']?env["']?[ \t]*:[ \t]*(.*?)[ \t]*$`)
	stepEnvKey    = regexp.MustCompile(`^ +["']?([^"':\s]+)["']?[ \t]*:[ \t]*(.*?)[ \t]*$`)
	blockScalar   = regexp.MustCompile(`^[|>][-+0-9]*(?:[ \t]+#.*)?$`)
	stepRun       = regexp.MustCompile(`^ {6}(?:- | {2})["']?run["']?[ \t]*:`)
	stepWorkDir   = regexp.MustCompile(`^ {6}(?:- | {2})["']?working-directory["']?[ \t]*:`)
	stepShell     = regexp.MustCompile(`^ {6}(?:- | {2})["']?shell["']?[ \t]*:`)
	defaultsAt    = regexp.MustCompile(`^["']?defaults["']?[ \t]*:`)
	listItem      = regexp.MustCompile(`^ {6}- [ \t]*["']?([A-Za-z0-9_-]+)["']?[ \t]*(?:#.*)?$`)
	concurrencyAt = regexp.MustCompile(`^( *)["']?concurrency["']?[ \t]*:[ \t]*(?:#.*)?$`)
	concurrencyKy = regexp.MustCompile(`^( *)["']?concurrency["']?[ \t]*:`)
	concurrencyIs = regexp.MustCompile(`^( *)["']?concurrency["']?[ \t]*:[ \t]*([^#\s][^#]*?)[ \t]*(?:#.*)?$`)
	groupAt       = regexp.MustCompile(`^( *)["']?group["']?[ \t]*:[ \t]*(.*?)[ \t]*(?:#.*)?$`)
	noCancel      = regexp.MustCompile(`^( *)["']?cancel-in-progress["']?[ \t]*:[ \t]*false[ \t]*(?:#.*)?$`)
	stepID        = regexp.MustCompile(`^ {6}(?:- | {2})id:[ \t]*["']?([A-Za-z0-9_-]+)["']?[ \t]*(?:#.*)?$`)
	stepIf        = regexp.MustCompile(`^ {6}(?:- | {2})["']?if["']?[ \t]*:`)
	stepContinue  = regexp.MustCompile(`^ {6}(?:- | {2})["']?continue-on-error["']?[ \t]*:`)
	stepUses      = regexp.MustCompile(`^ {6}(?:- | {2})uses:`)
	anyUses       = regexp.MustCompile(`(?i)^\s+(?:-\s*)?["']?uses["']?\s*:|^\s+-?\s*\{[^}]*\buses\s*:`)
	checkoutUses  = regexp.MustCompile(`(?i)^ {6}(?:- | {2})uses:[ \t]*["']?actions/checkout@`)
	noPersist     = regexp.MustCompile(`^ {10}persist-credentials:[ \t]*["']?false["']?[ \t]*(?:#.*)?$`)
	commentLine   = regexp.MustCompile(`^\s*#`)
	// cronLine は schedule の本文の cron の1行、dailyCron は分と時を字面で持ち、日・月・曜日を * とする cron。
	cronLine  = regexp.MustCompile(`^\s+-\s+cron:\s*(?:'([^']*)'|"([^"]*)")\s*(?:#.*)?$`)
	dailyCron = regexp.MustCompile(`^([0-9]|[1-5][0-9]) ([0-9]|1[0-9]|2[0-3]) \* \* \*$`)
	// trailingComment は、素の値の後ろのコメント。素の値は空白の後の # を持たない。
	trailingComment = regexp.MustCompile(`[ \t]+#.*$`)
	// prBranches と branchesIgnore は、on.pull_request の branches と branches-ignore のキーの行。
	prBranches     = regexp.MustCompile(`^ {4}["']?branches["']?[ \t]*:`)
	branchesIgnore = regexp.MustCompile(`^ {4}["']?branches-ignore["']?[ \t]*:`)
	localWorkflow  = regexp.MustCompile(`^\./\.github/workflows/[A-Za-z0-9_.-]+\.ya?ml$`)
)

// stepEnvKeys は、資格情報を取る job の step が env: に置いてよい名前です。拒否の step が読む値と、
// 入口が読む値に限る。ほかの名前を拒む理由は scripts/README.md の oidc-job-lint の行が持つ。
var stepEnvKeys = []string{"GH_TOKEN", "REPO", "REF", "SHA", "ACCOUNT_ID", "HEAD_REPO_ID", "REPO_ID", "ACTOR", "CI_ACCOUNT_ID", "CI_PR"}

// sourceEnvKeys は、make deploy-source-check を走らせる job の step が env: に置ける名前。入口が読む値に限る。
var sourceEnvKeys = []string{"BASE_REF", "BASE_SHA", "HEAD_SHA", "DEFAULT_BRANCH", "GH_TOKEN"}

var lockEnvKeys = append(slices.Clone(sourceEnvKeys), "PR_NUMBER", "PROMOTION_LOCK_FILE")

var (
	errNoTarget    = xerrors.New("OIDC で role を assume する job が1つもありません")
	errKindMissing = xerrors.New("規則で名指す種別が lib/cientry の登録簿にありません")
	errViolations  = xerrors.New("違反があります")
	errEnvDecl     = xerrors.New("environments.json を読めません")
	errStepShape   = xerrors.New("step が `- ` の1つの mapping ではありません")
	errStepCR      = xerrors.New("step の行に CR があります。行の検査と YAML の読みとで行の切れ目が違います")
)

func main() {
	log.SetFlags(0)
	if err := run(defaultWorkflowsDir, defaultEnvironmentsFile, checksdecl.File, defaultRootsDir, checkset.Targets, os.Stdout); err != nil {
		if xerrors.Is(err, errNoTarget) || xerrors.Is(err, checksdecl.ErrNoChecks) {
			log.Printf("❌ oidc-job-lint: %v", err)
			os.Exit(2)
		}
		log.Fatalf("❌ oidc-job-lint: %v", err)
	}
}

// run は dir の workflow を検査します。checksFile は検査の宣言で、required: true の検査の workflow を Pull Request の
// 必須検査の workflow とする。rootsDir が空でなければ、その下の root ごとに CI の経路があることも見る。検査の組の入口
// （staticSet）の行は、組の一覧（targetsOf。main は lib/checkset の Targets を渡す）が含む apply の job が待つ検査の行とも数える。
func run(dir, envFile, checksFile, rootsDir string, targetsOf func(string) ([]string, error), out io.Writer) error {
	envs, err := readEnvironments(envFile)
	if err != nil {
		return err
	}
	set, err := targetsOf(staticSet)
	if err != nil {
		return err
	}
	prGateKinds := withCheckSet(applyGates, staticSet, set)
	if envs.download, err = gomodules.ReadBeside(dir); err != nil {
		return err
	}
	required, err := requiredWorkflows(checksFile)
	if err != nil {
		return err
	}
	files, sources, err := readWorkflowSources(dir)
	if err != nil {
		return err
	}
	envs.delegations = callerDelegations(sources)
	targets, findings, groups, prGates := checkWorkflows(files, sources, envs, required, prGateKinds)
	findings = append(findings, missingRequired(checksFile, dir, required, sources)...)
	findings = append(findings, checkCallees(dir, sources)...)
	findings = append(findings, checkUnlockIsolation(groups)...)
	findings = append(findings, checkHoldPairing(groups)...)
	findings = append(findings, checkDriftIsolation(groups)...)
	for _, g := range applyGates {
		findings = append(findings, checkPullRequestGate(dir, groups, prGates[g.noun], g)...)
	}
	roots := 0
	// root が1つも無いときも、違反を先に出してから errNoTarget を返す（targets == 0 と同じ順序）。
	var noRoots error
	if rootsDir != "" {
		n, f, err := checkRootCoverage(rootsDir, sources)
		roots = n
		switch {
		case xerrors.Is(err, errNoTarget):
			noRoots = err
		case err != nil:
			return err
		}
		findings = append(findings, f...)
	}
	if len(findings) > 0 {
		fmt.Fprintf(out, "❌ oidc-job-lint: %d 件の違反\n\n", len(findings))
		fmt.Fprintln(out, lintreport.Format(findings))
		return xerrors.Wrapf(errViolations, "%d 件", len(findings))
	}
	if noRoots != nil {
		return noRoots
	}
	if targets == 0 {
		return xerrors.Wrapf(errNoTarget, "%s", dir)
	}
	fmt.Fprintf(out, "✅ oidc-job-lint: OIDC で role を assume する job %d 件の environment・役割・起動条件と、root %d 件の CI の経路を確認しました\n", targets, roots)
	return nil
}

// requiredWorkflows は、検査の宣言 checksFile の required: true の検査の workflow の名前の集合を返します。宣言を読めなければ
// checksdecl.ErrDecl を、required: true の検査が無ければ checksdecl.ErrNoChecks を返す。
func requiredWorkflows(checksFile string) (map[string]bool, error) {
	raw, err := os.ReadFile(filepath.Clean(checksFile))
	if err != nil {
		return nil, xerrors.Wrapf(checksdecl.ErrDecl, causeFormat, checksFile, err)
	}
	decl, err := checksdecl.Parse(raw)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", checksFile)
	}
	required := map[string]bool{}
	for _, c := range decl.Checks {
		if c.IsRequired() {
			required[c.Workflow] = true
		}
	}
	if len(required) == 0 {
		return nil, xerrors.Wrapf(checksdecl.ErrNoChecks, "%s: required の検査がありません", checksFile)
	}
	return required, nil
}

// readWorkflowSources は、dir の直下の workflow のパスの並び（workflow.SelectFiles）と、パスごとの中身を返します。
func readWorkflowSources(dir string) ([]string, map[string]string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, xerrors.Wrapf(err, readFormat, dir)
	}
	defer func() { _ = root.Close() }()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, nil, xerrors.Wrapf(err, readFormat, dir)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sources := map[string]string{}
	files := workflow.SelectFiles(names, dir)
	for _, p := range files {
		raw, err := root.ReadFile(filepath.Base(p))
		if err != nil {
			return nil, nil, xerrors.Wrapf(err, readFormat, p)
		}
		sources[p] = string(raw)
	}
	return files, sources, nil
}

// checkWorkflows は、files の workflow ごとの検査を files の順に走らせ、対象の job の数、違反、concurrency の group の記録、
// 必須検査の workflow で検査ごとにそれを走らせる job の数（検査の noun ごと）を返します。
func checkWorkflows(files []string, sources map[string]string, envs environments, required map[string]bool, prGateKinds []gate) (int, []lintreport.Finding, []groupRecord, map[string]int) {
	var findings []lintreport.Finding
	groups := make([]groupRecord, 0, len(files))
	targets := 0
	prGates := map[string]int{}
	for _, p := range files {
		source := sources[p]
		n, f := check(p, source, envs)
		targets += n
		findings = append(findings, f...)
		_, f = checkRevertWiring(p, source)
		findings = append(findings, f...)
		_, f = checkDriftWiring(p, source)
		findings = append(findings, f...)
		groups = append(groups, groupRecords(p, source)...)
		findings = append(findings, requiredGateFindings(p, source, required, prGateKinds, prGates)...)
	}
	return targets, findings, groups, prGates
}

// requiredGateFindings は、workflow file の、prGateKinds の検査ごとの [checkRequiredGateJobs] の違反を、同じ違反を1件に
// まとめて返し、検査を走らせる job の数を prGates の検査の noun へ足します。複数の検査を走らせる job では、job 単位の
// 違反が検査ごとに同じ文で出る。
func requiredGateFindings(file, source string, required map[string]bool, prGateKinds []gate, prGates map[string]int) []lintreport.Finding {
	var findings []lintreport.Finding
	seen := map[lintreport.Finding]bool{}
	for _, g := range prGateKinds {
		n, f := checkRequiredGateJobs(file, source, required, g)
		prGates[g.noun] += n
		for _, x := range f {
			if !seen[x] {
				seen[x] = true
				findings = append(findings, x)
			}
		}
	}
	return findings
}

// missingRequired は、required の検査の workflow のうち、sources に無いものの違反を名前の順に返します。
func missingRequired(checksFile, dir string, required map[string]bool, sources map[string]string) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, w := range slices.Sorted(maps.Keys(required)) {
		if !slices.ContainsFunc(slices.Collect(maps.Keys(sources)), func(p string) bool { return filepath.Base(p) == w }) {
			findings = append(findings, lintreport.Finding{File: checksFile, Line: 1, Message: fmt.Sprintf("required の検査の workflow `%s` が %s にありません", w, dir)})
		}
	}
	return findings
}

// checkRequiredGateJobs は、workflow file が required の検査の workflow（required は検査の宣言の required: true の検査の
// workflow の名前）なら、g の検査（自己テストを持つ検査では、その両方）を走らせる job の数と、その job が検査を
// 走らせずに成功を報告しうる形の違反を返します。Pull Request でもほかの workflow からも
// 起動しない（pull_request も workflow_call も持たない）workflow は違反にし、数えない。どちらを持つべきかは
// required-check-lint が見る。
func checkRequiredGateJobs(file, source string, required map[string]bool, g gate) (int, []lintreport.Finding) {
	if !required[filepath.Base(file)] {
		return 0, nil
	}
	split := workflow.SplitJobs(source)
	on, at := triggers(split.Preamble)
	_, called := on[eventWorkflowCall]
	if _, starts := on["pull_request"]; !starts && !called {
		return 0, []lintreport.Finding{{File: file, Line: max(at, 1), Message: "required の検査の workflow が pull_request も workflow_call も持ちません。起動しないので、merge の前に走りません"}}
	}
	n := 0
	var findings []lintreport.Finding
	for _, j := range split.Jobs {
		if !runsGate(j, g) {
			continue
		}
		n++
		findings = append(findings, checkRequiredGateJob(file, j, split.Preamble, g)...)
	}
	return n, findings
}

// checkRequiredGateJob は、必須検査の job と g の検査の step が、skip も失敗の無視も別の場所や別の shell
// での実行もできないことを検査します。走らせるかどうかは検査の宣言が決め、skip された job は成功として数えられる
// ので、job に if: を置かせない。
func checkRequiredGateJob(file string, job workflow.Job, preamble []workflow.Line, g gate) []lintreport.Finding {
	finding := func(line int, format string, args ...any) lintreport.Finding {
		return lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf("job %s: ", job.ID) + fmt.Sprintf(format, args...)}
	}
	var findings []lintreport.Finding
	if _, at, ok := jobKey(job, "if"); ok {
		findings = append(findings, finding(at, "検査を走らせる必須検査の job に if: を置かないでください。走らせるかどうかは検査の宣言が決め、skip された job は成功を報告します"))
	}
	findings = append(findings, forbiddenJobKeys(job, "検査を走らせる必須検査の job に %s: を置かないでください", finding)...)
	findings = append(findings, preambleDefaultsFindings(preamble, "検査を走らせる必須検査の workflow に defaults: と env: を置かないでください。run: の shell・場所・道具を替えます", finding)...)
	findings = append(findings, makeOverrideFindings(append(slices.Clone(preamble), job.Lines...),
		"MAKEFLAGS と MAKEFILES を渡さないでください。-n や -i は何も検査せずに成功します",
		"PATH を替えないでください。make を別のものに差し替えます", finding)...)
	for _, step := range workflow.SplitSteps(job) {
		if runs, ok := stepRunLine(step); !ok || !g.marks.MatchString(runs.Text) {
			continue
		}
		for _, l := range step.Lines {
			if skipsOrRelocates(l.Text) {
				findings = append(findings, finding(l.Number, "%sの step に if:・continue-on-error:・shell:・working-directory: を置かないでください。skip も失敗も成功として報告され、別の Makefile を走らせます", g.noun))
			}
		}
	}
	return findings
}

// hiddenJobKeys は、job の make を実行しないか、失敗を成功として報告させるか、別の場所で走らせる job の直下のキー。
var hiddenJobKeys = []string{"continue-on-error", "container", "services", "defaults", "env"}

// forbiddenJobKeys は、job の直下に在る hiddenJobKeys のキーごとに、format にキーの名前を渡した違反を返します。
func forbiddenJobKeys(job workflow.Job, format string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, key := range hiddenJobKeys {
		if _, at, ok := jobKey(job, key); ok {
			findings = append(findings, finding(at, format, key))
		}
	}
	return findings
}

// preambleDefaultsFindings は、workflow 全体の preamble の defaults: と env: の行ごとに、message の違反を返します。
func preambleDefaultsFindings(preamble []workflow.Line, message string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, l := range preamble {
		if defaultsAt.MatchString(l.Text) || envAt.MatchString(l.Text) {
			findings = append(findings, finding(l.Number, "%s", message))
		}
	}
	return findings
}

// makeOverrideFindings は、lines のコメントでない行ごとに、MAKEFLAGS・MAKEFILES を渡す行の makeMessage の違反、PATH を
// 替える行の pathMessage の違反、[checkIndirect] の違反を、行の順に返します。
func makeOverrideFindings(lines []workflow.Line, makeMessage, pathMessage string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, l := range lines {
		if commentLine.MatchString(l.Text) {
			continue
		}
		if makeFlags.MatchString(l.Text) {
			findings = append(findings, finding(l.Number, "%s", makeMessage))
		}
		if pathKey.MatchString(l.Text) {
			findings = append(findings, finding(l.Number, "%s", pathMessage))
		}
		findings = append(findings, checkIndirect(l, finding)...)
	}
	return findings
}

// skipsOrRelocates は、行が step の if:・continue-on-error:・shell:・working-directory: のキーの行かを返します。どれも step を
// skip させるか、失敗を成功として報告させるか、別の shell や場所で走らせる。
func skipsOrRelocates(text string) bool {
	return stepIf.MatchString(text) || stepContinue.MatchString(text) || stepShell.MatchString(text) || stepWorkDir.MatchString(text)
}

// ifExpression は、if: の値から ${{ }} とブロックの記号を外し、空白を1つに詰めた式を返します。
func ifExpression(cond string) string {
	cond = strings.TrimSpace(strings.TrimLeft(cond, ">|-+ "))
	cond = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(cond, "${{"), "}}"))
	return strings.Join(strings.Fields(cond), " ")
}

// checkPullRequestGate は、apply の job が待つ g の検査を、Pull Request の必須検査も走らせることを検査します。
// apply の側だけでは、規則を崩す変更が merge されてから apply が止まる。
func checkPullRequestGate(dir string, records []groupRecord, found int, g gate) []lintreport.Finding {
	if found > 0 || !slices.ContainsFunc(records, func(r groupRecord) bool { return r.kind == cientry.Apply }) {
		return nil
	}
	return []lintreport.Finding{{File: dir, Line: 1, Message: fmt.Sprintf("gate が呼ぶ required の検査の workflow の job に、%s を走らせるものがありません。apply の job が待つ%sを、merge の前の必須検査にも置いてください", g.check, g.noun)}}
}

// environments は、宣言された environment の名前と、出所の検査の job が置ける go-modules の download の step の正本
// （[gate] の inline）と、呼ばれる workflow ごとの呼び出し元の判定（[callerDelegations]）。
type environments struct {
	names       []string
	download    gomodules.Download
	delegations map[string]delegation
}

// readEnvironments は、宣言された environment の名前を返します。0件の宣言は、どの job の environment も宣言に無いと
// 判定させてしまうので、読めないのと同じに扱います。
func readEnvironments(path string) (environments, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return environments{}, xerrors.Wrapf(errEnvDecl, causeFormat, path, err)
	}
	var decl []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &decl); err != nil {
		return environments{}, xerrors.Wrapf(errEnvDecl, causeFormat, path, err)
	}
	out := environments{names: make([]string, 0, len(decl))}
	for _, d := range decl {
		if d.Name != "" {
			out.names = append(out.names, d.Name)
		}
	}
	if len(out.names) == 0 {
		return environments{}, xerrors.Wrapf(errEnvDecl, "%s: environment が1つもありません", path)
	}
	return out, nil
}

// check は1つの workflow を検査し、対象の job の数と違反を返します。
func check(file, source string, envs environments) (int, []lintreport.Finding) {
	findings := longKeyFindings(file, source)
	for _, f := range checkCanonical(source) {
		f.File = file
		findings = append(findings, f)
	}
	split := workflow.SplitJobs(source)
	// attributed は、token を得うる行のうち、下で job か workflow 全体の permissions として読めた行の数。
	attributed := 0
	if values, at, ok := permissionsBlock(split.Preamble, ""); ok {
		switch {
		case unreadable(values):
			attributed++
			findings = append(findings, lintreport.Finding{File: file, Line: at,
				Message: "workflow 全体の permissions を読めません。write-all と1行の {} は使わず、権限を1行ずつ書いてください"})
		case hasIDToken(values):
			attributed++
			findings = append(findings, lintreport.Finding{File: file, Line: at,
				Message: "workflow 全体の permissions に id-token を置かないでください。token を要る job の permissions に置きます"})
		}
	}
	on, onLine := triggers(split.Preamble)
	w := workflowInfo{file: file, on: on, onLine: onLine, preamble: split.Preamble, jobs: split.Jobs, envs: envs}
	targets := 0
	// entries は、CI の入口の行のうち、job の行として読めた行の数。
	entries := 0
	for _, job := range split.Jobs {
		entries += jobEntryLines(job)
		read, target, f := checkOneJob(file, job, w)
		if read {
			attributed++
		}
		if target {
			targets++
		}
		findings = append(findings, f...)
	}
	findings = append(findings, checkOpsWorkflow(file, split.Jobs)...)
	if n := countTokenLines(source); n > attributed {
		findings = append(findings, lintreport.Finding{File: file, Line: 1,
			Message: fmt.Sprintf("id-token: write か write-all を持つ行 %d 件のうち %d 件を、job の permissions として読めません", n, n-attributed)})
	}
	if n := countEntryLines(source); n > entries {
		findings = append(findings, lintreport.Finding{File: file, Line: 1,
			Message: fmt.Sprintf("CI の入口（%s）を持つ行 %d 件のうち %d 件を、job の行として読めません", entryNames, n, n-entries)})
	}
	return targets, findings
}

// longKeyFindings は、source のコメントでない行のうち、長期のアクセスキーを参照する行ごとの違反を返します。
func longKeyFindings(file, source string) []lintreport.Finding {
	var findings []lintreport.Finding
	for i, text := range strings.Split(source, "\n") {
		if !commentLine.MatchString(text) && longKey.MatchString(text) {
			findings = append(findings, lintreport.Finding{File: file, Line: i + 1,
				Message: "長期のアクセスキーを参照しています。OIDC で role を assume してください（ADR-0602 決定12）"})
		}
	}
	return findings
}

// checkOneJob は、workflow w の1つの job を、その形（読めない permissions・reusable workflow の呼び出し・再確認・対象でない
// job・ops の job・対象の job）に合う規則で検査します。token を得うる行を job の permissions として読めたか（read）と、
// 対象の job か（target）と、違反を返す。
func checkOneJob(file string, job workflow.Job, w workflowInfo) (read, target bool, findings []lintreport.Finding) {
	values, at, ok := permissionsBlock(job.Lines, "    ")
	if ok && unreadable(values) {
		return true, false, []lintreport.Finding{{File: file, Line: at,
			Message: fmt.Sprintf("job %s の permissions を読めません。write-all と1行の {} は使わず、権限を1行ずつ書いてください", job.ID)}}
	}
	if _, _, ok := reusableCall(job); ok && assumesRole(job) {
		return true, false, checkCaller(file, job, values, w)
	}
	if name, _ := environment(job); name != "" {
		if _, ok := opsApproveEnv(name); ok {
			return assumesRole(job), false, checkOpsApprove(file, job, w.envs, w)
		}
	}
	if !assumesRole(job) {
		return false, false, checkUntargetedJob(file, job, w.envs)
	}
	if kind := opsKindOf(job); kind != "" {
		return true, true, checkOpsJob(file, job, values, kind, w)
	}
	return true, true, checkJob(file, job, values, w.envs, w)
}

// checkUntargetedJob は、対象でない job の environment が宣言に在ることと、CI の入口を走らせるなら id-token の行を持つことを
// 検査します。
func checkUntargetedJob(file string, job workflow.Job, envs environments) []lintreport.Finding {
	findings := checkDeclaredEnvironment(file, job, envs)
	// id-token の行を持つが読めない job は、check の countTokenLines の違反が原因を言う。
	if jobEntryLines(job) > 0 && !hasTokenLine(job) {
		first := job.Lines[slices.IndexFunc(job.Lines, func(l workflow.Line) bool { return entryLine(l.Text) })].Number
		findings = append(findings, lintreport.Finding{File: file, Line: job.Number,
			Message: fmt.Sprintf("job %s は CI の入口（%s）を走らせますが（%d 行目）、job の permissions に id-token: write がありません。この job はこの検査の規則を受けず、root の経路にも数えません", job.ID, entryNames, first)})
	}
	return findings
}

// assumesRole は、job がこの検査の対象（job の permissions に id-token: write を読める形で持つ job）かを返します。
// check・groupRecords・checkRootCoverage はこの述語で対象を決める。
func assumesRole(job workflow.Job) bool {
	values, _, ok := permissionsBlock(job.Lines, "    ")
	return ok && !unreadable(values) && hasIDToken(values)
}

// hasTokenLine は、job が token を得うる id-token の行（値が read か none と読めないもの）を持つかを返します。
func hasTokenLine(job workflow.Job) bool {
	return slices.ContainsFunc(job.Lines, func(l workflow.Line) bool {
		if commentLine.MatchString(l.Text) {
			return false
		}
		m := idTokenKey.FindStringSubmatch(l.Text)
		return m != nil && !tokenDenied.MatchString(m[1])
	})
}

// entryLine は、行が CI の入口を走らせうる字面かを返します。コメントと name: の行は除き、run: の外の字面
// （echo の引数、env: の値）も入口として数える。
func entryLine(text string) bool {
	return !commentLine.MatchString(text) && !nameLine.MatchString(text) && entryToken.MatchString(text)
}

// countEntryLines は、job の切り出しとは別に、CI の入口の行をファイル全体で数えます。
func countEntryLines(source string) int {
	n := 0
	for _, text := range strings.Split(source, "\n") {
		if entryLine(text) {
			n++
		}
	}
	return n
}

func jobEntryLines(job workflow.Job) int {
	n := 0
	for _, l := range job.Lines {
		if entryLine(l.Text) {
			n++
		}
	}
	return n
}

// countTokenLines は、job の切り出しとは別に、token を得うる行をファイル全体で数えます。
func countTokenLines(source string) int {
	n := 0
	for _, text := range strings.Split(source, "\n") {
		if commentLine.MatchString(text) {
			continue
		}
		if m := idTokenKey.FindStringSubmatch(text); (m != nil && !tokenDenied.MatchString(m[1])) || writeAll.MatchString(text) {
			n++
		}
	}
	return n
}

// unreadable は、permissions の値が write-all か1行の {} の並びで、ここの読み方では権限を取り出せないかを返します。
func unreadable(values []string) bool {
	return len(values) == 1 && (strings.Trim(values[0], `"'`) == "write-all" || (strings.HasPrefix(values[0], "{") && values[0] != "{}"))
}

type workflowInfo struct {
	file     string
	on       map[string][]workflow.Line
	onLine   int
	preamble []workflow.Line
	jobs     []workflow.Job
	envs     environments
}

func checkJob(file string, job workflow.Job, permissions []string, envs environments, w workflowInfo) []lintreport.Finding {
	finding := func(line int, format string, args ...any) lintreport.Finding {
		return lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf("job %s: ", job.ID) + fmt.Sprintf(format, args...)}
	}
	findings := jobPermissionFindings(job, permissions, finding)
	env, envLine := environment(job)
	switch {
	case env == "":
		findings = append(findings, finding(job.Number, "environment を字面で宣言してください。role の信頼条件は environment の名前で job を限ります（ADR-0602 決定14）"))
	case !slices.Contains(envs.names, env):
		findings = append(findings, finding(envLine, "environment %s が environments.json にありません", env))
	}
	credLines := credentialLines(job)
	if len(credLines) != 1 {
		return append(findings, finding(job.Number, "make ci-aws-credentials を1回だけ呼んでください（%d 回）", len(credLines)))
	}
	cred := credLines[0]
	e, r := ciEnv.FindStringSubmatch(cred.Text), ciRole.FindStringSubmatch(cred.Text)
	if e == nil || r == nil {
		return append(findings, finding(cred.Number, "ci-aws-credentials に CI_ENV と CI_ROLE を明示してください"))
	}
	role := r[1]
	if !credRun.MatchString(cred.Text) {
		findings = append(findings, finding(cred.Number, "資格情報を取る step は run: make ci-aws-credentials CI_ENV=<env> CI_ROLE=<役割> RUNNER_MODE=host だけにしてください。ほかの代入やオプションは、token を出力させるか道具を替えます"))
	}
	if env != "" && env != e[1]+"-"+role {
		findings = append(findings, finding(cred.Number, "environment %s と、取る role の %s-%s が一致しません", env, e[1], role))
	}
	kind := jobKind(job, role)
	findings = append(findings, checkRole(job, cred, role, kind, finding)...)
	findings = append(findings, checkSteps(job, cred, finding)...)
	gateEnv := ""
	if m := deployGateEnvFile.FindStringSubmatch(filepath.Base(w.file)); kind == cientry.Plan && m != nil {
		gateEnv = m[1]
	}
	findings = append(findings, checkGateWait(job, w, gateEnv, envs.download, finding)...)
	if gateEnv != "" && lockHandoffEnv(w) == gateEnv {
		findings = append(findings, checkLockHandoff(job, gateEnv, finding)...)
	}
	findings = append(findings, checkHidden(job, cred, refusalOf(kind), w, finding)...)
	return append(findings, checkKind(job, cred, kind, w, finding)...)
}

// jobPermissionFindings は、対象の job の permissions の値のうち、contents: read と id-token: write のほかの値ごとの違反を
// 返します。
func jobPermissionFindings(job workflow.Job, permissions []string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, v := range permissions {
		if v != contentsRead && !idToken.MatchString(v) {
			findings = append(findings, finding(job.Number, "permissions は contents: read と id-token: write だけにしてください（%s）", v))
		}
	}
	return findings
}

// credentialLines は、job のコメントと name: でない行のうち、make ci-aws-credentials を走らせる行を返します。
func credentialLines(job workflow.Job) []workflow.Line {
	var lines []workflow.Line
	for _, l := range job.Lines {
		if !commentLine.MatchString(l.Text) && !nameLine.MatchString(l.Text) && credentials.MatchString(l.Text) {
			lines = append(lines, l)
		}
	}
	return lines
}

// checkGateWait は、job が検出の待ちを呼び出し元へ委ねられなければ、委ねられない理由と、同じ workflow の検出の job を
// 待つ規則（[checkDetection]）の違反を返します。
func checkGateWait(job workflow.Job, w workflowInfo, gateEnv string, download gomodules.Download, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	delegated, why := delegatedGate(job, w)
	if delegated {
		return nil
	}
	var findings []lintreport.Finding
	if why != "" {
		findings = append(findings, finding(job.Number, "検出の待ちを呼び出し元へ委ねられません（%s）", why))
	}
	return append(findings, checkDetection(job, w.jobs, gateEnv, download, finding)...)
}

// refusalOf は、種別 kind の job が資格情報より前に置く拒否の step の id を返します。
func refusalOf(kind string) string {
	switch kind {
	case cientry.Plan:
		return refuseUntrusted
	case cientry.Drift:
		return refuseOffDefault
	}
	return refuseStale
}

// checkKind は、資格情報を取る job を、種別 kind の規則で検査します。種別が lock の解除・lock を残す・再取り込み・plan・
// drift のどれでもない job は apply の規則で見る。
func checkKind(job workflow.Job, cred workflow.Line, kind string, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	switch kind {
	case cientry.Drift:
		return checkDrift(job, cred, w, finding)
	case cientry.Unlock:
		return checkUnlock(job, cred, w, finding)
	case cientry.Hold:
		return checkHold(job, cred, w, finding)
	case cientry.Reimport:
		return checkReimport(job, cred, w, finding)
	case cientry.Plan:
		return checkPlan(job, cred, w, finding)
	}
	return checkApply(job, cred, w, finding)
}

// jobKind は、資格情報を取る job の種別を、走らせる入口と取る role から決めます。lock の解除の入口を先に、
// lock を残す入口を次に、drift の入口をその次に見る。plan の入口の job が lock の解除の role を取った違反は checkRole が出すので、
// plan の規則で見る。ほかの role を取った plan の入口の job は、apply の規則が落とす。
func jobKind(job workflow.Job, role string) string {
	switch {
	case isUnlock(job):
		return cientry.Unlock
	case isHold(job):
		return cientry.Hold
	case isReimport(job):
		return cientry.Reimport
	case isDrift(job):
		return cientry.Drift
	case kindHasRole(kindOf[cientry.Plan], role) || (isUnlockRole(role) && hasLine(job, planEntry)):
		return cientry.Plan
	}
	return cientry.Apply
}

func checkPlan(job workflow.Job, cred workflow.Line, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	env := ""
	if m := ciEnv.FindStringSubmatch(cred.Text); m != nil {
		env = m[1]
	}
	if keys := triggerNames(w.on); !planTriggerAllowed(w, keys, env) {
		findings = append(findings, finding(w.onLine, "plan の job を持つ workflow の起動は、workflow_call だけか、deploy-gate-<env>.yaml（<env> は資格情報の CI_ENV）の、印 `# branch-set: %s<env>` の branches を持つ pull_request だけにしてください（%s）", workflow.SetDeployEnvOf, strings.Join(keys, ", ")))
	}
	findings = append(findings, checkRefusal(job, cred, refuseUntrusted, finding)...)
	findings = append(findings, checkRefusalContent(job, refuseUntrusted, finding)...)
	findings = append(findings, checkDenied(job, cred, cientry.Plan, finding)...)
	findings = append(findings, checkPlanEntries(job, cred, w, finding)...)
	return append(findings, checkTerraform(job, cientry.Plan, finding)...)
}

// checkPlanEntries は、plan の入口 make ci-plan-<env>-<root> を2つ以上走らせる plan の job を検査します。許すのは
// workflow の起動が workflow_call だけのときで、どの入口も資格情報と同じ env の、root ごとに1つで、入口の root が
// 決める role が資格情報の CI_ROLE と一致し、資格情報を最初の入口より前に取るときに限る。make ci-assume-denied の
// 回数と位置は checkDenied が、入口の外の terraform と別の種別の入口は checkTerraform が見る。入口が1つ以下なら、
// 入口の数は checkTerraform が、入口と資格情報の一致は checkRole が見る。
func checkPlanEntries(job workflow.Job, cred workflow.Line, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	entries := kindEntries(job, cientry.Plan)
	if len(entries) < 2 {
		return nil
	}
	if keys := triggerNames(w.on); !slices.Equal(keys, []string{eventWorkflowCall}) {
		return []lintreport.Finding{finding(job.Number, "plan の job は make ci-plan-* を1回だけ走らせてください（%d 回）。root ごとに1つの入口を複数走らせてよいのは、workflow の起動が workflow_call だけのときに限ります（%s）", len(entries), strings.Join(keys, ", "))}
	}
	var findings []lintreport.Finding
	credEnv, credRole := "", ""
	if m := ciEnv.FindStringSubmatch(cred.Text); m != nil {
		credEnv = m[1]
	}
	if m := ciRole.FindStringSubmatch(cred.Text); m != nil {
		credRole = m[1]
	}
	if cred.Number > entries[0].Number {
		findings = append(findings, finding(cred.Number, "make ci-aws-credentials は最初の plan の入口より前に置いてください"))
	}
	seen := map[string]bool{}
	for _, e := range entries {
		envRoot := entryRuns[cientry.Plan].FindStringSubmatch(e.Text)[1]
		env, want, ok := entryCredential(cientry.Plan, envRoot)
		switch {
		case !ok:
			findings = append(findings, finding(e.Number, "入口 make ci-plan-%s の root を読めません。<env>-identity か <env>-workload の名前にしてください（ADR-0604 決定5）", envRoot))
			continue
		case seen[envRoot]:
			findings = append(findings, finding(e.Number, "入口 make ci-plan-%s を2回走らせています。plan の job の入口は root ごとに1つにしてください", envRoot))
		case env != credEnv:
			findings = append(findings, finding(e.Number, "入口 make ci-plan-%s の env %s が、資格情報の CI_ENV=%s と違います。plan の job の入口はすべて同じ env にしてください", envRoot, env, credEnv))
		case want != credRole:
			findings = append(findings, finding(e.Number, "入口 make ci-plan-%s の root が決める role %s が、資格情報の CI_ROLE=%s と違います（ADR-0604 決定3・4）", envRoot, want, credRole))
		}
		seen[envRoot] = true
	}
	return findings
}

// planTriggerAllowed は、plan の job を持つ workflow w の起動のイベント keys が、workflow_call だけか、plan の種別の
// 起動のイベント（pull_request）だけであるかを返します。pull_request で起動するのは、env（資格情報の CI_ENV）の
// デプロイブランチ宛の Pull Request の plan の workflow（deploy-gate-<env>.yaml）で、pull_request の branches の印が
// deploy-env:<env> のものに限る。ほかの宛先で起動すると、同じ名前の required の check が skip で付き、同じ commit の
// 別の Pull Request の required を成功として満たす（ADR-0603 決定38 と同じ理由）。印の集合が ruleset の required と
// 一致することは required-check-lint が見る。workflow_call だけの workflow の呼び出し元は checkCallees が限る。
func planTriggerAllowed(w workflowInfo, keys []string, env string) bool {
	if slices.Equal(keys, []string{eventWorkflowCall}) {
		return true
	}
	m := deployGateEnvFile.FindStringSubmatch(filepath.Base(w.file))
	if m == nil || m[1] != env || !eventsAllowed(keys, kindOf[cientry.Plan]) {
		return false
	}
	markers := 0
	for _, l := range w.on[cientry.EventPullRequest] {
		code, comment := workflow.StripComment(l.Text)
		switch {
		case pushPaths.MatchString(code) || branchesIgnore.MatchString(code):
			return false
		case prBranches.MatchString(code):
			mk := workflow.SetMarker.FindStringSubmatch(comment)
			if mk == nil || mk[1] != workflow.SetDeployEnvOf+env {
				return false
			}
			markers++
		}
	}
	return markers == 1
}

func reusableCall(job workflow.Job) (string, int, bool) {
	v, at, ok := jobKey(job, "uses")
	return strings.Trim(v, `"'`), at, ok
}

// checkCaller は、id-token: write を持って reusable workflow を呼ぶ job が、同じリポジトリの workflow を呼び、
// permissions を contents: read と id-token: write に限ることを検査します。呼ばれた側の job はそれ自身として
// この検査の対象になり、呼び出し先の起動は checkCallees が見る。呼ばれた側は workflow_call だけで起動するので、
// 資格情報を取れるのは plan の job に限られる（checkPlan）。そのため caller の workflow w の起動も plan の種別の
// 起動（pull_request）に限り、job が with: で呼ばれた側の入力を変えないことも課す。secrets: は、呼ばれた側の
// environment の secret を同じ名前のまま1つずつ渡す形だけを許す（渡さなければ environment の secret も空になる）。
func checkCaller(file string, job workflow.Job, permissions []string, w workflowInfo) []lintreport.Finding {
	var findings []lintreport.Finding
	callee, at, _ := reusableCall(job)
	if !localWorkflow.MatchString(callee) {
		findings = append(findings, lintreport.Finding{File: file, Line: at,
			Message: fmt.Sprintf("job %s: id-token: write を渡して呼ぶ workflow は、このリポジトリの ./.github/workflows/ の下のものにしてください（%s）", job.ID, callee)})
	}
	for _, v := range permissions {
		if v != contentsRead && !idToken.MatchString(v) {
			findings = append(findings, lintreport.Finding{File: file, Line: job.Number,
				Message: fmt.Sprintf("job %s: id-token: write を渡して workflow を呼ぶ job の permissions は contents: read と id-token: write だけにしてください（%s）", job.ID, v)})
		}
	}
	if keys := triggerNames(w.on); !eventsAllowed(keys, kindOf[cientry.Plan]) {
		findings = append(findings, lintreport.Finding{File: file, Line: w.onLine,
			Message: fmt.Sprintf("job %s: id-token: write を渡して workflow を呼ぶ job を持つ workflow の起動は %s だけにしてください（%s）", job.ID, strings.Join(kindOf[cientry.Plan].Events, ", "), strings.Join(keys, ", "))})
	}
	if _, line, ok := jobKey(job, "with"); ok {
		findings = append(findings, lintreport.Finding{File: file, Line: line,
			Message: fmt.Sprintf("job %s: id-token: write を渡して workflow を呼ぶ job に with: を置かないでください。呼ばれた側の入力は、呼ぶ側ごとに変えません", job.ID)})
	}
	return append(findings, callerSecretFindings(file, job)...)
}

// callerSecretFindings は、job の secrets: が、各 secret を同じ名前の `${{ secrets.<名前> }}` で渡す mapping で
// あることを検査します。inherit や別の名前・式は、呼ばれた側へ呼ぶ側ごとに違う secret を渡す。
func callerSecretFindings(file string, job workflow.Job) []lintreport.Finding {
	var findings []lintreport.Finding
	for i, l := range job.Lines {
		m := jobKeyAt.FindStringSubmatch(l.Text)
		if m == nil || m[1] != "secrets" {
			continue
		}
		if strings.TrimSpace(m[2]) != "" {
			findings = append(findings, lintreport.Finding{File: file, Line: l.Number,
				Message: fmt.Sprintf("job %s: secrets: は、secret を同じ名前の ${{ secrets.<名前> }} で1つずつ渡す mapping にしてください（%s）", job.ID, strings.TrimSpace(m[2]))})
			continue
		}
		n, f := secretItemFindings(file, job.ID, job.Lines[i+1:])
		findings = append(findings, f...)
		if n == 0 {
			findings = append(findings, lintreport.Finding{File: file, Line: l.Number,
				Message: fmt.Sprintf("job %s: secrets: に渡す secret がありません", job.ID)})
		}
	}
	return findings
}

// secretItemFindings は、job の secrets: の行に続く lines のうち、job の直下のキーより深い行を secrets: の項目として数え、
// その数と、`<名前>: ${{ secrets.<同じ名前> }}` でない項目の違反を返します。
func secretItemFindings(file, id string, lines []workflow.Line) (int, []lintreport.Finding) {
	var findings []lintreport.Finding
	n := 0
	for _, next := range lines {
		if !strings.HasPrefix(next.Text, jobChildIndent) {
			break
		}
		n++
		if e := callerSecret.FindStringSubmatch(next.Text); e == nil || e[1] != e[2] {
			findings = append(findings, lintreport.Finding{File: file, Line: next.Number,
				Message: fmt.Sprintf("job %s: secrets: の項目は `<名前>: ${{ secrets.<同じ名前> }}` にしてください（%s）", id, strings.TrimSpace(next.Text))})
		}
	}
	return n, findings
}

// checkCallees は、id-token: write を渡して呼ばれる workflow が、dir の中に在り、workflow_call だけで起動することを
// 検査します。ほかの起動を持つと、呼ばれた側の job が caller の起動の制限を経ずに資格情報を取る。
func checkCallees(dir string, sources map[string]string) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, file := range slices.Sorted(maps.Keys(sources)) {
		for _, job := range workflow.SplitJobs(sources[file]).Jobs {
			callee, at, ok := reusableCall(job)
			if !ok || !assumesRole(job) || !localWorkflow.MatchString(callee) {
				continue
			}
			src, found := sources[filepath.Join(dir, path.Base(callee))]
			if !found {
				findings = append(findings, lintreport.Finding{File: file, Line: at,
					Message: fmt.Sprintf("job %s: 呼び出し先 %s が %s にありません", job.ID, callee, dir)})
				continue
			}
			on, _ := triggers(workflow.SplitJobs(src).Preamble)
			if keys := triggerNames(on); !slices.Equal(keys, []string{eventWorkflowCall}) {
				findings = append(findings, lintreport.Finding{File: file, Line: at,
					Message: fmt.Sprintf("job %s: id-token: write を渡して呼ぶ %s の起動は workflow_call だけにしてください（%s）", job.ID, callee, strings.Join(keys, ", "))})
			}
		}
	}
	return findings
}

// checkDenied は、plan の role を取る job（種別 kind の plan か drift）が `make ci-assume-denied` をちょうど1回、資格情報を
// 取った後で入口より前に持ち、その CI_ENV が資格情報の CI_ENV と同じことを検査します。step を消すか別の env へ向ける
// 変更は、AWS の側の検査をすべて緑のまま、拒否されるべき主体の確認だけを止めます。
func checkDenied(job workflow.Job, cred workflow.Line, kind string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var lines []workflow.Line
	for _, l := range job.Lines {
		if !commentLine.MatchString(l.Text) && !nameLine.MatchString(l.Text) && deniedLine.MatchString(l.Text) {
			lines = append(lines, l)
		}
	}
	if len(lines) != 1 {
		return []lintreport.Finding{finding(job.Number, "%s の job に make ci-assume-denied を1回だけ置いてください（%d 回）。apply 系の role の assume が拒否されることを、plan の role を取るたびに確かめます", kind, len(lines))}
	}
	denied := lines[0]
	var findings []lintreport.Finding
	if !deniedRun.MatchString(denied.Text) {
		findings = append(findings, finding(denied.Number, "拒否の確認の step は run: make ci-assume-denied CI_ENV=<env> RUNNER_MODE=host だけにしてください。ほかの代入は試す役割を狭めます"))
	}
	if denied.Number < cred.Number {
		findings = append(findings, finding(denied.Number, "make ci-assume-denied は資格情報を取る step より後に置いてください。plan の role の assume が通った後でなければ、拒否が信頼条件によるものか分かりません"))
	}
	for _, l := range job.Lines {
		if !commentLine.MatchString(l.Text) && entryRuns[kind].MatchString(l.Text) && l.Number < denied.Number {
			findings = append(findings, finding(denied.Number, "make ci-assume-denied は %s の入口より前に置いてください。信頼条件が崩れた run で plan の全文を置きません", kind))
			break
		}
	}
	if d, c := ciEnv.FindStringSubmatch(denied.Text), ciEnv.FindStringSubmatch(cred.Text); d != nil && c != nil && d[1] != c[1] {
		findings = append(findings, finding(denied.Number, "make ci-assume-denied の CI_ENV=%s が、資格情報の CI_ENV=%s と違います", d[1], c[1]))
	}
	return findings
}

func checkApply(job workflow.Job, cred workflow.Line, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	if keys := triggerNames(w.on); !eventsAllowed(keys, kindOf[cientry.Apply]) {
		findings = append(findings, finding(w.onLine, "apply の job を持つ workflow の起動は push と workflow_dispatch だけにしてください（%s）", strings.Join(keys, ", ")))
	}
	findings = append(findings, checkTriggerForm(w, "apply", finding)...)
	for _, l := range w.on["push"] {
		if pushPaths.MatchString(l.Text) {
			findings = append(findings, finding(l.Number, "apply の workflow の push に paths を置かないでください。AWS の側の状態は、どのファイルを変えたかと無関係に plan を変えます"))
		}
	}
	findings = append(findings, checkNoCancel(job, w, "apply", finding)...)
	for _, g := range applyGates {
		findings = append(findings, checkApplyGate(job, w.jobs, g, finding)...)
	}
	findings = append(findings, checkUpstream(job, w.jobs, finding)...)
	findings = append(findings, checkRefusal(job, cred, refuseStale, finding)...)
	findings = append(findings, checkRefusalContent(job, refuseStale, finding)...)
	return append(findings, checkTerraform(job, cientry.Apply, finding)...)
}

// refusalEnv は、拒否の step の env: に置く行です。拒否の run: は env: の値を比べるので、値の出所を字面で決める ——
// 値を消すか同じ値にすれば、比較は "" = "" で通る。
func refusalEnv(id string) []string {
	if id == refuseUntrusted {
		return []string{"HEAD_REPO_ID: ${{ github.event.pull_request.head.repo.id }}", "REPO_ID: ${{ github.repository_id }}", "ACTOR: ${{ github.actor }}"}
	}
	if id == refuseOffDefault {
		return []string{"GH_TOKEN: ${{ github.token }}", "REPO: ${{ github.repository }}", "REF: ${{ github.ref }}"}
	}
	return []string{"GH_TOKEN: ${{ github.token }}", "REPO: ${{ github.repository }}", "REF: ${{ github.ref_name }}", "SHA: ${{ github.sha }}"}
}

// checkRefusalContent は、job の id の拒否の step それぞれを YAML の構造で読み（[readStep]）、env: をちょうど1つ持ち、
// その mapping に [refusalEnv] の名前と文字列の値をちょうど1つずつ持つことを検査し、refuse-untrusted なら本文も [checkUntrustedBody] で検査します。
// refuse-stale の本文と、step の有無と位置は checkRefusal が見る。
func checkRefusalContent(job workflow.Job, id string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, step := range workflow.SplitSteps(job) {
		if hasStepID(step, id) {
			findings = append(findings, refusalStepFindings(step, id, finding)...)
		}
	}
	return findings
}

// refusalStepFindings は、id の拒否の step を YAML の構造で読み、[checkRefusalContent] の規則の違反を返します。
func refusalStepFindings(step workflow.Step, id string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	read, err := readStep(step)
	if err != nil {
		return []lintreport.Finding{finding(step.Number, "step %s を YAML として読めません（%v）。拒否の step は YAML の構造で検査します", id, err)}
	}
	findings := checkRefusalKeys(read, step, id, finding)
	envs := read.values("env")
	if len(envs) != 1 {
		findings = append(findings, finding(step.Number, "step %s に、env: をちょうど1つ置いてください（%d 件）。拒否の run: は env: の値を比べます", id, len(envs)))
	}
	values := map[string][]string{}
	for _, env := range envs {
		if env.Kind == yaml.MappingNode {
			findings = append(findings, collectRefusalEnv(read, env, id, values, finding)...)
		}
	}
	findings = append(findings, refusalEnvShapeFindings(step, id, values, finding)...)
	if id == refuseUntrusted {
		findings = append(findings, checkUntrustedBody(step, finding)...)
	}
	return findings
}

// collectRefusalEnv は、拒否の step の env: の mapping env の名前ごとに `<名前>: <値>` の行を values へ足し（文字列として
// 読めない値は印の文言に替える）、比べる値（[refusalEnv]）と ACCOUNT_ID のほかの名前の違反を返します。
func collectRefusalEnv(read stepNode, env *yaml.Node, id string, values map[string][]string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for i := 0; i+1 < len(env.Content); i += 2 {
		k, v := env.Content[i], env.Content[i+1]
		if k.Kind != yaml.ScalarNode {
			continue
		}
		value := "（文字列として読めない値）"
		if v.Kind == yaml.ScalarNode && v.Tag == "!!str" {
			value = v.Value
		}
		values[k.Value] = append(values[k.Value], k.Value+": "+value)
		if !slices.ContainsFunc(append(refusalEnv(id), refusalAccountEnv), func(w string) bool { return strings.HasPrefix(w, k.Value+": ") }) {
			findings = append(findings, finding(read.line(k), "step %s の env: に置けるのは、比べる値と ACCOUNT_ID だけです（%s）。ほかの名前は BASH_FUNC_* や BASH_ENV のようにシェルを替えます", id, k.Value))
		}
	}
	return findings
}

// refusalEnvShapeFindings は、拒否の step の env: の名前ごとの行 values が、ACCOUNT_ID を置くなら refusalAccountEnv の1つで、
// 比べる値（[refusalEnv]）の行をちょうど1つずつ持たなければ、その違反を返します。
func refusalEnvShapeFindings(step workflow.Step, id string, values map[string][]string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	if accounts := values["ACCOUNT_ID"]; len(accounts) > 0 && !slices.Equal(accounts, []string{refusalAccountEnv}) {
		findings = append(findings, finding(step.Number, "step %s の env: の ACCOUNT_ID は `%s` の1つにしてください", id, refusalAccountEnv))
	}
	for _, want := range refusalEnv(id) {
		key, _, _ := strings.Cut(want, ":")
		if !slices.Equal(values[key], []string{want}) {
			findings = append(findings, finding(step.Number, "step %s の env: に `%s` をちょうど1つ、文字列の値で置いてください。拒否の run: は env: の値を比べます", id, want))
		}
	}
	return findings
}

// checkUntrustedBody は、refuse-untrusted の step の run: が、HEAD_REPO_ID と REPO_ID が違うとき、ACTOR が
// dependabot[bot] のときに失敗する行を持ち、ほかに ACCOUNT_ID の有無の検査の行だけを持つことを
// 検査します（ADR-0602 決定14）。比較を条件・subshell・文字列・行末のコメントに
// 包むと拒否が働かないので、行全体で一致させる。コメントと空の行は読まない。
func checkUntrustedBody(step workflow.Step, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	findings, body := runBody(step, refuseUntrusted, finding)
	required := untrustedCompares
	seen := make([]bool, len(required))
	for _, l := range body {
		if commentLine.MatchString(l.Text) {
			continue
		}
		matches := func(re *regexp.Regexp) bool { return re.MatchString(l.Text) }
		if i := slices.IndexFunc(required, matches); i >= 0 {
			seen[i] = true
			continue
		}
		if !slices.ContainsFunc(untrustedOptional, matches) {
			findings = append(findings, finding(l.Number, "step %s の run: には、拒否の比較と ACCOUNT_ID の有無の検査のほかを書かないでください。拒否は失敗にします（ADR-0602 決定14）", refuseUntrusted))
		}
	}
	if slices.Contains(seen, false) {
		want := `test "$HEAD_REPO_ID" = "$REPO_ID"、test "$ACTOR" != "dependabot[bot]"`
		findings = append(findings, finding(step.Number, "step %s は、%s を1行ずつ書き、|| exit 1 か || { echo \"...\"; exit 1; } で拒んでください", refuseUntrusted, want))
	}
	return findings
}

// runBody は、拒否の step の run: の本文の行を返します。step を YAML として読み（[readStep]）、run: の値の literal
// block scalar（`|`）の行を、ファイルの行番号を付けて返す。空の行は返さない。`>` と plain scalar は本文を1行に畳み、
// 畳まれた `exit 1 test ...` の exit は引数が多すぎて抜けないので違反にする。run: が無ければ本文も違反も無い。
func runBody(step workflow.Step, id string, finding func(int, string, ...any) lintreport.Finding) ([]lintreport.Finding, []workflow.Line) {
	read, err := readStep(step)
	if err != nil {
		return []lintreport.Finding{finding(step.Number, "step %s を YAML として読めません（%v）。拒否の step は YAML の構造で検査します", id, err)}, nil
	}
	runs := read.values("run")
	if len(runs) == 0 {
		return nil, nil
	}
	var findings []lintreport.Finding
	if len(runs) > 1 {
		findings = append(findings, finding(step.Number, "step %s の run: を1つにしてください", id))
	}
	run := runs[0]
	if run.Kind != yaml.ScalarNode || run.Style != yaml.LiteralStyle {
		return append(findings, finding(read.line(run), "step %s の run: は `run: |` の block scalar で書いてください。`>` と plain scalar は行を1行に畳みます", id)), nil
	}
	var body []workflow.Line
	for i, text := range strings.Split(run.Value, "\n") {
		if strings.TrimSpace(text) != "" {
			body = append(body, workflow.Line{Number: read.line(run) + 1 + i, Text: text})
		}
	}
	return findings, body
}

// 行で読む検査が決まった桁で読む mapping のキーの桁（1 始まり）。順に workflow の直下、job の直下、step の直下、
// step の env: と with: の直下。
const (
	topColumn     = 1
	jobKeyColumn  = 5
	stepKeyColumn = 9
	stepSubColumn = 11
)

// valueFirstLineFormat は、mapping の値が行の検査が読む形でない違反の文言。引数はキーの名前と、[valueProblem]・
// [inlineProblem]・[blockProblem] が返す理由。tagOrAnchorProblem と unclosedQuoteProblem は、その理由の文言。
const (
	valueFirstLineFormat = "キー %q の値は、%s。行の検査は値の最初の行だけを読みます"
	tagOrAnchorProblem   = "タグやアンカーを付けずに書いてください"
	unclosedQuoteProblem = "引用符を同じ行で閉じてください"
)

// checkCanonical は、workflow を YAML の構造で読み、行で読む検査が読む形と構造が一致することを検査します。キーは
// どこでも、デコードした名前と字面が同じ素の名前で（エスケープ・引用符・明示のキー・タグ・アンカーを使わない）、
// 同じ mapping に2つ置かない。workflow・job・step・step の env: と with: の直下のキーは決まった桁に置き、step は
// `      - ` で始める。行で読む検査は、この形の字面を見る —— 形が違えば、YAML は if: や run: と読むのに行の検査は
// 読まない。CR と2つ目の文書も落とす。
func checkCanonical(source string) []lintreport.Finding {
	top, findings := canonicalTop(source)
	if top == nil {
		return findings
	}
	lines := strings.Split(source, "\n")
	ids, starts := canonicalJobs(top, lines, &findings)
	markColumns(top, topColumn, &findings, canonicalFinding)
	walkCanonical(top, lines, &findings)
	return append(findings, splitMismatch(source, ids, starts)...)
}

// canonicalFinding は、line 行目の、format と args で組んだ文言の違反を返します。
func canonicalFinding(line int, format string, args ...any) lintreport.Finding {
	return lintreport.Finding{Line: line, Message: fmt.Sprintf(format, args...)}
}

// canonicalTop は、source を1つの文書の YAML として読み、最上位の mapping を返します。BOM・CR・NEL・LS・PS を含むか、
// YAML として読めないか、2つ目の文書を持つか、最上位が mapping でなければ、nil とその違反を返す。
func canonicalTop(source string) (*yaml.Node, []lintreport.Finding) {
	if strings.HasPrefix(source, "\ufeff") {
		return nil, []lintreport.Finding{canonicalFinding(1, "workflow の先頭に BOM を置かないでください。行の検査は BOM を名前の一部として読みます")}
	}
	if i := strings.IndexAny(source, "\r\u0085\u2028\u2029"); i >= 0 {
		return nil, []lintreport.Finding{canonicalFinding(strings.Count(source[:i], "\n")+1, "workflow に CR・NEL・LS・PS を置かないでください。行の検査は LF だけで切り、YAML はこれらでも行を切ります")}
	}
	dec := yaml.NewDecoder(strings.NewReader(source))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, []lintreport.Finding{canonicalFinding(1, "workflow を YAML として読めません（%v）", err)}
	}
	var extra yaml.Node
	switch err := dec.Decode(&extra); {
	case err == nil:
		return nil, []lintreport.Finding{canonicalFinding(extra.Line, "workflow に2つ目の文書を置かないでください")}
	case !errors.Is(err, io.EOF):
		return nil, []lintreport.Finding{canonicalFinding(1, "workflow の2つ目の文書を YAML として読めません（%v）", err)}
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, []lintreport.Finding{canonicalFinding(1, "workflow の最上位が mapping ではありません")}
	}
	return doc.Content[0], nil
}

// walkCanonical は、n とその子孫の列と mapping のうち、行の検査が読む形でないものの違反を findings へ足します。
func walkCanonical(n *yaml.Node, lines []string, findings *[]lintreport.Finding) {
	switch n.Kind {
	case yaml.SequenceNode:
		if n.Style&yaml.FlowStyle != 0 && !onOneLine(n, n.Line) {
			*findings = append(*findings, canonicalFinding(n.Line, "フロー形式の列を1行に収めてください。行の検査は続きの行をキーの行と読みます"))
		}
		for _, c := range n.Content {
			if problem := inlineProblem(c, lines); problem != "" {
				*findings = append(*findings, canonicalFinding(c.Line, "列の値は、%s。行の検査は値の最初の行だけを読みます", problem))
			}
			walkCanonical(c, lines, findings)
		}
	case yaml.MappingNode:
		walkCanonicalMapping(n, lines, findings)
	}
}

// walkCanonicalMapping は、mapping の n とその子孫のうち、行の検査が読む形でないものの違反を findings へ足します。
func walkCanonicalMapping(n *yaml.Node, lines []string, findings *[]lintreport.Finding) {
	flow := n.Style&yaml.FlowStyle != 0
	if flow && !onOneLine(n, n.Line) {
		*findings = append(*findings, canonicalFinding(n.Line, "フロー形式の mapping を1行に収めてください。行の検査は続きの行をキーの行と読みます"))
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		*findings = append(*findings, mappingEntryFindings(k, v, flow, seen[k.Value], lines)...)
		seen[k.Value] = true
		walkCanonical(v, lines, findings)
	}
}

// mappingEntryFindings は、mapping の1つの組 k・v が行の検査が読む形でない違反を返します。flow は mapping がフロー形式か、
// dup は同じ mapping の前の組に k と同じ名前のキーが在るか。
func mappingEntryFindings(k, v *yaml.Node, flow, dup bool, lines []string) []lintreport.Finding {
	var findings []lintreport.Finding
	if problem := keyProblem(k, lines); problem != "" {
		findings = append(findings, canonicalFinding(k.Line, "キー %q は、%s。行の検査は素の名前を決まった桁で読みます", k.Value, problem))
	}
	problem := valueProblem(k, v, lines)
	if flow {
		problem = inlineProblem(v, lines)
	}
	if problem != "" {
		findings = append(findings, canonicalFinding(v.Line, valueFirstLineFormat, k.Value, problem))
	}
	if dup {
		findings = append(findings, canonicalFinding(k.Line, "同じ mapping にキー %q を2つ置かないでください", k.Value))
	}
	return findings
}

// canonicalJobs は、workflow の最上位 top の jobs: の mapping の job ごとに [canonicalJob] の違反を findings へ足し、mapping の
// job の id の並びと、job の id ごとの step の始まりの行を返します。
func canonicalJobs(top *yaml.Node, lines []string, findings *[]lintreport.Finding) ([]string, map[string][]int) {
	starts := map[string][]int{}
	var ids []string
	for i := 0; i+1 < len(top.Content); i += 2 {
		k, v := top.Content[i], top.Content[i+1]
		if k.Value != "jobs" || v.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(v.Content); j += 2 {
			id, job := v.Content[j].Value, v.Content[j+1]
			if job.Kind != yaml.MappingNode {
				continue
			}
			starts[id] = append(starts[id], canonicalJob(job, lines, findings)...)
			ids = append(ids, id)
		}
	}
	return ids, starts
}

// canonicalJob は、job の mapping の step の形と桁、job の直下のキーの桁、深い値のブロックスカラーの違反を findings へ
// 足し、mapping の step の始まりの行を返します。
func canonicalJob(job *yaml.Node, lines []string, findings *[]lintreport.Finding) []int {
	var starts []int
	for m := 0; m+1 < len(job.Content); m += 2 {
		if jk, jv := job.Content[m], job.Content[m+1]; jk.Value == "steps" && jv.Kind == yaml.SequenceNode {
			starts = append(starts, canonicalSteps(jv, lines, findings)...)
		}
	}
	markColumns(job, jobKeyColumn, findings, canonicalFinding)
	for m := 0; m+1 < len(job.Content); m += 2 {
		jk, jv := job.Content[m], job.Content[m+1]
		switch {
		case jk.Value != "steps":
			if jv.Kind != yaml.ScalarNode {
				deepBlocks(jv, findings, canonicalFinding)
			}
		case jv.Kind == yaml.SequenceNode:
			stepDeepBlocks(jv, findings)
		}
	}
	return starts
}

// canonicalSteps は、steps: の列 steps の step ごとに、`      - <キー>: ` の mapping でないか、キーが決まった桁に無い違反を
// findings へ足し、mapping の step の始まりの行を返します。
func canonicalSteps(steps *yaml.Node, lines []string, findings *[]lintreport.Finding) []int {
	var starts []int
	for _, step := range steps.Content {
		if step.Kind != yaml.MappingNode || len(step.Content) == 0 {
			*findings = append(*findings, canonicalFinding(step.Line, "step は `      - <キー>: ` の mapping で書いてください"))
			continue
		}
		first := step.Content[0]
		starts = append(starts, first.Line)
		if first.Line > len(lines) || !strings.HasPrefix(lines[first.Line-1], "      - ") {
			*findings = append(*findings, canonicalFinding(first.Line, "step は `      - <キー>: ` で始めてください。行の検査は step をこの形で切ります"))
		}
		markStepSubColumns(step, findings)
		markColumns(step, stepKeyColumn, findings, canonicalFinding)
	}
	return starts
}

// markStepSubColumns は、step の env: と with: の mapping の直下のキーが決まった桁に無ければ違反を findings へ足します。
func markStepSubColumns(step *yaml.Node, findings *[]lintreport.Finding) {
	for n := 0; n+1 < len(step.Content); n += 2 {
		sk, sv := step.Content[n], step.Content[n+1]
		if (sk.Value == "env" || sk.Value == "with") && sv.Kind == yaml.MappingNode {
			markColumns(sv, stepSubColumn, findings, canonicalFinding)
		}
	}
}

// stepDeepBlocks は、steps: の列 steps の step の直下の値（env: と with: を除く）の中のブロックスカラーの違反を findings へ
// 足します（[deepBlocks]）。
func stepDeepBlocks(steps *yaml.Node, findings *[]lintreport.Finding) {
	for _, step := range steps.Content {
		for n := 0; step.Kind == yaml.MappingNode && n+1 < len(step.Content); n += 2 {
			if sk, sv := step.Content[n].Value, step.Content[n+1]; sk != "env" && sk != "with" && sv.Kind != yaml.ScalarNode {
				deepBlocks(sv, findings, canonicalFinding)
			}
		}
	}
}

// splitMismatch は、行の検査（workflow.SplitJobs と SplitSteps）が読む job の id の並びと step の始まりの行が、YAML の
// 構造で読んだ ids と starts と違えば、その違反を返します。
func splitMismatch(source string, ids []string, starts map[string][]int) []lintreport.Finding {
	var findings []lintreport.Finding
	split := workflow.SplitJobs(source)
	splitIDs := make([]string, 0, len(split.Jobs))
	for _, job := range split.Jobs {
		splitIDs = append(splitIDs, job.ID)
	}
	if !slices.Equal(splitIDs, ids) {
		findings = append(findings, canonicalFinding(1, "job を、行の検査は %v、YAML は %v と読みます。行の検査が読む形で書いてください", splitIDs, ids))
	}
	for _, job := range split.Jobs {
		var steps []int
		for _, step := range workflow.SplitSteps(job) {
			steps = append(steps, step.Number)
		}
		if !slices.Equal(steps, starts[job.ID]) {
			findings = append(findings, canonicalFinding(job.Number, "job %s の step を、行の検査は %v 行目から、YAML は %v 行目から始まると読みます。行の検査が読む形で書いてください", job.ID, steps, starts[job.ID]))
		}
	}
	return findings
}

// onOneLine は、n とその子孫がすべて line の行に在るかを返します。
func onOneLine(n *yaml.Node, line int) bool {
	if n.Line != line {
		return false
	}
	for _, c := range n.Content {
		if !onOneLine(c, line) {
			return false
		}
	}
	return true
}

// deepBlocks は、job の中で、job と step の直下より深い値（step の env: と with: の下を除く）にブロックスカラーが
// 在れば違反を足します。job の中のブロックスカラーの中身は、決まった桁で読む行の検査に読まれる。
func deepBlocks(n *yaml.Node, findings *[]lintreport.Finding, finding func(int, string, ...any) lintreport.Finding) {
	switch n.Kind {
	case yaml.ScalarNode:
		if n.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 {
			*findings = append(*findings, finding(n.Line, "job の中の深い値をブロックスカラーで書かないでください（step の run:・env:・with: と job の if: のほか）。中身を行の検査が読みます"))
		}
	case yaml.MappingNode:
		for i := 1; i < len(n.Content); i += 2 {
			deepBlocks(n.Content[i], findings, finding)
		}
	case yaml.SequenceNode:
		for _, c := range n.Content {
			deepBlocks(c, findings, finding)
		}
	}
}

// markColumns は、n の直下のキーが column の桁に在り、workflow・job・step の直下ならその値が置けるブロックスカラー
// だけであることを検査します（[blockProblem]）。
func markColumns(n *yaml.Node, column int, findings *[]lintreport.Finding, finding func(int, string, ...any) lintreport.Finding) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if column != stepSubColumn && k.Value != strings.ToLower(k.Value) {
			*findings = append(*findings, finding(k.Line, "キー %q を小文字で書いてください。行の検査は小文字の名前で読みます", k.Value))
		}
		if k.Column != column {
			*findings = append(*findings, finding(k.Line, "キー %q を %d 桁目に置いてください（%d 桁目）。行の検査は決まった桁で読みます", k.Value, column, k.Column))
		}
		if column != stepSubColumn {
			if problem := blockProblem(k, v, column); problem != "" {
				*findings = append(*findings, finding(v.Line, valueFirstLineFormat, k.Value, problem))
			}
		}
	}
}

// valueProblem は、mapping のキー k の scalar の値 v が、行の検査が読む形でない理由を返します。素の値は同じ行で終わり
// （続きの行に書いた `|| true` を行の検査は読まない）、引用符の値は同じ行で閉じる（続きの行に書いた `- name:` を行の
// 検査は step と読む）。空の値とブロックスカラーはここでは問わない（[blockProblem]）。フロー形式の mapping の値は
// 呼び出し側が問わない —— job・step・env: と with: の直下のフロー形式は桁の検査で落ち、ほかの行の検査はフロー形式を
// 読めないとして落とすか、決まった行の字面を求める。
func valueProblem(k, v *yaml.Node, lines []string) string {
	if v.Kind != yaml.ScalarNode || v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || v.Tag == "!!null" && v.Value == "" {
		return ""
	}
	if v.Line != k.Line || v.Line < 1 || v.Line > len(lines) {
		return "キーと同じ行に書いてください"
	}
	rest := []rune(lines[v.Line-1])
	if v.Column < 1 || v.Column > len(rest) {
		return "キーと同じ行に書いてください"
	}
	if v.Anchor != "" || v.Style&yaml.TaggedStyle != 0 {
		return tagOrAnchorProblem
	}
	if v.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
		return quotedValueProblem(rest[v.Column-1:])
	}
	if strings.TrimRight(trailingComment.ReplaceAllString(string(rest[v.Column-1:]), ""), " \t") != v.Value {
		return "同じ行で終えてください（続きの行に書かない）"
	}
	return ""
}

// quotedValueProblem は、引用符で始まる値の、行の残り rest が、同じ行で引用符を閉じ、その後にコメントのほかを持たなければ
// 空を、そうでなければその理由を返します。
func quotedValueProblem(rest []rune) string {
	end := quotedEnd(rest)
	if end < 0 {
		return unclosedQuoteProblem
	}
	if after := strings.TrimLeft(string(rest[end:]), " \t"); after != "" && !strings.HasPrefix(after, "#") {
		return unclosedQuoteProblem
	}
	return ""
}

// inlineProblem は、列の要素とフロー形式の mapping の値の scalar v が、行の検査が読む形でない理由を返します。値は
// 始まった行で終える —— 引用符は同じ行で閉じ、素の値は続きの行に書かない。ブロックスカラーと空の値は問わない。
func inlineProblem(v *yaml.Node, lines []string) string {
	if v.Kind != yaml.ScalarNode || v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || v.Tag == "!!null" && v.Value == "" {
		return ""
	}
	if v.Anchor != "" || v.Style&yaml.TaggedStyle != 0 {
		return tagOrAnchorProblem
	}
	if v.Line < 1 || v.Line > len(lines) || v.Column < 1 || v.Column > len([]rune(lines[v.Line-1])) {
		return "読める行に書いてください"
	}
	rest := []rune(lines[v.Line-1])[v.Column-1:]
	if v.Style&(yaml.DoubleQuotedStyle|yaml.SingleQuotedStyle) != 0 {
		if quotedEnd(rest) < 0 {
			return unclosedQuoteProblem
		}
		return ""
	}
	if !strings.HasPrefix(string(rest), v.Value) {
		return "同じ行で終えてください（続きの行に書かない）"
	}
	return ""
}

// quotedEnd は、引用符で始まる s の、閉じる引用符の次の位置を返します。閉じなければ -1 を返す。二重引用符は \ の
// 次の1文字を、一重引用符は ” を、閉じる引用符と読まない。
func quotedEnd(s []rune) int {
	if len(s) == 0 {
		return -1
	}
	q := s[0]
	for i := 1; i < len(s); i++ {
		switch {
		case q == '"' && s[i] == '\\':
			i++
		case s[i] == q && q == '\'' && i+1 < len(s) && s[i+1] == '\'':
			i++
		case s[i] == q:
			return i + 1
		}
	}
	return -1
}

// blockProblem は、workflow・job・step の直下のキー k の値 v がブロックスカラーで、そこに置けないときの理由を返します。
// ブロックスカラーは step の run: と job の if:（jobKey が続きの行を読む）にだけ置ける —— 浅い桁のブロックスカラーの
// 中身は、決まった桁で読む行の検査（persist-credentials: や ref:）に読まれる。
func blockProblem(k, v *yaml.Node, column int) string {
	if v.Kind != yaml.ScalarNode || v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0 {
		return ""
	}
	if column == stepKeyColumn && k.Value == "run" || column == jobKeyColumn && k.Value == "if" {
		return ""
	}
	return "ブロックスカラーで書かないでください（step の run: と job の if: のほか）"
}

// keyProblem は、mapping のキー k が素の名前でない理由を返します。素の名前なら空を返す。
func keyProblem(k *yaml.Node, lines []string) string {
	switch {
	case k.Kind != yaml.ScalarNode:
		return "scalar で書いてください"
	case k.Style != 0:
		return "引用符やブロックで書かず、素の名前で書いてください"
	case k.Anchor != "" || k.Tag != "!!str":
		return tagOrAnchorProblem
	case k.Line < 1 || k.Line > len(lines):
		return "読める行に書いてください"
	}
	line := []rune(lines[k.Line-1])
	if k.Column < 1 || k.Column > len(line) || !strings.HasPrefix(string(line[k.Column-1:]), k.Value) {
		return "字面どおりの名前で書いてください（明示のキーとエスケープを使わない）"
	}
	rest := strings.TrimLeft(string(line[k.Column-1+len([]rune(k.Value)):]), " \t")
	if !strings.HasPrefix(rest, ":") {
		return "名前の直後に : を置いてください"
	}
	return ""
}

// refusalAccountEnv は、拒否の step の env: に置いてよい、比べる値のほかの行です。run: は secret の有無だけを見る。
const refusalAccountEnv = "ACCOUNT_ID: ${{ secrets.AWS_ACCOUNT_ID }}"

// refusalKeys は、拒否の step が持てるキーです。if:・continue-on-error: は拒否を skip や成功に替え、shell:・
// working-directory: は run: の本文を実行させない。ほかのキーも拒否の役に立たない。
var refusalKeys = []string{"name", "id", "env", "run"}

// checkRefusalKeys は、拒否の step の mapping のキーが [refusalKeys] だけで、id: の値が id であることを、YAML の構造で
// 検査します。明示のキー（`? if`）・タグ・アンカーを付けたキーも、構造では同じキーとして読む。
func checkRefusalKeys(read stepNode, step workflow.Step, id string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for i := 0; i+1 < len(read.mapping.Content); i += 2 {
		k := read.mapping.Content[i]
		if k.Kind != yaml.ScalarNode || !slices.Contains(refusalKeys, k.Value) {
			findings = append(findings, finding(read.line(k), "step %s に置けるキーは %s だけです（%s）。ほかのキーは拒否を skip するか、run: を実行させません（ADR-0602 決定14）", id, strings.Join(refusalKeys, "・"), k.Value))
		}
	}
	if ids := read.values("id"); len(ids) != 1 || ids[0].Kind != yaml.ScalarNode || ids[0].Value != id {
		findings = append(findings, finding(step.Number, "step %s の id: を、YAML の構造でも %s の1つにしてください", id, id))
	}
	return findings
}

// stepNode は、YAML として読んだ1つの step の mapping と、step の先頭のファイルの行番号です。
type stepNode struct {
	mapping *yaml.Node
	offset  int
}

// readStep は、step の行を YAML の1つの文書として読み、step の mapping を返します。step は `- ` の1つの項目で
// なければならない。アンカーとエイリアスは step の外を指せないので、読めないとして落とす。CR を含む行も落とす ——
// 行は LF だけで切るが、YAML は単独の CR でも行を切る。
func readStep(step workflow.Step) (stepNode, error) {
	if len(step.Lines) == 0 {
		return stepNode{}, errStepShape
	}
	texts := make([]string, 0, len(step.Lines))
	for _, l := range step.Lines {
		if strings.Contains(l.Text, "\r") {
			return stepNode{}, errStepCR
		}
		texts = append(texts, l.Text)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(texts, "\n")), &doc); err != nil {
		return stepNode{}, xerrors.Wrap(err, "YAML")
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.SequenceNode || len(doc.Content[0].Content) != 1 || doc.Content[0].Content[0].Kind != yaml.MappingNode {
		return stepNode{}, errStepShape
	}
	return stepNode{mapping: doc.Content[0].Content[0], offset: step.Lines[0].Number - 1}, nil
}

// values は、step の mapping の key のキーの値を、現れた順にすべて返します。同じキーが2つあれば2つ返す。
func (n stepNode) values(key string) []*yaml.Node {
	var vs []*yaml.Node
	for i := 0; i+1 < len(n.mapping.Content); i += 2 {
		if k := n.mapping.Content[i]; k.Kind == yaml.ScalarNode && k.Value == key {
			vs = append(vs, n.mapping.Content[i+1])
		}
	}
	return vs
}

func (n stepNode) line(node *yaml.Node) int {
	return n.offset + node.Line
}

// bodyLine は、拒否の run: の、字面がちょうど text の行に当たる正規表現を返します。前の空白だけを許す。
func bodyLine(text string) *regexp.Regexp {
	return regexp.MustCompile(`^\s*` + regexp.QuoteMeta(text) + `$`)
}

// refusalLine は、text の後に [refusalFail] を置いた行に当たる正規表現を返します。text が空なら、前の行を継いだ
// 失敗だけの行に当たる。
func refusalLine(text string) *regexp.Regexp {
	return regexp.MustCompile(`^\s*` + regexp.QuoteMeta(text) + `\s*` + refusalFail + `\s*$`)
}

// checkTriggerForm は、push と workflow_dispatch の起動条件がブロック形式で、workflow_dispatch が inputs を
// 持たないことを検査します。kind は違反の文に出す job の種別です。
func checkTriggerForm(w workflowInfo, kind string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, k := range []string{"push", "workflow_dispatch"} {
		for _, l := range w.on[k] {
			if strings.Contains(l.Text, "{") {
				findings = append(findings, finding(l.Number, "%s の workflow の起動条件をフロー形式で書かないでください。paths と inputs を読めません", kind))
			}
		}
	}
	for _, l := range w.on["workflow_dispatch"] {
		if inputsKey.MatchString(l.Text) {
			findings = append(findings, finding(l.Number, "%s の workflow_dispatch に inputs を置かないでください。ref や commit を入力に取らせません（ADR-0602 決定14）", kind))
		}
	}
	return findings
}

// checkDaily は、種別 k が1日1回の schedule を要求するとき（cientry の Daily）、workflow の schedule が引用符で囲んだ
// 1日1回の cron をちょうど1つ持つことを検査します。schedule が無いか、cron と読めない行が在れば落とす。
func checkDaily(w workflowInfo, k cientry.Kind, kind string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	if !k.Daily {
		return nil
	}
	body, ok := w.on[cientry.EventSchedule]
	if !ok {
		return []lintreport.Finding{finding(w.onLine, "%s の job を持つ workflow に、1日1回の schedule を置いてください（`- cron: '<分> <時> * * *'` を1つ）", kind)}
	}
	var daily int
	for _, l := range body {
		m := cronLine.FindStringSubmatch(l.Text)
		if m == nil || !dailyCron.MatchString(m[1]+m[2]) {
			return []lintreport.Finding{finding(l.Number, "%s の workflow の schedule は、`- cron: '<分> <時> * * *'`（1日1回）だけにしてください", kind)}
		}
		daily++
	}
	if daily != 1 {
		return []lintreport.Finding{finding(w.onLine, "%s の workflow の schedule に、1日1回の cron をちょうど1つ置いてください（%d 個）", kind, daily)}
	}
	return nil
}

// checkNoCancel は、job か workflow 全体に concurrency が在り、在るものがすべて cancel-in-progress: false で
// あることを検査します。どちらの concurrency も実行中の run か job を取り消しうる。
func checkNoCancel(job workflow.Job, w workflowInfo, kind string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	wfHas, jobHas := hasConcurrency(w.preamble, ""), hasConcurrency(job.Lines, "    ")
	if !wfHas && !jobHas || wfHas && !cancelsNothing(w.preamble, "") || jobHas && !cancelsNothing(job.Lines, "    ") {
		return []lintreport.Finding{finding(job.Number, "%s の job か workflow 全体に cancel-in-progress: false の concurrency を置いてください", kind)}
	}
	return nil
}

// checkRole は、資格情報の CI_ENV と CI_ROLE が、job の種別の入口 make ci-<種別>-<env>-<root> の env と、root と
// 種別が決める role（entryCredential）に一致し、lock の解除の job のほかが lock の解除の role を取らないことを
// 検査します。入口がちょうど1つでない job は比べない —— 入口の数の違反を checkTerraform・checkHoldEntry・
// checkUnlockEntry が出す。
func checkRole(job workflow.Job, cred workflow.Line, role, kind string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	if kind != cientry.Unlock && kind != cientry.Hold && kind != cientry.Reimport && isUnlockRole(role) {
		findings = append(findings, finding(cred.Number, "%s の role は lock の解除の job（make ci-unlock-*）だけが取ってください", role))
	}
	entries := kindEntries(job, kind)
	if len(entries) != 1 {
		return findings
	}
	envRoot := entryRuns[kind].FindStringSubmatch(entries[0].Text)[1]
	env, want, ok := entryCredential(kind, envRoot)
	if !ok {
		return append(findings, finding(entries[0].Number, "入口 make ci-%s-%s の root を読めません。<env>-identity か <env>-workload の名前にしてください（ADR-0604 決定5）", kind, envRoot))
	}
	if role != want {
		switch kind {
		case cientry.Unlock:
			findings = append(findings, finding(cred.Number, "lock の解除の job は %s の role を取ってください（%s）。その root の lock file を消す権限だけを持つ role です", want, role))
		case cientry.Hold:
			findings = append(findings, finding(cred.Number, "lock を残す job は %s の role を取ってください（%s）。その root の apply の job と同じ role で lock を取ります（ADR-0604 決定8）", want, role))
		case cientry.Reimport:
			findings = append(findings, finding(cred.Number, "state の取り込み直しの job は %s の role を取ってください（%s）。その root の apply の job と同じ role で state を直します（ADR-0602 決定13）", want, role))
		default:
			if !isUnlockRole(role) {
				findings = append(findings, finding(cred.Number, "%s の job は %s の role を取ってください（%s）。入口 make ci-%s-%s の root が決める role です（ADR-0604 決定3・4）", kind, want, role, kind, envRoot))
			}
		}
	}
	if m := ciEnv.FindStringSubmatch(cred.Text); m != nil && m[1] != env {
		findings = append(findings, finding(cred.Number, "資格情報の CI_ENV=%s が、入口 make ci-%s-%s の env %s と違います", m[1], kind, envRoot, env))
	}
	return findings
}

func isUnlockRole(role string) bool {
	return slices.ContainsFunc(cientry.Kinds(), func(k cientry.Kind) bool {
		return k.Lock == cientry.LockRemove && kindHasRole(k, role)
	})
}

func kindHasRole(k cientry.Kind, role string) bool {
	return role != "" && (k.Role(cientry.RootIdentity) == role || k.Role(cientry.RootWorkload) == role)
}

// eventsAllowed は、workflow の起動のイベント keys が空でなく、すべて種別 k が起動として許すイベントかを返します。
func eventsAllowed(keys []string, k cientry.Kind) bool {
	return len(keys) > 0 && !slices.ContainsFunc(keys, func(e string) bool { return !slices.Contains(k.Events, e) })
}

// entryCredential は、入口 make ci-<kind>-<envRoot> の envRoot を末尾の -identity か -workload で切り、
// 資格情報が取るべき env と role を返します（ADR-0604 決定3・4・8）。どちらの接尾辞でもないか、env が空か、種別が登録簿に
// 無ければ ok を偽にする。
func entryCredential(kind, envRoot string) (env, role string, ok bool) {
	k, ok := cientry.Lookup(kind)
	if !ok {
		return "", "", false
	}
	env, root, ok := cientry.SplitEnvRoot(envRoot)
	if !ok {
		return "", "", false
	}
	return env, k.Role(root), true
}

// kindOf は、この検査が規則で名指す種別。どれかが登録簿に無ければ、零値の種別で検査を組まないよう起動時に panic する。
var kindOf = func() map[string]cientry.Kind {
	m, err := namedKinds(cientry.Lookup)
	if err != nil {
		// 終了コード 2 は「対象が無い」に当てているので、panic ではなく 1 で終える。
		fmt.Fprintln(os.Stderr, "❌ oidc-job-lint:", err)
		os.Exit(1)
	}
	return m
}()

// namedKinds は、規則が名指す種別を lookup で引きます。登録簿に無い種別があればエラーにする。
func namedKinds(lookup func(string) (cientry.Kind, bool)) (map[string]cientry.Kind, error) {
	m := map[string]cientry.Kind{}
	for _, name := range []string{cientry.Plan, cientry.Apply, cientry.Unlock, cientry.Hold, cientry.Reimport, cientry.Drift, cientry.OpsPlan, cientry.OpsApply, cientry.OpsVerify} {
		k, ok := lookup(name)
		if !ok {
			return nil, xerrors.Wrapf(errKindMissing, "%s", name)
		}
		m[name] = k
	}
	return m, nil
}

// entryRuns は、種別ごとの入口の run: の形。捕捉するのは入口の <env>-<root>。
var entryRuns = func() map[string]*regexp.Regexp {
	m := map[string]*regexp.Regexp{}
	for _, k := range cientry.Kinds() {
		m[k.Name] = makeRun(`ci-` + regexp.QuoteMeta(k.Name) + `-([a-z0-9-]+)`)
	}
	return m
}()

// isKindEntry は、行が種別 kind の入口の run: かを返します。入口の数と、資格情報と比べる入口は、この述語で決める。
func isKindEntry(kind, text string) bool {
	return !commentLine.MatchString(text) && !nameLine.MatchString(text) && entryRuns[kind].MatchString(text)
}

func kindEntries(job workflow.Job, kind string) []workflow.Line {
	var lines []workflow.Line
	for _, l := range job.Lines {
		if isKindEntry(kind, l.Text) {
			lines = append(lines, l)
		}
	}
	return lines
}

// checkHold は、lock の解除を障害の前に試すために lock を外さずに残す job を検査します。入口の本数と terraform の
// 直接の実行は checkHoldEntry が、apply の job との group と environment の一致は checkHoldPairing が見る。
func checkHold(job workflow.Job, cred workflow.Line, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	if keys := triggerNames(w.on); !eventsAllowed(keys, kindOf[cientry.Hold]) {
		findings = append(findings, finding(w.onLine, "lock を残す job を持つ workflow の起動は workflow_dispatch だけにしてください。push で起動すると、merge のたびに apply を止める lock を残します（%s）", strings.Join(keys, ", ")))
	}
	findings = append(findings, checkTriggerForm(w, "lock を残す", finding)...)
	findings = append(findings, checkNoCancel(job, w, "lock を残す", finding)...)
	for _, j := range w.jobs {
		if j.ID != job.ID && hasLine(j, otherEntry) {
			findings = append(findings, finding(j.Number, "lock を残す job と同じ workflow に、ほかの CI の入口を持つ job（%s）を置かないでください。同じ run の中で lock を残す処理と並んで走ります", j.ID))
		}
	}
	findings = append(findings, checkRefusal(job, cred, refuseStale, finding)...)
	findings = append(findings, checkRefusalContent(job, refuseStale, finding)...)
	return append(findings, checkHoldEntry(job, finding)...)
}

// checkHoldEntry は、lock を残す job が make ci-hold-* をちょうど1回だけ走らせ、terraform を直に走らせず、他の CI の
// 入口も走らせないことを検査します。
func checkHoldEntry(job workflow.Job, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	entries := 0
	for _, l := range job.Lines {
		if commentLine.MatchString(l.Text) || nameLine.MatchString(l.Text) || installsTF.MatchString(l.Text) {
			continue
		}
		matched := isKindEntry(cientry.Hold, l.Text)
		if matched {
			entries++
		}
		if runsTerraform.MatchString(l.Text) || (!matched && ciEntry.MatchString(l.Text)) {
			findings = append(findings, finding(l.Number, "lock を残す job は terraform を直に走らせず、他の CI の入口も走らせず、make ci-hold-* だけを走らせてください"))
		}
	}
	if entries != 1 {
		findings = append(findings, finding(job.Number, "lock を残す job は make ci-hold-* を1回だけ走らせてください（%d 回）", entries))
	}
	return findings
}

// checkReimport は、taint された resource を state に取り込み直す job（ADR-0602 決定13）を検査します。入口の本数と
// terraform の直接の実行は checkReimportEntry が、apply の job との group と environment の一致は checkHoldPairing が見る。
func checkReimport(job workflow.Job, cred workflow.Line, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	if keys := triggerNames(w.on); !eventsAllowed(keys, kindOf[cientry.Reimport]) {
		findings = append(findings, finding(w.onLine, "state の取り込み直しの job を持つ workflow の起動は workflow_dispatch だけにしてください。push で起動すると、merge のたびに state を書き換える経路になります（%s）", strings.Join(keys, ", ")))
	}
	findings = append(findings, checkTriggerForm(w, "state の取り込み直しの", finding)...)
	findings = append(findings, checkNoCancel(job, w, "state の取り込み直しの", finding)...)
	// 別の root の取り込み直しの job も数える。1回の起動が2つの root の state を書き換えないようにする。
	for _, j := range w.jobs {
		if j.ID != job.ID && hasLine(j, ciEntry) {
			findings = append(findings, finding(j.Number, "state の取り込み直しの job と同じ workflow に、ほかの CI の入口を持つ job（%s）を置かないでください。同じ run の中で state の書き換えと並んで走ります", j.ID))
		}
	}
	for _, l := range job.Lines {
		if jobStrategy.MatchString(l.Text) {
			findings = append(findings, finding(l.Number, "state の取り込み直しの job に strategy を置かないでください。matrix で展開した job が、同じ root の state を並んで書き換えます"))
		}
	}
	findings = append(findings, checkRefusal(job, cred, refuseStale, finding)...)
	findings = append(findings, checkRefusalContent(job, refuseStale, finding)...)
	return append(findings, checkReimportEntry(job, finding)...)
}

// checkReimportEntry は、state の取り込み直しの job が make ci-reimport-* をちょうど1回だけ走らせ、terraform を直に
// 走らせず、他の CI の入口も走らせないことを検査します。
func checkReimportEntry(job workflow.Job, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	entries := 0
	for _, l := range job.Lines {
		if commentLine.MatchString(l.Text) || nameLine.MatchString(l.Text) || installsTF.MatchString(l.Text) {
			continue
		}
		matched := isKindEntry(cientry.Reimport, l.Text)
		if matched {
			entries++
		}
		if runsTerraform.MatchString(l.Text) || (!matched && ciEntry.MatchString(l.Text)) {
			findings = append(findings, finding(l.Number, "state の取り込み直しの job は terraform を直に走らせず、他の CI の入口も走らせず、make ci-reimport-* だけを走らせてください"))
		}
	}
	if entries != 1 {
		findings = append(findings, finding(job.Number, "state の取り込み直しの job は make ci-reimport-* を1回だけ走らせてください（%d 回）", entries))
	}
	return findings
}

// checkUnlock は、state に残った lock を外す job を検査します。人が起動したときだけ走り、実行中の lock の解除を
// 取り消さず、terraform も他の入口も走らせないことを見ます。apply の group との不一致は checkUnlockIsolation が見る。
func checkUnlock(job workflow.Job, cred workflow.Line, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	if keys := triggerNames(w.on); !eventsAllowed(keys, kindOf[cientry.Unlock]) {
		findings = append(findings, finding(w.onLine, "lock の解除の job を持つ workflow の起動は workflow_dispatch だけにしてください。push で起動すると、merge のたびに lock を消す経路になります（%s）", strings.Join(keys, ", ")))
	}
	findings = append(findings, checkTriggerForm(w, "lock の解除", finding)...)
	findings = append(findings, checkNoCancel(job, w, "lock の解除", finding)...)
	for _, j := range w.jobs {
		if j.ID != job.ID && (hasLine(j, runEntry) || hasLine(j, holdEntry) || hasLine(j, reimportEntry)) {
			findings = append(findings, finding(j.Number, "lock の解除の job と同じ workflow に plan と apply と drift と lock を残す job と state の取り込み直しの job（%s）を置かないでください。同じ run の中で lock の解除と並んで走ります", j.ID))
		}
	}
	findings = append(findings, checkRefusal(job, cred, refuseStale, finding)...)
	findings = append(findings, checkRefusalContent(job, refuseStale, finding)...)
	return append(findings, checkUnlockEntry(job, finding)...)
}

// checkUnlockEntry は、lock の解除の job が make ci-unlock-* をちょうど1回だけ走らせ、terraform も他の CI の入口も
// 走らせないことを検査します。
func checkUnlockEntry(job workflow.Job, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	entries := 0
	for _, l := range job.Lines {
		if commentLine.MatchString(l.Text) || nameLine.MatchString(l.Text) || installsTF.MatchString(l.Text) {
			continue
		}
		matched := isKindEntry(cientry.Unlock, l.Text)
		if matched {
			entries++
		}
		if runsTerraform.MatchString(l.Text) || (!matched && ciEntry.MatchString(l.Text)) {
			findings = append(findings, finding(l.Number, "lock の解除の job は terraform も他の CI の入口も走らせず、make ci-unlock-* だけを走らせてください"))
		}
	}
	if entries != 1 {
		findings = append(findings, finding(job.Number, "lock の解除の job は make ci-unlock-* を1回だけ走らせてください（%d 回）", entries))
	}
	return findings
}

// envWord は env の名前の形。log-archive のようにハイフンで区切った語も env の名前である。
const envWord = `[a-z0-9]+(?:-[a-z0-9]+)*`

// deployGateEnvFile は、デプロイブランチ宛の Pull Request の、宛先ごとの workflow の名前。1つ目の部分一致が env である。
var deployGateEnvFile = regexp.MustCompile(`^deploy-gate-(` + envWord + `)\.yaml$`)

var entryNames = func() string {
	kinds := cientry.Kinds()
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = "ci-" + k.Name + "-*"
	}
	return "make " + strings.Join(names, "・")
}()

// groupRecord は、資格情報を取る job のうち apply の job と lock の解除の job と lock を残す job と drift の job の、入口の
// `<env>-<root>` と実効の concurrency の group と environment です。
type groupRecord struct {
	file        string
	job         workflow.Job
	root        string
	group       string
	kind        string
	environment string
}

// groupRecords は、workflow の資格情報を取る job のうち apply・lock の解除・lock を残す・drift の job を、
// workflow をまたぐ照合のために取り出します。
func groupRecords(file, source string) []groupRecord {
	split := workflow.SplitJobs(source)
	var records []groupRecord
	for _, job := range split.Jobs {
		if !assumesRole(job) {
			continue
		}
		kind, entry := cientry.Apply, applyEntry
		switch {
		case isUnlock(job):
			kind, entry = cientry.Unlock, unlockEntry
		case isHold(job):
			kind, entry = cientry.Hold, holdEntry
		case isReimport(job):
			kind, entry = cientry.Reimport, reimportEntry
		case isDrift(job):
			kind, entry = cientry.Drift, driftEntry
		}
		root := entryRoot(job, entry)
		if root == "" {
			continue
		}
		env, _ := environment(job)
		records = append(records, groupRecord{file: file, job: job, root: root, group: effectiveGroup(job, split.Preamble), kind: kind, environment: env})
	}
	return records
}

// entryRoot は、job が走らせる最初の CI の入口から、re が取り出す `<env>-<root>` を返します。無ければ空文字を返す。
func entryRoot(job workflow.Job, re *regexp.Regexp) string {
	for _, l := range job.Lines {
		if commentLine.MatchString(l.Text) || nameLine.MatchString(l.Text) {
			continue
		}
		if m := re.FindStringSubmatch(l.Text); m != nil {
			return m[1]
		}
	}
	return ""
}

// checkUnlockIsolation は、lock の解除の job の concurrency の group が、同じ root の apply の job の group と
// 字面で違うことを検査します。GitHub の concurrency の group はリポジトリの中で workflow をまたいで共有され、
// 同じ group では lock の解除の起動が、待機中の apply の run を取り消す。
func checkUnlockIsolation(records []groupRecord) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, u := range records {
		if u.kind != cientry.Unlock {
			continue
		}
		if problem := isolationProblem(u, records); problem != "" {
			findings = append(findings, lintreport.Finding{File: u.file, Line: u.job.Number, Message: fmt.Sprintf("job %s: %s", u.job.ID, problem)})
		}
	}
	return findings
}

// isolationProblem は、lock の解除の job u の group が apply の job の group と違うと確かめられない理由を返します。
// 確かめられれば空文字を返す。比べる相手は、u の入口と同じ `<env>-<root>` の apply の入口を走らせる job に限り、
// ちょうど1つを要る。
func isolationProblem(u groupRecord, records []groupRecord) string {
	if !isLiteral(u.group) {
		return "lock の解除の job の concurrency の group を字面で書いてください。apply の job の group と違うことを確かめられません"
	}
	var applies []groupRecord
	for _, a := range records {
		if a.kind == cientry.Apply && a.root == u.root {
			applies = append(applies, a)
		}
	}
	if len(applies) != 1 {
		return fmt.Sprintf("make ci-apply-%s を走らせる apply の job が、ちょうど1つではありません（%d 件）。concurrency の group を比べる相手が決まりません", u.root, len(applies))
	}
	a := applies[0]
	if !isLiteral(a.group) {
		return fmt.Sprintf("apply の job %s（%s）の concurrency の group を字面で読めません。lock の解除の job の group と違うことを確かめられません", a.job.ID, a.file)
	}
	if a.group == u.group {
		return fmt.Sprintf("concurrency の group %q が、apply の job %s（%s）の group と同じです。lock の解除の起動が、待機中の apply の run を取り消します", u.group, a.job.ID, a.file)
	}
	return ""
}

// checkHoldPairing は、lock を残す job と state の取り込み直しの job の concurrency の group と environment が、同じ root
// の apply の job のものと字面で一致することを検査します。group が違えば apply と並んで走って lock を奪い合い、
// environment が違えば apply と違う role の信頼条件で lock を取る。
func checkHoldPairing(records []groupRecord) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, h := range records {
		if h.kind != cientry.Hold && h.kind != cientry.Reimport {
			continue
		}
		if problem := holdProblem(h, records); problem != "" {
			findings = append(findings, lintreport.Finding{File: h.file, Line: h.job.Number, Message: fmt.Sprintf("job %s: %s", h.job.ID, problem)})
		}
	}
	return findings
}

// holdProblem は、lock を残す job か state の取り込み直しの job h の group と environment が apply の job のものと一致すると確かめられない理由を
// 返します。確かめられれば空文字を返す。比べる相手は、h の入口と同じ `<env>-<root>` の apply の入口を走らせる job に
// 限り、ちょうど1つを要る。
func holdProblem(h groupRecord, records []groupRecord) string {
	label := "lock を残す job"
	if h.kind == cientry.Reimport {
		label = "state の取り込み直しの job"
	}
	if !isLiteral(h.group) {
		return label + " の concurrency の group を字面で書いてください。apply の job の group と同じことを確かめられません"
	}
	var applies []groupRecord
	for _, a := range records {
		if a.kind == cientry.Apply && a.root == h.root {
			applies = append(applies, a)
		}
	}
	if len(applies) != 1 {
		return fmt.Sprintf("make ci-apply-%s を走らせる apply の job が、ちょうど1つではありません（%d 件）。concurrency の group と environment を比べる相手が決まりません", h.root, len(applies))
	}
	a := applies[0]
	if !isLiteral(a.group) {
		return fmt.Sprintf("apply の job %s（%s）の concurrency の group を字面で読めません。%s の group と同じことを確かめられません", a.job.ID, a.file, label)
	}
	if a.group != h.group {
		return fmt.Sprintf("concurrency の group %q が、apply の job %s（%s）の group %q と違います。apply と並んで走り、lock を奪い合います", h.group, a.job.ID, a.file, a.group)
	}
	if a.environment == "" || a.environment != h.environment {
		return fmt.Sprintf("environment %q が、apply の job %s（%s）の environment %q と違います。lock は apply と同じ role で取ります", h.environment, a.job.ID, a.file, a.environment)
	}
	return ""
}

// isLiteral は、実効の group が字面で読めた値かを返します。空文字は読めなかった group で、式は実行時まで値が決まらない。
func isLiteral(group string) bool {
	return group != "" && !strings.Contains(group, "${{")
}

// effectiveGroup は、job の concurrency が在ればその group を、無ければ workflow 全体の group を返します。
func effectiveGroup(job workflow.Job, preamble []workflow.Line) string {
	if hasConcurrency(job.Lines, "    ") {
		return concurrencyGroup(job.Lines, "    ")
	}
	return concurrencyGroup(preamble, "")
}

// concurrencyGroup は、indent の桁の concurrency の group を、引用符を外して返します。1行に書いた形は値そのものを返す。
// 読めなければ空文字を返す。
func concurrencyGroup(lines []workflow.Line, indent string) string {
	for i, l := range lines {
		if m := concurrencyIs.FindStringSubmatch(l.Text); m != nil && m[1] == indent {
			return literalGroup(m[2])
		}
		if m := concurrencyAt.FindStringSubmatch(l.Text); m == nil || m[1] != indent {
			continue
		}
		if group, found := blockGroup(lines[i+1:], indent); found {
			return group
		}
	}
	return ""
}

// blockGroup は、indent の桁の concurrency: の行に続く lines の、その mapping の group の値を、引用符を外して返します。
// mapping が終わるまでに group が無ければ、found は偽。空の行とコメントの行は読み飛ばす。
func blockGroup(lines []workflow.Line, indent string) (group string, found bool) {
	for _, next := range lines {
		if strings.TrimSpace(next.Text) == "" || commentLine.MatchString(next.Text) {
			continue
		}
		if !strings.HasPrefix(next.Text, indent+"  ") {
			return "", false
		}
		if m := groupAt.FindStringSubmatch(next.Text); m != nil && m[1] == indent+"  " {
			return literalGroup(m[2]), true
		}
	}
	return "", false
}

// literalGroup は、1行に書いた group の値から引用符を外して返します。ブロックスカラー（| や >）とフロー形式は
// 値が次の行か括弧の中にあって読めないので、空文字を返す。
func literalGroup(value string) string {
	if blockScalar.MatchString(value) || strings.HasPrefix(value, "{") {
		return ""
	}
	return strings.Trim(value, `"'`)
}

func isUnlock(job workflow.Job) bool {
	return hasLine(job, unlockEntry)
}

func isHold(job workflow.Job) bool {
	return hasLine(job, holdEntry)
}

func isReimport(job workflow.Job) bool {
	return hasLine(job, reimportEntry)
}

func isDrift(job workflow.Job) bool {
	return hasLine(job, driftEntry)
}

func hasLine(job workflow.Job, re *regexp.Regexp) bool {
	return slices.ContainsFunc(job.Lines, func(l workflow.Line) bool {
		return !commentLine.MatchString(l.Text) && !nameLine.MatchString(l.Text) && re.MatchString(l.Text)
	})
}

// gate は、資格情報を取る job が needs に置ける、資格情報を持たない検査の job の種類です。job は名前ではなく、
// 走らせる make のターゲット（marks）で見分けます。その job に置ける run: は marks の1つだけで、check は違反の文に
// 出す検査の make です。
type gate struct {
	noun, label, check string
	marks              *regexp.Regexp
	// env は、検査の step が env: に置ける名前。空なら env: を置けない。
	env []string
	// inline は、検査の job が検査の step のほかに置ける、go-modules の action の download と同じ step の正本。PR の木
	// ではない commit を checkout する検査の job は、その木に action が在るとは限らないので、同じ step を inline で持つ
	// （go-modules-lint）。ゼロ値は何にも当たらない。
	inline gomodules.Download
}

var (
	detectionGate = gate{noun: "検出", label: "検出の job", check: "make infra-code-gate", marks: detection}
	orderGate     = gate{noun: "順序の検査", label: "順序の検査の job", check: "make resource-order-check", marks: orderCheck}
	layerGate     = gate{noun: "層の検査", label: "層の検査の job", check: "make layer-check", marks: layerCheck}
	rootGate      = gate{noun: "root の検査", label: "root の検査の job", check: "make root-check", marks: rootCheck}
	// targetGate は、drift の job が待つ、デプロイブランチの先頭の commit を解く job（資格情報を持たない）。
	targetGate = gate{noun: "drift の木の解決", label: "drift の木の job", check: "make ci-target-drift CI_ENV=<env>", marks: targetRun}
	// applyGates は、apply の job が検出に加えて必ず待ち、Pull Request の必須検査も走らせる検査である。
	applyGates = []gate{orderGate, layerGate, rootGate}
	// sourceGate は、Pull Request の head が線から来たことの検査（ADR-0603 決定31）。受付の job が昇格の受付と併せて、
	// base の commit の検査のコードと宣言で走らせる。
	sourceGate = gate{noun: "Pull Request の出所の検査", label: "出所の検査の job", check: "make deploy-source-check", marks: sourceCheck, env: sourceEnvKeys}
	// lockGate は base の commit のコードと宣言で走らせる。Pull Request 自身に受付の判定を変えさせないため。
	// lockJobPrefix は、受付の job の id の頭。後ろに deploy-gate-<env>.yaml の env が付く（required の context の名前）。
	lockJobPrefix = "deploy-source-check-"
	lockGate      = gate{noun: "出所の検査と昇格の受付", label: "受付の job", check: "make deploy-source-check と make promotion-lock-gate と make promotion-egress-gate", marks: lockCheck, env: lockEnvKeys}
)

// checkDetection は、job が同じ workflow の検出の job の成功を待つことを検査します（ADR-0601 決定9）。
// needs に置けるのは検出の job と applyGates の検査の job で、どれも同じ形の規則で見ます。workload root の apply の
// job に限り、同じ env の identity root の apply の job も置ける（upstreamApply）。job の if: は、status の関数で失敗を
// 越えないよう、検出の成功と、needs のすべての検査と identity root の apply の成功を含むときだけ認めます。if: は
// [ifCondition] で読む。
func checkDetection(job workflow.Job, jobs []workflow.Job, gateEnv string, download gomodules.Download, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var dn detectionNeeds
	var findings []lintreport.Finding
	drift := isDrift(job)
	for _, n := range needs(job) {
		i := slices.IndexFunc(jobs, func(j workflow.Job) bool { return j.ID == n })
		if i < 0 || !dn.add(job, jobs[i], drift, gateEnv, download) {
			findings = append(findings, finding(job.Number, "needs の %s は、%s ではありません。資格情報を取る job が待つ job は、これらの形に限ります", n, allowedNeeds()))
		}
	}
	if gateEnv != "" && slices.ContainsFunc(jobs, mentionsLock) && !slices.Contains(needs(job), lockJobPrefix+gateEnv) {
		findings = append(findings, finding(job.Number, "plan の job の needs に、受付の job %s%s を置いてください。受付の前に plan を始めます", lockJobPrefix, gateEnv))
	}
	if len(dn.detectors) == 0 {
		return append(findings, finding(job.Number, "needs に、make infra-code-gate を走らせる job を同じ workflow の中に置いてください。資格情報を取る job は検出より先にコードを実行しません（ADR-0601 決定9）"))
	}
	findings = append(findings, dn.gateJobFindings(finding)...)
	// drift の job の if: は、木の job と検出の job の成功と昇格の済みを checkDriftTree が見る（if: を欠けば違反にする）。
	cond, at, ok := ifCondition(job)
	if !ok || drift {
		return findings
	}
	return append(findings, dn.ifFindings(cond, at, finding)...)
}

// gatedJob は、資格情報を取る job が needs に置く検査の job と、それを見る規則。
type gatedJob struct {
	job  workflow.Job
	gate gate
}

// detectionNeeds は、資格情報を取る job の needs の先の job を、検出の job（detectors）・同じ env の identity root の apply の
// job（upstream）・drift の木の job（targets）・ほかの検査の job（checks）に分けたもの。
type detectionNeeds struct {
	detectors, upstream, targets []workflow.Job
	checks                       []gatedJob
}

// add は、job の needs の先の dep を、その形に合う組へ足します。drift は job が drift の job か、gateEnv は job が
// deploy-gate-<env>.yaml の plan の job ならその env、download は受付の job が置ける go-modules の download の step の正本。
// dep がどの形でもなければ何も足さずに偽を返す。
func (dn *detectionNeeds) add(job, dep workflow.Job, drift bool, gateEnv string, download gomodules.Download) bool {
	switch {
	case runsGate(dep, detectionGate):
		dn.detectors = append(dn.detectors, dep)
	case drift && runsGate(dep, targetGate):
		dn.targets = append(dn.targets, dep)
	case upstreamApply(job, dep):
		dn.upstream = append(dn.upstream, dep)
	case gateEnv != "" && dep.ID == lockJobPrefix+gateEnv && runsGate(dep, gate{marks: lockRun}) && runsGate(dep, sourceGate):
		g := lockGate
		g.inline = download
		dn.checks = append(dn.checks, gatedJob{dep, g})
	default:
		k := slices.IndexFunc(applyGates, func(g gate) bool { return runsGate(dep, g) })
		if k < 0 {
			return false
		}
		dn.checks = append(dn.checks, gatedJob{dep, applyGates[k]})
	}
	return true
}

// gateJobFindings は、drift の木の job・検出の job・ほかの検査の job を、それぞれの規則の [checkGateJob] で検査します。
// 検出の job は needs に drift の木の job を置ける。
func (dn *detectionNeeds) gateJobFindings(finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	findings := make([]lintreport.Finding, 0, len(dn.targets)+len(dn.detectors)+len(dn.checks))
	targetIDs := make([]string, 0, len(dn.targets))
	for _, t := range dn.targets {
		targetIDs = append(targetIDs, t.ID)
		findings = append(findings, checkGateJob(t, targetGate, nil, finding)...)
	}
	for _, d := range dn.detectors {
		findings = append(findings, checkGateJob(d, detectionGate, targetIDs, finding)...)
	}
	for _, c := range dn.checks {
		findings = append(findings, checkGateJob(c.job, c.gate, nil, finding)...)
	}
	return findings
}

// ifFindings は、at 行目の job の if: の式 cond が、status の関数・論理和・否定を持つか、検出の job のどれかと、ほかの検査の
// job と identity root の apply の job のすべての成功を含まなければ、その違反を返します。
func (dn *detectionNeeds) ifFindings(cond string, at int, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	if escapesFailure(cond) {
		findings = append(findings, finding(at, "job の if: に status の関数・|| ・! を置かないでください。検出の失敗を越えて走ります"))
	}
	if !slices.ContainsFunc(dn.detectors, func(d workflow.Job) bool { return requiresSuccess(cond, d.ID) }) {
		findings = append(findings, finding(at, needsSuccessFormat, dn.detectors[0].ID))
	}
	for _, c := range dn.checks {
		if !requiresSuccess(cond, c.job.ID) {
			findings = append(findings, finding(at, needsSuccessFormat, c.job.ID))
		}
	}
	for _, u := range dn.upstream {
		if !requiresSuccess(cond, u.ID) {
			findings = append(findings, finding(at, needsSuccessFormat, u.ID))
		}
	}
	return findings
}

// upstreamApply は、job が workload root の apply の job で、dep が同じ env の identity root の apply の job かを返します。
// 待たれる側は資格情報を取り、入口を run: の値そのものとして持つ job に限る。字面に入口を含むだけの job は待てない。
func upstreamApply(job, dep workflow.Job) bool {
	if isUnlock(job) || isHold(job) || isReimport(job) || isUnlock(dep) || isHold(dep) || isReimport(dep) || !hasLine(dep, credentials) {
		return false
	}
	env, ok := strings.CutSuffix(entryRoot(job, ciApply), workloadSuffix)
	return ok && env != "" && entryRoot(dep, ciApply) == env+identitySuffix
}

// checkUpstream は、workload root の apply の job が、同じ workflow の同じ env の identity root の apply の job を
// needs に持つことを検査します。待たないと、identity root の apply が書く権限を使う前に走る。
func checkUpstream(job workflow.Job, jobs []workflow.Job, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, dep := range jobs {
		if dep.ID != job.ID && upstreamApply(job, dep) && !slices.Contains(needs(job), dep.ID) {
			findings = append(findings, finding(job.Number, "workload root の apply の job の needs に、同じ env の identity root の apply の job %s を置いてください。identity root の apply が書く権限を使う前に走ります", dep.ID))
		}
	}
	return findings
}

// mentionsLock は、job が受付（promotion-lock-gate）に触れうるかを返します。コメントの行の外の字面と、YAML として読んだ
// step の run: の値（引用符とエスケープの書き方に依らない）の、どちらかに在れば真。触れうるものは受付とみなし、plan の
// job に待つことを求める向きに倒す。形そのものは、plan の job が待てば checkGateJob が見る。
func mentionsLock(job workflow.Job) bool {
	if slices.ContainsFunc(job.Lines, func(l workflow.Line) bool {
		return !commentLine.MatchString(l.Text) && strings.Contains(l.Text, "promotion-lock-gate")
	}) {
		return true
	}
	for _, step := range workflow.SplitSteps(job) {
		read, err := readStep(step)
		if err != nil {
			continue
		}
		if slices.ContainsFunc(read.values("run"), func(v *yaml.Node) bool {
			return v.Kind == yaml.ScalarNode && strings.Contains(v.Value, "promotion-lock-gate")
		}) {
			return true
		}
	}
	return false
}

// lockHandoff は、identity root の昇格の plan の入口へ、受付の job の出力と Pull Request の base を渡す step の env: の
// 名前と値です。入口は昇格でこの値を必須にするので、渡し漏れは plan の失敗として現れるが、ここでは workflow の字面で先に落とす。
func lockHandoff(env string) [][2]string {
	out := "${{ needs." + lockJobPrefix + env + ".outputs."
	return [][2]string{
		{"CI_LOCK_RUN_ID", out + "apply-run-id }}"},
		{"CI_LOCK_RUN_ATTEMPT", out + "apply-run-attempt }}"},
		{"CI_LOCK_HEAD_SHA", out + "apply-head-sha }}"},
		{"CI_LOCK_MODE", out + "mode }}"},
		{"CI_PR_BASE_SHA", "${{ github.event.pull_request.base.sha }}"},
	}
}

// lockHandoffEnv は、w が受付（[mentionsLock]）を持つ deploy-gate-<env>.yaml なら env を、そうでなければ空を返します。
func lockHandoffEnv(w workflowInfo) string {
	m := deployGateEnvFile.FindStringSubmatch(filepath.Base(w.file))
	if m == nil || !slices.ContainsFunc(w.jobs, mentionsLock) {
		return ""
	}
	return m[1]
}

// handoffEntries は、lines のうち、identity root の plan の入口（make ci-plan-<env>-identity）の run: の行を返します。
// 入口の見分け方は、入口の数と資格情報との一致を決める [isKindEntry] と同じにする。
func handoffEntries(lines []workflow.Line, env string) []workflow.Line {
	var found []workflow.Line
	for _, l := range lines {
		if !isKindEntry(cientry.Plan, l.Text) {
			continue
		}
		if m := entryRuns[cientry.Plan].FindStringSubmatch(l.Text); m[1] == env+identitySuffix {
			found = append(found, l)
		}
	}
	return found
}

// checkLockHandoff は、受付を持つ deploy-gate の workflow で、identity root の plan の入口を走らせる step が、
// lockHandoff の名前を1つずつ、決めた値で持つことを検査します。入口の行を step に帰属できなければ、渡し先を
// 読めないとして落とす。
func checkLockHandoff(job workflow.Job, env string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	inSteps := map[int]bool{}
	for _, step := range workflow.SplitSteps(job) {
		entries := handoffEntries(step.Lines, env)
		if len(entries) == 0 {
			continue
		}
		for _, l := range entries {
			inSteps[l.Number] = true
		}
		findings = append(findings, stepHandoffFindings(step, env, finding)...)
	}
	for _, l := range handoffEntries(job.Lines, env) {
		if !inSteps[l.Number] {
			findings = append(findings, finding(l.Number, "identity root の plan の入口の行を step に帰属できません。受付の値の渡し先を読めません"))
		}
	}
	return findings
}

// stepHandoffFindings は、identity root の plan の入口を走らせる step の env: が、lockHandoff の名前ごとに決めた値をちょうど
// 1つ持たなければ、その違反を返します。
func stepHandoffFindings(step workflow.Step, env string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	got := map[string][]string{}
	for _, e := range stepEnvLines(step) {
		if e.kind == envEntry {
			got[e.key] = append(got[e.key], e.value)
		}
	}
	var findings []lintreport.Finding
	for _, kv := range lockHandoff(env) {
		if vs := got[kv[0]]; len(vs) != 1 || vs[0] != kv[1] {
			findings = append(findings, finding(step.Lines[0].Number, "identity root の plan の入口の step の env: に、%s: %s をちょうど1つ置いてください。昇格の plan は受付が決めた先行する apply を評価します", kv[0], kv[1]))
		}
	}
	return findings
}

// allowedNeeds は、資格情報を取る job の needs に置ける job の形を、違反の文のために並べます。
func allowedNeeds() string {
	parts := make([]string, 0, 3+len(applyGates))
	parts = append(parts, fmt.Sprintf("%s（%s）", detectionGate.label, detectionGate.check))
	for _, g := range applyGates {
		parts = append(parts, fmt.Sprintf("%s（%s）", g.label, g.check))
	}
	parts = append(parts, "workload root の apply の job に限り同じ env の identity root の apply の job（make ci-apply-<env>-identity）")
	parts = append(parts, fmt.Sprintf("drift の job に限り %s（%s）", targetGate.label, targetGate.check))
	parts = append(parts, fmt.Sprintf("deploy-gate-<env>.yaml の plan の job に限り%s（%s）", lockGate.label, lockGate.check))
	return strings.Join(parts, "・")
}

// checkGateJob は、needs の先の検査の job が skip も失敗の無視もできず、決めたターゲットだけを走らせることを検査します。
// allowed が空でなければ、検査の job は needs にちょうど allowed の job（資格情報を持たない drift の木の job）を置ける。
func checkGateJob(d workflow.Job, g gate, allowed []string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	generated := gateGenerated(d, g)
	// 依存先が skip すると検査の job も skip され、後続は走らないまま失敗も報告されない。drift の木の job の skip は、
	// drift の job の skip を経て、報告の job が失敗として読む（checkDriftWiring）。
	if _, at, ok := jobKey(d, "needs"); ok {
		got := slices.Sorted(slices.Values(needs(d)))
		if want := slices.Sorted(slices.Values(allowed)); len(want) == 0 || !slices.Equal(got, want) {
			findings = append(findings, finding(at, "%s %s に needs: を置かないでください（drift の job の検出の job に限り、drift の木の job だけを置けます）", g.label, d.ID))
		}
	}
	findings = append(findings, gateLineFindings(d, g, generated, finding)...)
	return append(findings, gateStepFindings(d, g, generated, finding)...)
}

// gateGenerated は、検査の job d のうち、検査の規則で見逃す行の番号の集合を返します。egress が生成した bullfrog の三つ組
// （harden.GeneratedLines。ADR-0702 決定20）と、正本と同じ go-modules の download の step（[gate] の inline）の行である。
func gateGenerated(d workflow.Job, g gate) map[int]bool {
	generated := maps.Clone(harden.GeneratedLines(d))
	if generated == nil {
		generated = map[int]bool{}
	}
	for n := range g.inline.StepLines(d) {
		generated[n] = true
	}
	return generated
}

// gateLineFindings は、検査の job d のコメントでない行のうち、generated のほかで skip・失敗の無視・別の場所や shell での
// 実行をさせるキー、MAKEFLAGS・MAKEFILES を渡す行と、[checkIndirect] の違反を返します。g.env を持つ検査は step の env: を
// 置ける（名前は [gateStepFindings] が見る）。
func gateLineFindings(d workflow.Job, g gate, generated map[int]bool, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, l := range d.Lines {
		if commentLine.MatchString(l.Text) {
			continue
		}
		if len(g.env) > 0 && stepEnv.MatchString(l.Text) {
			continue
		}
		if skipsOrHides.MatchString(l.Text) && !generated[l.Number] {
			findings = append(findings, finding(l.Number, "%s %s に if:・continue-on-error:・working-directory:・defaults:・env:・shell:・container:・services: を置かないでください。skip も失敗の無視も別の場所や別の shell での実行も、成功と同じく後続を止めません", g.label, d.ID))
		}
		if makeFlags.MatchString(l.Text) {
			findings = append(findings, finding(l.Number, "%s %s で MAKEFLAGS と MAKEFILES を渡さないでください。-n や -i は何も検査せずに成功します", g.label, d.ID))
		}
		findings = append(findings, checkIndirect(l, finding)...)
	}
	return findings
}

// gateStepFindings は、検査の job d の step のうち、g の inline の step のほかで、generated でない run: が g の検査でない
// 違反と、g.env を持つ検査なら step の env: の違反（[stepEnvFindings]）を返します。
func gateStepFindings(d workflow.Job, g gate, generated map[int]bool, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, step := range workflow.SplitSteps(d) {
		if g.inline.MatchStep(step) {
			continue
		}
		if runs, ok := stepRunLine(step); ok && !generated[runs.Number] && !g.marks.MatchString(runs.Text) {
			findings = append(findings, finding(runs.Number, "%s %s の run: は %s だけにしてください。ほかの run: は後続の step の PATH と環境を替えます", g.label, d.ID, g.check))
		}
		if len(g.env) > 0 {
			findings = append(findings, stepEnvFindings(step, g.env, finding)...)
		}
	}
	return findings
}

// checkApplyGate は、apply の job が g の検査の job を needs に持つことを検査します。
func checkApplyGate(job workflow.Job, jobs []workflow.Job, g gate, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	for _, n := range needs(job) {
		if slices.ContainsFunc(jobs, func(j workflow.Job) bool { return j.ID == n && !runsGate(j, detectionGate) && runsGate(j, g) }) {
			return nil
		}
	}
	return []lintreport.Finding{finding(job.Number, "apply の job の needs に、%s を走らせる job を同じ workflow の中に置いてください。Pull Request の検査は merge された木を見ません", g.check)}
}

// checkHidden は、入口の make を実行しないか、失敗を成功として報告させる形を検査します（plan の job は
// required check、apply の job は通知の起動条件である）。run: は字面からは中身を選べないので、置ける step を
// 閉じた集合に限る。各形を拒む理由は、その違反の文が持つ。
func checkHidden(job workflow.Job, cred workflow.Line, refusal string, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	findings := checkInherited(w.preamble, job.Lines, finding)
	findings = append(findings, forbiddenJobKeys(job, "資格情報を取る job に %s: を置かないでください", finding)...)
	// egress が生成した回復の step の run: は見逃す（harden.GeneratedLines。ADR-0702 決定20）。
	generated := harden.GeneratedLines(job)
	handoff := ""
	if refusal == refuseUntrusted {
		handoff = lockHandoffEnv(w)
	}
	for _, step := range workflow.SplitSteps(job) {
		findings = append(findings, checkStepEnv(step, handoff, finding)...)
		runs, ok := stepRunLine(step)
		if !ok || generated[runs.Number] {
			continue
		}
		findings = append(findings, hiddenStepFindings(job, step, runs, cred, refusal, finding)...)
	}
	return findings
}

// hiddenStepFindings は、資格情報を取る job の、run: の行 runs を持つ step が、資格情報より前の拒否の step・資格情報を取る
// step・CI の入口・plan と drift の job の make ci-assume-denied のどれでもないか、それを skip させるか別の shell や場所で
// 走らせる形の違反を返します。
func hiddenStepFindings(job workflow.Job, step workflow.Step, runs, cred workflow.Line, refusal string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	entry, credStep := ciEntry.MatchString(runs.Text), credentials.MatchString(runs.Text)
	// 拒否の確認は plan の role を取る plan と drift の job でだけ入口と同じに扱う。形と位置は checkDenied が見る。
	if deniedLine.MatchString(runs.Text) {
		if refusal != refuseUntrusted && (refusal != refuseOffDefault || !isDrift(job)) {
			findings = append(findings, finding(runs.Number, "make ci-assume-denied は plan と drift の job にだけ置いてください"))
		}
		entry = deniedRun.MatchString(runs.Text)
	}
	// 拒否の step と認めるのは、役割の id を持ち資格情報より前に在るものだけ。後ろの run: は資格情報を読める。
	refuses := hasStepID(step, refusal) && step.Number < cred.Number
	if !entry && !credStep && !refuses {
		findings = append(findings, finding(runs.Number, "資格情報を取る job の run: は、資格情報より前の拒否の step・make ci-aws-credentials・CI の入口・plan と drift の job の make ci-assume-denied だけにしてください。ほかの run: は後続の step の PATH と環境を替えるか、資格情報を読みます"))
	}
	return append(findings, hiddenStepKeyFindings(step, entry || credStep, finding)...)
}

// hiddenStepKeyFindings は、step の行のうち、入口か資格情報を取る step（entry）の if:・continue-on-error:・shell:・
// working-directory: と、それ以外の step の shell:・working-directory: の違反を返します。
func hiddenStepKeyFindings(step workflow.Step, entry bool, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, l := range step.Lines {
		switch {
		case entry && skipsOrRelocates(l.Text):
			findings = append(findings, finding(l.Number, "資格情報を取る step と CI の入口の step に if:・continue-on-error:・shell:・working-directory: を置かないでください。skip も失敗も成功として報告され、別の Makefile を走らせます"))
		case !entry && (stepShell.MatchString(l.Text) || stepWorkDir.MatchString(l.Text)):
			// 拒否の step の if: と continue-on-error: は checkRefusal が見る。
			findings = append(findings, finding(l.Number, "拒否の step に shell:・working-directory: を置かないでください。拒否を実行させずに通します"))
		}
	}
	return findings
}

// checkInherited は、workflow 全体（preamble）と job の行（lines）が、job の make を何も実行せずに成功させるか、make と
// 道具を差し替える形を検査します。資格情報を取る job と、検出の待ちを委ねられる呼び出し元の検出の job（[callerGateProblem]）
// は、この規則を同じく受ける。
func checkInherited(preamble, lines []workflow.Line, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	findings := makeOverrideFindings(append(slices.Clone(preamble), lines...),
		"MAKEFLAGS と MAKEFILES を渡さないでください。-n や -i、先に読む makefile は何も実行せずに成功させます",
		"PATH を替えないでください。make と terraform を別のものに差し替えます", finding)
	return append(findings, preambleDefaultsFindings(preamble, "資格情報を取る job か、その job が待つ検出の job を持つ workflow に defaults: と env: を置かないでください。run: の shell・場所・道具を替えます", finding)...)
}

// checkIndirect は、step の外から PATH と環境を替える書き込みと、別の場所の値を持ち込むアンカーを検査します。
func checkIndirect(l workflow.Line, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	if stepFiles.MatchString(l.Text) {
		findings = append(findings, finding(l.Number, "GITHUB_PATH と GITHUB_ENV に書かないでください。後続の step の PATH と環境を替えます"))
	}
	if yamlAlias.MatchString(l.Text) {
		findings = append(findings, finding(l.Number, "YAML のアンカーとエイリアスを使わないでください。持ち込んだ値を読めません"))
	}
	return findings
}

// checkStepEnv は、step の env: が stepEnvKeys の名前だけを、ブロック形式で持つことを検査します（[stepEnvFindings]）。
// handoff が空でなければ、その env の identity root の plan の入口の step に限り、lockHandoff の名前も認める。
func checkStepEnv(step workflow.Step, handoff string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	allowed := stepEnvKeys
	if handoff != "" && len(handoffEntries(step.Lines, handoff)) > 0 {
		allowed = slices.Clone(stepEnvKeys)
		for _, kv := range lockHandoff(handoff) {
			allowed = append(allowed, kv[0])
		}
	}
	return stepEnvFindings(step, allowed, finding)
}

// stepEnvFindings は、step の env: が allowed の名前だけを、ブロック形式で持つことを検査します。名前の桁は
// 最初の名前の行で決め、それより深い行はブロックスカラーの値の続きとしてだけ認める。
func stepEnvFindings(step workflow.Step, allowed []string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, e := range stepEnvLines(step) {
		switch {
		case e.kind == envFlow:
			findings = append(findings, finding(e.line.Number, "step の env: はブロック形式で書いてください。名前を読めません"))
		case e.kind == envUnreadable:
			findings = append(findings, finding(e.line.Number, "step の env: の名前を読めません。名前は同じ桁に、値の続きはブロックスカラー（| か >）で書いてください"))
		case e.kind == envEntry && !slices.Contains(allowed, e.key):
			findings = append(findings, finding(e.line.Number, "この step の env: に置けるのは %s だけです。ほかの名前は道具やシェルを替えます", strings.Join(allowed, "・")))
		}
	}
	return findings
}

type envKind int

const (
	envBlock      envKind = iota // ブロック形式の env: の行
	envFlow                      // 同じ行に値を持つ env: の行
	envEntry                     // 名前の桁の名前と値の行
	envUnreadable                // 名前の桁にない、または名前を読めない行
)

type envLine struct {
	line       workflow.Line
	kind       envKind
	key, value string
}

// stepEnvLines は、step の env: の行を順に返します。名前の桁は env: の後の最初の行の桁で決め、それより深い行は、
// 直前の名前の値がブロックスカラーのときだけ値の続きとして返さない。コメントと空の行は返さない。
func stepEnvLines(step workflow.Step) []envLine {
	var lines []envLine
	var scan envScan
	for _, l := range step.Lines {
		if commentLine.MatchString(l.Text) || strings.TrimSpace(l.Text) == "" {
			continue
		}
		if e, ok := scan.read(l); ok {
			lines = append(lines, e)
		}
	}
	return lines
}

// envScan は、step の行を順に読む間の、env: の中に居るか（in）、名前の桁（keyIndent。0 は未定）、直前の名前の値が
// ブロックスカラーか（inValue）。
type envScan struct {
	in        bool
	keyIndent int
	inValue   bool
}

// read は、コメントでも空でもない step の行 l を読み進め、l が [stepEnvLines] の返す行なら、その行と真を返します。
func (s *envScan) read(l workflow.Line) (envLine, bool) {
	if m := stepEnv.FindStringSubmatch(l.Text); m != nil {
		s.in, s.keyIndent, s.inValue = true, 0, false
		kind := envBlock
		if m[1] != "" && !strings.HasPrefix(m[1], "#") {
			kind = envFlow
		}
		return envLine{line: l, kind: kind}, true
	}
	indent := len(l.Text) - len(strings.TrimLeft(l.Text, " "))
	if !s.in || indent <= 8 {
		s.in = false
		return envLine{}, false
	}
	if s.keyIndent == 0 {
		s.keyIndent = indent
	}
	if indent > s.keyIndent && s.inValue {
		return envLine{}, false
	}
	m := stepEnvKey.FindStringSubmatch(l.Text)
	if indent != s.keyIndent || m == nil {
		return envLine{line: l, kind: envUnreadable}, true
	}
	s.inValue = blockScalar.MatchString(m[2])
	return envLine{line: l, kind: envEntry, key: m[1], value: m[2]}, true
}

func stepRunLine(step workflow.Step) (workflow.Line, bool) {
	for _, l := range step.Lines {
		if stepRun.MatchString(l.Text) {
			return l, true
		}
	}
	return workflow.Line{}, false
}

// checkRefusal は、id の step が資格情報の取得より前に在り、if: と continue-on-error: を持たないことを検査します。
// 拒否は skip ではなく失敗にします（ADR-0602 決定14）。
func checkRefusal(job workflow.Job, cred workflow.Line, id string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	refused := false
	for _, step := range workflow.SplitSteps(job) {
		if !hasStepID(step, id) {
			continue
		}
		// 資格情報を取る step 自身は、拒否の step と認めない。
		refused = step.Number < cred.Number && !slices.ContainsFunc(step.Lines, func(l workflow.Line) bool { return l.Number == cred.Number })
		for _, l := range step.Lines {
			if stepIf.MatchString(l.Text) || stepContinue.MatchString(l.Text) {
				findings = append(findings, finding(l.Number, "step %s に if: と continue-on-error: を置かないでください。拒否は skip ではなく失敗にします（ADR-0602 決定14）", id))
			}
		}
		if id == refuseStale || id == refuseOffDefault {
			findings = append(findings, checkStaleBody(step, id, refusalEvents(), finding)...)
		}
	}
	if !refused {
		findings = append(findings, finding(cred.Number, "資格情報を取る前に、id が %s の step を置いてください（ADR-0602 決定14）", id))
	}
	return findings
}

func offDefaultLines(events string) []*regexp.Regexp {
	head := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(`case "$GITHUB_EVENT_NAME" in `+events+`) ;; *) echo `) + echoText + regexp.QuoteMeta(`; exit 1 ;; esac`) + `$`)

	return append([]*regexp.Regexp{head}, offDefaultTail...)
}

// refusalEvents は、drift の種別が起動として許すイベントを、refuse-off-default の case の字面の並びで返します。
func refusalEvents() string {
	return strings.Join(kindOf[cientry.Drift].Events, " | ")
}

// checkStaleBody は、refuse-stale と refuse-off-default の step の run: が決まった並び（[staleLines]・[offDefaultLines]）
// だけから成り、REST API を呼ぶ道具を書かないことを検査します。並びの後には ACCOUNT_ID の有無の検査だけを置ける。
// REST の上限は PR の CI と分け合う。行を継ぐ文の間のコメントは文を切るので、コメントの行も並びの外として数える。
func checkStaleBody(step workflow.Step, id, events string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	seq, want := staleLines, "auth=$(printf ...)、test -n \"$auth\"、echo \"::add-mask::$auth\"、head=$(git -c ... ls-remote ... | awk ...) と、test \"$SHA\" = \"$head\" の並びで、ブランチの先頭を1つに決めて run の commit と比べてください"
	if id == refuseOffDefault {
		seq, want = offDefaultLines(events), "case \"$GITHUB_EVENT_NAME\" in "+events+") ;; ...、auth=$(printf ...)、test -n \"$auth\"、echo \"::add-mask::$auth\"、default=$(git -c ... ls-remote --symref ... | awk ...) と、test \"$REF\" = \"$default\" の並びで、起動とデフォルトブランチを確かめてください"
	}
	var findings []lintreport.Finding
	for _, l := range step.Lines {
		if !commentLine.MatchString(l.Text) && restCall.MatchString(l.Text) {
			findings = append(findings, finding(l.Number, "step %s に REST API を呼ぶ道具を書かないでください（gh・curl・wget・api.github.com・GITHUB_API_URL・github-script）。ブランチの先頭は git ls-remote で取ります", id))
		}
	}
	literal, body := runBody(step, id, finding)
	findings = append(findings, literal...)
	next, account := 0, false
	for _, l := range body {
		switch {
		case next < len(seq) && seq[next].MatchString(l.Text):
			next++
		case next == len(seq) && !account && accountRefusal.MatchString(l.Text):
			account = true
		default:
			findings = append(findings, finding(l.Number, "step %s の run: には、ブランチの先頭を取って比べる決まった並びの行のほかを書かないでください（ADR-0602 決定14）", id))
		}
	}
	if next < len(seq) {
		findings = append(findings, finding(step.Number, "step %s は、%s。失敗は || exit 1 か || { echo \"...\"; exit 1; } にします", id, want))
	}
	return findings
}

// checkTerraform は、job が terraform を entry の make でだけ走らせることを検査します。plan の入口は lock を
// 取らず（ADR-0604 決定8）、apply の入口は Policy を通った plan だけを apply する（同 決定11）ので、
// 役割の違う入口も認めません。
func checkTerraform(job workflow.Job, kind string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	entries := 0
	for _, l := range job.Lines {
		if commentLine.MatchString(l.Text) || nameLine.MatchString(l.Text) || installsTF.MatchString(l.Text) {
			continue
		}
		matched := isKindEntry(kind, l.Text)
		if matched {
			entries++
		}
		if runsTerraform.MatchString(l.Text) || (!matched && ciEntry.MatchString(l.Text)) {
			findings = append(findings, finding(l.Number, "%s の job は terraform を make ci-%s-* でだけ走らせてください", kind, kind))
		}
	}
	// plan の入口を2つ以上走らせる job は checkPlanEntries が見る。
	if entries == 0 || (entries > 1 && kind != cientry.Plan) {
		findings = append(findings, finding(job.Number, "%s の job は make ci-%s-* を1回だけ走らせてください（%d 回）", kind, kind, entries))
	}
	return findings
}

// checkSteps は、資格情報を持つ job の checkout が資格情報を残さないことと、資格情報を取った後に
// action を呼ばないことを検査します。step に切り出せなかった uses: は、job の行から別に数えて落とします。
func checkSteps(job workflow.Job, cred workflow.Line, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	total, seen := usesCount(job.Lines), 0
	for _, step := range workflow.SplitSteps(job) {
		seen += usesCount(step.Lines)
		findings = append(findings, stepUsesFindings(step, cred, finding)...)
	}
	if total > seen {
		findings = append(findings, finding(job.Number, "steps を読めません（uses: %d 件のうち %d 件）。step は steps: より2桁深い `- ` で書いてください", total, total-seen))
	}
	return findings
}

// usesCount は、lines のコメントでない行のうち、uses: を持つ行の数を返します。
func usesCount(lines []workflow.Line) int {
	n := 0
	for _, l := range lines {
		if !commentLine.MatchString(l.Text) && anyUses.MatchString(l.Text) {
			n++
		}
	}
	return n
}

// stepUsesFindings は、資格情報を持つ job の step の、読めない uses:、資格情報 cred の後で action を呼ぶ uses:、
// persist-credentials: false を持たない actions/checkout の違反を返します。
func stepUsesFindings(step workflow.Step, cred workflow.Line, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	checkout, persists := false, false
	for _, l := range step.Lines {
		if commentLine.MatchString(l.Text) {
			continue
		}
		if anyUses.MatchString(l.Text) && !stepUses.MatchString(l.Text) {
			// 引用符付きのキーやフロースタイルの step は、下の2つの検査が読めない。
			findings = append(findings, finding(l.Number, "uses: を読み取れません。`- uses: <action>` の形で書いてください"))
			continue
		}
		checkout = checkout || checkoutUses.MatchString(l.Text)
		persists = persists || noPersist.MatchString(l.Text)
		if l.Number > cred.Number && stepUses.MatchString(l.Text) {
			findings = append(findings, finding(l.Number, "資格情報を取った後の step で action を呼ばないでください。session が action へ届きます"))
		}
	}
	if checkout && !persists {
		findings = append(findings, finding(step.Number, "actions/checkout に persist-credentials: false を置いてください"))
	}
	return findings
}

func hasIDToken(values []string) bool {
	return slices.ContainsFunc(values, idToken.MatchString)
}

// permissionsBlock は、指定した桁の permissions: と、その値（1行の値か、1段深い行の並び）を返します。
func permissionsBlock(lines []workflow.Line, indent string) ([]string, int, bool) {
	for i, l := range lines {
		m := permissionsAt.FindStringSubmatch(l.Text)
		if m == nil || m[1] != indent {
			continue
		}
		if m[2] != "" {
			return []string{m[2]}, l.Number, true
		}
		var values []string
		for _, next := range lines[i+1:] {
			if strings.TrimSpace(next.Text) == "" || commentLine.MatchString(next.Text) {
				continue
			}
			if !strings.HasPrefix(next.Text, indent+"  ") {
				break
			}
			values = append(values, strings.TrimSpace(next.Text))
		}
		return values, l.Number, true
	}
	return nil, 0, false
}

// environment は、job の environment の名前と行を返します。式（`${{ }}`）は字面の名前ではないので空を返します。
func environment(job workflow.Job) (string, int) {
	for i, l := range job.Lines {
		m := envScalar.FindStringSubmatch(l.Text)
		if m == nil {
			continue
		}
		name, line := m[1], l.Number
		if name == "" {
			name, line = blockEnvName(job.Lines[i+1:], name, line)
		}
		name = strings.Trim(name, `"'`)
		if strings.Contains(name, "${{") {
			return "", line
		}
		return name, line
	}
	return "", job.Number
}

// blockEnvName は、job の environment: の mapping の行 lines（job の直下のキーより深い行が続く間）の、最後の name: の値と
// 行を返します。name: が無ければ name と line をそのまま返す。
func blockEnvName(lines []workflow.Line, name string, line int) (string, int) {
	for _, next := range lines {
		if !strings.HasPrefix(next.Text, jobChildIndent) {
			break
		}
		if n := envName.FindStringSubmatch(next.Text); n != nil {
			name, line = n[1], next.Number
		}
	}
	return name, line
}

// triggers は、workflow の on: の起動条件ごとの本文と、on: の行を返します。
func triggers(preamble []workflow.Line) (map[string][]workflow.Line, int) {
	for i, l := range preamble {
		m := onKey.FindStringSubmatch(l.Text)
		if m == nil {
			continue
		}
		if v := strings.Trim(m[1], "[] "); v != "" {
			out := map[string][]workflow.Line{}
			for _, k := range strings.Split(v, ",") {
				out[strings.Trim(strings.TrimSpace(k), `"'`)] = nil
			}
			return out, l.Number
		}
		return triggerBlock(preamble[i+1:]), l.Number
	}
	return map[string][]workflow.Line{}, 1
}

// triggerBlock は、on: の行に続く lines の、mapping の起動条件ごとの本文を返します。値を同じ行に書いた起動条件（フロー形式）は、
// その行を本文として残して検査に読ませる。
func triggerBlock(lines []workflow.Line) map[string][]workflow.Line {
	out := map[string][]workflow.Line{}
	current := ""
	for _, next := range blockLines(lines, "  ") {
		if k := triggerKey.FindStringSubmatch(next.Text); k != nil {
			current = k[1]
			out[current] = nil
			if k[2] != "" {
				out[current] = append(out[current], next)
			}
			continue
		}
		out[current] = append(out[current], next)
	}
	return out
}

// blockLines は、lines の先頭から、空でもコメントでもない行が indent で始まる間の、空でもコメントでもない行を返します。
func blockLines(lines []workflow.Line, indent string) []workflow.Line {
	var out []workflow.Line
	for _, next := range lines {
		if strings.TrimSpace(next.Text) == "" || commentLine.MatchString(next.Text) {
			continue
		}
		if !strings.HasPrefix(next.Text, indent) {
			break
		}
		out = append(out, next)
	}
	return out
}

func triggerNames(on map[string][]workflow.Line) []string {
	keys := make([]string, 0, len(on))
	for k := range on {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// needs は、job の needs: の名前を返します。1行の値、フローの並び、ブロックの並びを読みます。
func needs(job workflow.Job) []string {
	for i, l := range job.Lines {
		m := needsScalar.FindStringSubmatch(l.Text)
		if m == nil {
			continue
		}
		if v := strings.Trim(m[1], "[] "); v != "" {
			items := strings.Split(v, ",")
			out := make([]string, 0, len(items))
			for _, n := range items {
				out = append(out, strings.Trim(strings.TrimSpace(n), `"'`))
			}
			return out
		}
		return listItems(job.Lines[i+1:])
	}
	return nil
}

// listItems は、needs: の行に続く lines の、ブロックの並びの項目を返します。空の行とコメントの行は読み飛ばし、項目でない
// 行で終える。
func listItems(lines []workflow.Line) []string {
	var out []string
	for _, next := range lines {
		if strings.TrimSpace(next.Text) == "" || commentLine.MatchString(next.Text) {
			continue
		}
		item := listItem.FindStringSubmatch(next.Text)
		if item == nil {
			break
		}
		out = append(out, item[1])
	}
	return out
}

func hasStepID(step workflow.Step, id string) bool {
	for _, l := range step.Lines {
		if m := stepID.FindStringSubmatch(l.Text); m != nil && m[1] == id {
			return true
		}
	}
	return false
}

// cancelsNothing は、indent の桁の concurrency が cancel-in-progress: false を明示しているかを返します。
func cancelsNothing(lines []workflow.Line, indent string) bool {
	for i, l := range lines {
		if m := concurrencyAt.FindStringSubmatch(l.Text); m == nil || m[1] != indent {
			continue
		}
		if slices.ContainsFunc(blockLines(lines[i+1:], indent+"  "), func(next workflow.Line) bool {
			m := noCancel.FindStringSubmatch(next.Text)
			return m != nil && m[1] == indent+"  "
		}) {
			return true
		}
	}
	return false
}

// makeRun は、step の run: の値が `make`、`-k`（任意）、target の1つ、前後どちらかの RUNNER_MODE=host だけで成る行に当たる
// 正規表現を返します。-k は、検査のターゲットが前提に持つ段を、1つが落ちても残りまで走らせるためのもので、検査を省かせません。
func makeRun(target string) *regexp.Regexp {
	const mode = `(?:\s+RUNNER_MODE=host)?`
	return regexp.MustCompile(`^ {6}(?:- | {2})["']?run["']?[ \t]*:[ \t]*make(?:\s+-k)?` + mode + `\s+` + target + mode + `[ \t]*$`)
}

// escapesFailure は、job の if: が status の関数・論理和・否定のどれかを持ち、検出の失敗を越えて走りうるかを返します。
func escapesFailure(cond string) bool {
	return workflow.StatusFunc.MatchString(cond) || orNot.MatchString(cond)
}

// requiresSuccess は、if: の式が && で結んだ項の1つとして、そのまま needs.<id>.result == 'success' を持つかを返します。
// 括弧で包んだ比較は、別の比較に使われうるので認めません。
func requiresSuccess(cond, id string) bool {
	cond = strings.TrimSpace(strings.TrimLeft(cond, ">|-+ "))
	cond = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(cond, "${{"), "}}"))
	term := regexp.MustCompile(`^needs\.` + regexp.QuoteMeta(id) + `\.result\s*==\s*'success'$`)
	return slices.ContainsFunc(strings.Split(cond, "&&"), func(t string) bool { return term.MatchString(strings.TrimSpace(t)) })
}

// runsGate は、job が g の検査そのもの（自己テストではない方のターゲット）を走らせるかを返します。
func runsGate(job workflow.Job, g gate) bool {
	return slices.ContainsFunc(job.Lines, func(l workflow.Line) bool { return g.marks.MatchString(l.Text) })
}

// hasConcurrency は、indent の桁に concurrency: を持つかを返します。値を1行に書いた形も数えます。
func hasConcurrency(lines []workflow.Line, indent string) bool {
	return slices.ContainsFunc(lines, func(l workflow.Line) bool {
		m := concurrencyKy.FindStringSubmatch(l.Text)
		return m != nil && m[1] == indent
	})
}

// jobKey は、job の直下の key の値と行を返します。値が次の行へ続く形は、続く行を空白でつないで返します。
func jobKey(job workflow.Job, key string) (string, int, bool) {
	for i, l := range job.Lines {
		m := jobKeyAt.FindStringSubmatch(l.Text)
		if m == nil || m[1] != key {
			continue
		}
		parts := []string{m[2]}
		for _, next := range job.Lines[i+1:] {
			if !strings.HasPrefix(next.Text, jobChildIndent) {
				break
			}
			parts = append(parts, strings.TrimSpace(next.Text))
		}
		return strings.TrimSpace(strings.Join(parts, " ")), l.Number, true
	}
	return "", 0, false
}

// ifCondition は、job の if: の値を、行末のコメントを落とし、印 `# branch-set:` の付いた行では生成した項を true に
// 置き換えて返します（[workflow.WithoutGenerated]）。生成した項は branches.json が所有し、手書きの項だけを読む。
func ifCondition(job workflow.Job) (string, int, bool) {
	v, at, ok := jobKey(job, "if")
	if !ok {
		return "", 0, false
	}
	code, comment := workflow.StripComment(v)
	if m := workflow.SetMarker.FindStringSubmatch(comment); m != nil {
		code = workflow.WithoutGenerated(code, m[1])
	}
	return strings.TrimSpace(code), at, true
}

var (
	revertResults    = regexp.MustCompile(`([a-z0-9-]+)=\$\{\{ needs\.([a-z0-9-]+)\.result \}\}:\$\{\{ needs\.([a-z0-9-]+)\.outputs\.apply-outcome \}\}:\$\{\{ needs\.([a-z0-9-]+)\.outputs\.failure \}\}`)
	revertWorkflow   = regexp.MustCompile(`^\s+APPLY_REVERT_WORKFLOW:[ \t]*(\S+)[ \t]*(?:#.*)?$`)
	revertResultsKey = regexp.MustCompile(`^(\s+)APPLY_REVERT_RESULTS:`)
	jobIf            = regexp.MustCompile(`^ {4}if:(.*)$`)
	callerSecret     = regexp.MustCompile(`^ {6}([A-Za-z_][A-Za-z0-9_]*):[ \t]+\$\{\{ secrets\.([A-Za-z_][A-Za-z0-9_]*) \}\}[ \t]*$`)
	jobName          = regexp.MustCompile(`^ {4}name:`)
)

// checkRevertWiring は、make ci-apply-* を走らせる job を持つ workflow で、revert-plan と通知が、その
// workflow の apply の job のすべてを過不足なく名指していることを検査します（README.md の「apply の失敗の
// revert」）。apply の job を持つかを返す。
func checkRevertWiring(file, source string) (bool, []lintreport.Finding) {
	split := workflow.SplitJobs(source)
	byID := map[string]workflow.Job{}
	var apply []string
	for _, job := range split.Jobs {
		byID[job.ID] = job
		if hasLine(job, ciApply) {
			apply = append(apply, job.ID)
		}
	}
	if len(apply) == 0 {
		return false, nil
	}
	finding := func(line int, format string, args ...any) lintreport.Finding {
		return lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf(format, args...)}
	}
	var findings []lintreport.Finding
	slices.Sort(apply)

	rp, ok := byID["revert-plan"]
	if !ok {
		findings = append(findings, finding(1, "apply の job（%s）を持つ workflow に revert-plan の job がありません", strings.Join(apply, ", ")))
	} else {
		findings = append(findings, checkRevertPlan(rp, apply, filepath.Base(file), finding)...)
	}
	findings = append(findings, checkNotifyFailure(byID, apply, finding)...)
	for _, a := range apply {
		// apply-revert は最後に成功した run の job を表示名で引くので、表示名を id と同じにしておく。
		if slices.ContainsFunc(byID[a].Lines, func(l workflow.Line) bool { return jobName.MatchString(l.Text) }) {
			findings = append(findings, finding(byID[a].Number, "apply の job %s に name: があります（apply-revert は job を表示名で引く）", a))
		}
		if !slices.ContainsFunc(split.Jobs, func(j workflow.Job) bool { return notifiesSuccess(j, a) }) {
			findings = append(findings, finding(byID[a].Number, "%s の成功を通知する job（needs に置き、if: が needs.%s.result == 'success' を含む）がありません", a, a))
		}
	}
	return true, findings
}

// checkNotifyFailure は、id ごとの job（byID）に notify-failure の job が在り、その needs が apply の job のすべてを持つことを
// 検査します。
func checkNotifyFailure(byID map[string]workflow.Job, apply []string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	nf, ok := byID["notify-failure"]
	if !ok {
		return []lintreport.Finding{finding(1, "apply の job を持つ workflow に notify-failure の job がありません")}
	}
	var findings []lintreport.Finding
	for _, a := range apply {
		if !slices.Contains(needs(nf), a) {
			findings = append(findings, finding(nf.Number, "notify-failure の needs に %s がありません", a))
		}
	}
	return findings
}

func checkRevertPlan(rp workflow.Job, apply []string, base string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	got := slices.Clone(needs(rp))
	slices.Sort(got)
	if !slices.Equal(got, apply) {
		findings = append(findings, finding(rp.Number, "revert-plan の needs が apply の job（%s）と一致しません（%s）", strings.Join(apply, ", "), strings.Join(got, ", ")))
	}
	cond := lastJobIf(rp)
	for _, a := range apply {
		if !strings.Contains(cond, "needs."+a+".result == 'failure'") {
			findings = append(findings, finding(rp.Number, "revert-plan の if: に needs.%s.result == 'failure' がありません", a))
		}
	}
	passed, workflowName, f := revertResultsFindings(rp, finding)
	findings = append(findings, f...)
	slices.Sort(passed)
	if !slices.Equal(passed, apply) {
		findings = append(findings, finding(rp.Number, "APPLY_REVERT_RESULTS が渡す job（%s）が apply の job（%s）と一致しません", strings.Join(passed, ", "), strings.Join(apply, ", ")))
	}
	if workflowName != base {
		findings = append(findings, finding(rp.Number, "APPLY_REVERT_WORKFLOW が %q で、この workflow のファイル名 %q ではありません", workflowName, base))
	}
	return findings
}

// lastJobIf は、job の直下の if: の行のうち最後のものの、if: の後ろの字面を返します。無ければ空を返す。
func lastJobIf(job workflow.Job) string {
	cond := ""
	for _, l := range job.Lines {
		if m := jobIf.FindStringSubmatch(l.Text); m != nil {
			cond = m[1]
		}
	}
	return cond
}

// revertResultsFindings は、revert-plan の job rp の APPLY_REVERT_RESULTS が渡す job の id の並びと、最後の
// APPLY_REVERT_WORKFLOW の値と、APPLY_REVERT_RESULTS の項が別の job の結果を参照する違反を返します。
func revertResultsFindings(rp workflow.Job, finding func(int, string, ...any) lintreport.Finding) ([]string, string, []lintreport.Finding) {
	var findings []lintreport.Finding
	var passed []string
	workflowName := ""
	for i, l := range rp.Lines {
		if m := revertWorkflow.FindStringSubmatch(l.Text); m != nil {
			workflowName = strings.Trim(m[1], `"'`)
		}
		m := revertResultsKey.FindStringSubmatch(l.Text)
		if m == nil {
			continue
		}
		for _, r := range revertResults.FindAllStringSubmatch(continuedValue(rp.Lines[i:], m[1]), -1) {
			if r[1] != r[2] || r[1] != r[3] || r[1] != r[4] {
				findings = append(findings, finding(l.Number, "APPLY_REVERT_RESULTS の %s が、別の job の結果を参照しています", r[1]))
			}
			passed = append(passed, r[1])
		}
	}
	return passed, workflowName, findings
}

// continuedValue は、lines の最初の行と、それに続く、indent より深いか空白だけの行を、改行でつないで返します。
func continuedValue(lines []workflow.Line, indent string) string {
	value := []string{lines[0].Text}
	for _, next := range lines[1:] {
		if strings.TrimSpace(next.Text) != "" && !strings.HasPrefix(next.Text, indent+" ") {
			break
		}
		value = append(value, next.Text)
	}
	return strings.Join(value, "\n")
}

func notifiesSuccess(j workflow.Job, apply string) bool {
	if !slices.Contains(needs(j), apply) {
		return false
	}
	return slices.ContainsFunc(j.Lines, func(l workflow.Line) bool {
		m := jobIf.FindStringSubmatch(l.Text)
		return m != nil && strings.Contains(m[1], "needs."+apply+".result == 'success'")
	})
}

// checkRootCoverage は、rootsDir の下で *.tf を持つディレクトリが ADR-0604 決定5 の配置（<env>/ と <env>/identity/）
// にだけ在り、各 root に、Pull Request で起動する workflow の plan の job が1つ以上、apply の job と lock の解除の job と
// lock を残す job と drift の job がちょうど1つずつあることを検査します。数えるのは対象の job（assumesRole）
// だけである。見た root の数を返し、0件なら errNoTarget にする。
func checkRootCoverage(rootsDir string, sources map[string]string) (int, []lintreport.Finding, error) {
	walk := rootWalk{rootsDir: rootsDir}
	if err := filepath.WalkDir(rootsDir, walk.visit); err != nil {
		return 0, nil, xerrors.Wrapf(err, readFormat, rootsDir)
	}
	roots, findings := walk.roots, walk.findings
	if len(roots) == 0 && len(findings) == 0 {
		return 0, nil, xerrors.Wrapf(errNoTarget, "%s に root がありません", rootsDir)
	}
	files := slices.Sorted(maps.Keys(sources))
	for _, root := range roots {
		findings = append(findings, rootPathFindings(rootsDir, root, files, sources)...)
	}
	return len(roots), findings, nil
}

// rootWalk は、rootsDir の下を辿って見つけた root の名前の並びと、辿る途中の違反を集めます。
type rootWalk struct {
	rootsDir string
	roots    []string
	findings []lintreport.Finding
}

// visit は、filepath.WalkDir の1つのパスを受け、symlink なら違反を、*.tf を持つディレクトリなら root の名前か配置の外の
// 違反を足します。.terraform のディレクトリ（init が作る module と provider の写しで、root ではない）の下は辿らない。
func (w *rootWalk) visit(path string, d fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	if d.Type()&fs.ModeSymlink != 0 {
		w.findings = append(w.findings, lintreport.Finding{File: path, Line: 1, Message: "root を置くディレクトリの symlink は読みません"})
		return nil
	}
	if !d.IsDir() {
		return nil
	}
	if path != w.rootsDir && d.Name() == ".terraform" {
		return filepath.SkipDir
	}
	root, findings, err := rootOf(w.rootsDir, path)
	if err != nil {
		return err
	}
	if root != "" {
		w.roots = append(w.roots, root)
	}
	w.findings = append(w.findings, findings...)
	return nil
}

// rootOf は、rootsDir の下のディレクトリ path が *.tf を持てば、その root の名前（<env> は <env>-workload、<env>/identity は
// <env>-identity）を返します。ADR-0604 決定5 の配置の外なら空の名前とその違反を、*.tf を持たなければ空の名前だけを返す。
func rootOf(rootsDir, path string) (string, []lintreport.Finding, error) {
	tf, err := filepath.Glob(filepath.Join(path, "*.tf"))
	if err != nil || len(tf) == 0 {
		return "", nil, err
	}
	rel, err := filepath.Rel(rootsDir, path)
	if err != nil {
		return "", nil, err
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	switch {
	case len(parts) == 1 && parts[0] != ".":
		return parts[0] + workloadSuffix, nil, nil
	case len(parts) == 2 && parts[1] == "identity":
		return parts[0] + identitySuffix, nil, nil
	}
	return "", []lintreport.Finding{{File: path, Line: 1,
		Message: fmt.Sprintf("root %s が ADR-0604 決定5 の配置（<env>/ と <env>/identity/）の外にあります", filepath.ToSlash(rel))}}, nil
}

// rootPathFindings は、root に、Pull Request で起動する workflow の plan の job が1つ以上、apply・lock の解除・lock を残す・
// drift の job がちょうど1つずつ、state の取り込み直しの job が多くとも1つ無ければ、その違反を返します。
func rootPathFindings(rootsDir, root string, files []string, sources map[string]string) []lintreport.Finding {
	var findings []lintreport.Finding
	count := func(kind string, pullRequestOnly bool) int {
		return countRootJobs(root, kind, pullRequestOnly, files, sources)
	}
	if count(cientry.Plan, true) == 0 {
		findings = append(findings, lintreport.Finding{File: rootsDir, Line: 1, Message: fmt.Sprintf("root %s を Pull Request で plan する job がありません", root)})
	}
	if n := count(cientry.Apply, false); n != 1 {
		findings = append(findings, lintreport.Finding{File: rootsDir, Line: 1, Message: fmt.Sprintf("root %s を apply する job が %d 件です（1件を期待）", root, n)})
	}
	if n := count(cientry.Unlock, false); n != 1 {
		findings = append(findings, lintreport.Finding{File: rootsDir, Line: 1, Message: fmt.Sprintf("root %s の lock を外す job が %d 件です（1件を期待）", root, n)})
	}
	if n := count(cientry.Hold, false); n != 1 {
		findings = append(findings, lintreport.Finding{File: rootsDir, Line: 1, Message: fmt.Sprintf("root %s の lock を残す job が %d 件です（1件を期待）", root, n)})
	}
	if n := count(cientry.Reimport, false); n > 1 {
		findings = append(findings, lintreport.Finding{File: rootsDir, Line: 1, Message: fmt.Sprintf("root %s の state の取り込み直しの job が %d 件です（多くとも1件。ADR-0602 決定13）", root, n)})
	}
	if n := count(cientry.Drift, false); n != 1 {
		findings = append(findings, lintreport.Finding{File: rootsDir, Line: 1, Message: fmt.Sprintf("root %s の drift を検出する job が %d 件です（1件を期待。ADR-0601 決定12）", root, n)})
	}
	return findings
}

// countRootJobs は、files の workflow（中身は sources）の対象の job（assumesRole）のうち、root の kind の入口を走らせる
// job の数を返します。pullRequestOnly なら、pull_request で起動する workflow の job だけを数える。
func countRootJobs(root, kind string, pullRequestOnly bool, files []string, sources map[string]string) int {
	re := cientry.MustPattern(`\bmake\b.*\bci-`, `-`+regexp.QuoteMeta(root)+`(?:\s|$)`, kindOf[kind])
	n := 0
	for _, f := range files {
		split := workflow.SplitJobs(sources[f])
		if pullRequestOnly {
			if on, _ := triggers(split.Preamble); !slices.Contains(triggerNames(on), "pull_request") {
				continue
			}
		}
		for _, job := range split.Jobs {
			if assumesRole(job) && hasLine(job, re) {
				n++
			}
		}
	}
	return n
}

var (
	checkoutRef = regexp.MustCompile(`^ {10}ref:[ \t]*["']?\$\{\{[ \t]*needs\.([a-z0-9-]+)\.outputs\.sha[ \t]*\}\}["']?[ \t]*(?:#.*)?$`)
	notifyUses  = regexp.MustCompile(`^ {4}uses:[ \t]*["']?\./\.github/workflows/notify\.ya?ml["']?[ \t]*(?:#.*)?$`)
	upsertUses  = regexp.MustCompile(`^ {6}(?:- | {2})uses:[ \t]*["']?\./\.github/actions/upsert-report-issue["']?[ \t]*(?:#.*)?$`)
)

const (
	driftReportJob = "report"
	driftReportIf  = "!cancelled()"
	// driftFailureIf は、報告の job が成功しなかったとき（skip・取り消しを含む）か、報告が失敗の通知を決めたときに
	// 送る形。drift の job の skip と空の result は、報告の job が失敗として読む。
	driftFailureIf = "always() && (needs.report.result != 'success' || needs.report.outputs.notify == 'failure')"
	driftNotifyIf  = "needs.report.result == 'success' && needs.report.outputs.notify == 'drift'"
	driftMarkJob   = "mark-report"
	// driftMarkIf は、drift の通知が届いた後にだけ issue の印を書く形。届かなければ印は前回のまま残り、次の回も通知する。
	driftMarkIf = "needs.report.result == 'success' && needs.notify-drift.result == 'success' && needs.report.outputs.mark-state != ''"
)

// checkDrift は、drift の job を検査します（ADR-0601 決定12）。起動は schedule と入力の無い workflow_dispatch だけで、
// 資格情報の前に refuse-off-default の step を置き、plan の job と同じく拒否の確認を持ち、terraform を make ci-drift-* で
// だけ走らせる。job の名前・待つ job・checkout する commit・if: は、報告の job が入口から job を引けて、検出と plan が
// 同じ commit を見る形に限る。
func checkDrift(job workflow.Job, cred workflow.Line, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	if keys := triggerNames(w.on); !eventsAllowed(keys, kindOf[cientry.Drift]) {
		findings = append(findings, finding(w.onLine, "drift の job を持つ workflow の起動は schedule と workflow_dispatch だけにしてください。Pull Request や push で起動すると、デプロイブランチの外の木の差を drift と読みます（%s）", strings.Join(keys, ", ")))
	}
	findings = append(findings, checkTriggerForm(w, "drift", finding)...)
	findings = append(findings, checkDaily(w, kindOf[cientry.Drift], "drift", finding)...)
	findings = append(findings, checkNoCancel(job, w, "drift", finding)...)
	if !isLiteral(effectiveGroup(job, w.preamble)) {
		findings = append(findings, finding(job.Number, "drift の job の concurrency の group を字面で書いてください。apply・lock の解除・lock を残す job の group と違うことを確かめられません"))
	}
	findings = append(findings, checkRefusal(job, cred, refuseOffDefault, finding)...)
	findings = append(findings, checkRefusalContent(job, refuseOffDefault, finding)...)
	findings = append(findings, checkDenied(job, cred, cientry.Drift, finding)...)
	findings = append(findings, checkTerraform(job, cientry.Drift, finding)...)
	entries := kindEntries(job, cientry.Drift)
	if len(entries) != 1 {
		return findings
	}
	envRoot := ciDrift.FindStringSubmatch(entries[0].Text)[1]
	env, _, ok := cientry.SplitEnvRoot(envRoot)
	if !ok {
		return findings
	}
	if job.ID != "drift-"+envRoot {
		findings = append(findings, finding(job.Number, "drift の job の id を drift-%s にしてください。報告の job が ci.mk の入口から job を引きます", envRoot))
	}
	return append(findings, checkDriftTree(job, env, envRoot, w.jobs, finding)...)
}

// checkDriftTree は、drift の job が env の drift の木の job `drift-target-<env>` と検出の job `drift-infra-code-gate-<env>` を
// needs に持ち、if: が両方の成功と昇格の済みを含み、drift の job と検出の job が drift の木の job の commit を checkout する
// ことを検査します。検出と plan が別の commit を見ると、検出を経ていない木を資格情報で動かす（ADR-0601 決定9）。
func checkDriftTree(job workflow.Job, env, envRoot string, jobs []workflow.Job, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	target, gateID := "drift-target-"+env, "drift-infra-code-gate-"+env
	byID := func(id string) (workflow.Job, bool) {
		i := slices.IndexFunc(jobs, func(j workflow.Job) bool { return j.ID == id })
		if i < 0 {
			return workflow.Job{}, false
		}
		return jobs[i], true
	}
	got := slices.Sorted(slices.Values(needs(job)))
	if want := []string{gateID, target}; !slices.Equal(got, want) {
		findings = append(findings, finding(job.Number, "drift の job の needs は %s と %s だけにしてください（%s）", target, gateID, strings.Join(got, ", ")))
	}
	t, ok := byID(target)
	if !ok || !runsGate(t, targetGate) {
		return append(findings, finding(job.Number, "同じ workflow に、make ci-target-drift CI_ENV=%s を走らせる job %s を置いてください", env, target))
	}
	findings = append(findings, targetEnvFindings(t, env, finding)...)
	g, ok := byID(gateID)
	switch {
	case !ok || !runsGate(g, detectionGate):
		findings = append(findings, finding(job.Number, "同じ workflow に、make infra-code-gate を走らせる検出の job %s を置いてください", gateID))
	case !slices.Equal(needs(g), []string{target}):
		findings = append(findings, finding(g.Number, "検出の job %s の needs を %s だけにしてください。drift の job と同じ commit を checkout します", gateID, target))
	default:
		findings = append(findings, checkCheckoutRef(g, target, finding)...)
	}
	findings = append(findings, checkCheckoutRef(job, target, finding)...)
	return append(findings, driftIfFindings(job, target, gateID, envRoot, finding)...)
}

// targetEnvFindings は、drift の木の job t の make ci-target-drift の CI_ENV が、drift の job の env と違う行ごとの違反を
// 返します。
func targetEnvFindings(t workflow.Job, env string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, l := range t.Lines {
		if m := targetRun.FindStringSubmatch(l.Text); m != nil && m[1] != env {
			findings = append(findings, finding(l.Number, "job %s の CI_ENV=%s が、drift の job の env %s と違います", t.ID, m[1], env))
		}
	}
	return findings
}

// driftIfFindings は、drift の job の if: が、木の job target の root envRoot の昇格の済みと、target と検出の job gateID の
// 成功を含み、status の関数・論理和・否定を持たないことを検査します。if: が無ければ、job の行の違反にする。
func driftIfFindings(job workflow.Job, target, gateID, envRoot string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	cond, at, ok := jobKey(job, "if")
	if !ok {
		cond, at = "", job.Number
	}
	// 昇格は root の単位で見る。env の一部の root だけが昇格した木では、ほかの root に drift の入口が無い。
	output := "promoted-" + envRoot
	promoted := regexp.MustCompile(`^needs\.` + regexp.QuoteMeta(target) + `\.outputs\.` + regexp.QuoteMeta(output) + `\s*==\s*'true'$`)
	if !slices.ContainsFunc(strings.Split(ifExpression(cond), "&&"), func(term string) bool { return promoted.MatchString(strings.TrimSpace(term)) }) {
		findings = append(findings, finding(at, "drift の job の if: に needs.%s.outputs.%s == 'true' を含めてください。昇格の前の木には drift の入口がありません", target, output))
	}
	if escapesFailure(cond) {
		findings = append(findings, finding(at, "drift の job の if: に status の関数・|| ・! を置かないでください。検出と木の解決の失敗を越えて走ります"))
	}
	for _, id := range []string{target, gateID} {
		if !requiresSuccess(cond, id) {
			findings = append(findings, finding(at, "drift の job の if: に needs.%s.result == 'success' を含めてください", id))
		}
	}
	return findings
}

// checkCheckoutRef は、job の actions/checkout がすべて ref: ${{ needs.<target>.outputs.sha }} を持ち、1つ以上あることを検査します。
func checkCheckoutRef(job workflow.Job, target string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	seen := 0
	for _, step := range workflow.SplitSteps(job) {
		if !slices.ContainsFunc(step.Lines, func(l workflow.Line) bool { return checkoutUses.MatchString(l.Text) }) {
			continue
		}
		seen++
		if !slices.ContainsFunc(step.Lines, func(l workflow.Line) bool {
			m := checkoutRef.FindStringSubmatch(l.Text)
			return m != nil && m[1] == target
		}) {
			findings = append(findings, finding(step.Number, "job %s の actions/checkout に ref: ${{ needs.%s.outputs.sha }} を置いてください。デプロイブランチの先頭の commit を見ます", job.ID, target))
		}
	}
	if seen == 0 {
		findings = append(findings, finding(job.Number, "job %s に、ref: ${{ needs.%s.outputs.sha }} の actions/checkout を置いてください", job.ID, target))
	}
	return findings
}

// checkDriftIsolation は、drift の job の concurrency の group が、apply・lock の解除・lock を残す job の group と字面で
// 違うことを検査します。同じ group では、待っている drift の run と apply の run が互いを取り消しうる。
func checkDriftIsolation(records []groupRecord) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, d := range records {
		if d.kind != cientry.Drift || !isLiteral(d.group) {
			continue
		}
		for _, o := range records {
			if o.kind != cientry.Drift && o.group == d.group {
				findings = append(findings, lintreport.Finding{File: d.file, Line: d.job.Number,
					Message: fmt.Sprintf("job %s: concurrency の group %q が、job %s（%s）の group と同じです。待っている drift と %s の run が互いを取り消しうる", d.job.ID, d.group, o.job.ID, o.file, o.kind)})
			}
		}
	}
	return findings
}

// checkDriftWiring は、drift の job を持つ workflow が、結果を issue と通知に残す job を持つことを検査します
// （ADR-0601 の検証方法）。報告の job は drift の job が落ちても走り、drift の job の skip と空の result を失敗と読む。
// 失敗の通知は報告の job が成功しなかったときにも送る。drift の job を持つかを返す。
func checkDriftWiring(file, source string) (bool, []lintreport.Finding) {
	split := workflow.SplitJobs(source)
	byID := map[string]workflow.Job{}
	var drift []string
	for _, job := range split.Jobs {
		byID[job.ID] = job
		if isDrift(job) {
			drift = append(drift, job.ID)
		}
	}
	if len(drift) == 0 {
		return false, nil
	}
	finding := func(line int, format string, args ...any) lintreport.Finding {
		return lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf(format, args...)}
	}
	var findings []lintreport.Finding
	wantNeeds := []string{}
	for _, id := range drift {
		wantNeeds = append(wantNeeds, id)
		wantNeeds = append(wantNeeds, needs(byID[id])...)
	}
	slices.Sort(wantNeeds)
	wantNeeds = slices.Compact(wantNeeds)
	report, ok := byID[driftReportJob]
	if !ok {
		findings = append(findings, finding(1, "drift の job（%s）を持つ workflow に report の job がありません。結果を issue に残せません", strings.Join(drift, ", ")))
	} else {
		findings = append(findings, checkDriftReport(report, wantNeeds, finding)...)
	}
	for _, n := range []struct{ id, cond string }{{"notify-failure", driftFailureIf}, {"notify-drift", driftNotifyIf}} {
		findings = append(findings, checkDriftNotify(byID, n.id, n.cond, finding)...)
	}
	if m, ok := byID[driftMarkJob]; !ok {
		findings = append(findings, finding(1, "drift の job を持つ workflow に %s の job がありません。drift の通知の後に issue の印を書けません", driftMarkJob))
	} else {
		findings = append(findings, checkDriftMark(m, finding)...)
	}
	return true, findings
}

// checkDriftNotify は、id ごとの job（byID）に通知の job id が在り、needs に report を持ち、if: が ${{ cond }} だけで、
// notify.yaml で通知することを検査します。
func checkDriftNotify(byID map[string]workflow.Job, id, cond string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	j, ok := byID[id]
	if !ok {
		return []lintreport.Finding{finding(1, "drift の job を持つ workflow に %s の job がありません", id)}
	}
	var findings []lintreport.Finding
	if !slices.Contains(needs(j), driftReportJob) {
		findings = append(findings, finding(j.Number, "%s の needs に report がありません", id))
	}
	if got, at, ok := jobKey(j, "if"); !ok || ifExpression(got) != cond {
		if !ok {
			at = j.Number
		}
		findings = append(findings, finding(at, "%s の if: は ${{ %s }} だけにしてください", id, cond))
	}
	if !slices.ContainsFunc(j.Lines, func(l workflow.Line) bool { return notifyUses.MatchString(l.Text) }) {
		findings = append(findings, finding(j.Number, "%s は uses: ./.github/workflows/notify.yaml で通知してください", id))
	}
	return findings
}

// checkDriftMark は、issue の drift の集合の印を書く job が、報告の job と drift の通知を待ち、通知が届いたときにだけ走り、
// 資格情報を持たず、upsert-report-issue で書くことを検査します。通知の前に印を書くと、届かなかった通知が次の回に送られない。
func checkDriftMark(m workflow.Job, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, n := range []string{driftReportJob, "notify-drift"} {
		if !slices.Contains(needs(m), n) {
			findings = append(findings, finding(m.Number, "%s の needs に %s がありません", driftMarkJob, n))
		}
	}
	if cond, at, ok := jobKey(m, "if"); !ok || ifExpression(cond) != driftMarkIf {
		if !ok {
			at = m.Number
		}
		findings = append(findings, finding(at, "%s の if: は ${{ %s }} だけにしてください", driftMarkJob, driftMarkIf))
	}
	if assumesRole(m) {
		findings = append(findings, finding(m.Number, "%s に id-token: write を置かないでください", driftMarkJob))
	}
	if !slices.ContainsFunc(m.Lines, func(l workflow.Line) bool { return upsertUses.MatchString(l.Text) }) {
		findings = append(findings, finding(m.Number, "%s は uses: ./.github/actions/upsert-report-issue で issue を書いてください", driftMarkJob))
	}
	return findings
}

// checkDriftReport は、報告の job が drift の job とその needs をすべて待ち、それらが落ちても走り、資格情報を持たず、
// make ci-report-drift をちょうど1回走らせることを検査します。
func checkDriftReport(report workflow.Job, wantNeeds []string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	got := needs(report)
	for _, n := range wantNeeds {
		if !slices.Contains(got, n) {
			findings = append(findings, finding(report.Number, "report の needs に %s がありません", n))
		}
	}
	if cond, at, ok := jobKey(report, "if"); !ok || ifExpression(cond) != driftReportIf {
		if !ok {
			at = report.Number
		}
		findings = append(findings, finding(at, "report の if: は ${{ %s }} だけにしてください。drift と未確定では drift の job が落ちるので、成功を待つ形では報告が走りません", driftReportIf))
	}
	if assumesRole(report) {
		findings = append(findings, finding(report.Number, "report に id-token: write を置かないでください。報告は資格情報を要りません"))
	}
	runs := 0
	for _, l := range report.Lines {
		if !commentLine.MatchString(l.Text) && reportRun.MatchString(l.Text) {
			runs++
		}
	}
	if runs != 1 {
		findings = append(findings, finding(report.Number, "report は make ci-report-drift を1回だけ走らせてください（%d 回）", runs))
	}
	return findings
}

// staticSet は、TFLint と HCL の Conftest の検査を束ねた組の入口（make のターゲットと lib/checkset の組の名前）。
const staticSet = "tf-static-check"

// withCheckSet は、gates のうち、組の一覧 targets が検査（check の make のターゲット）を含むものに、組の入口 set の行も
// 数える marks を持たせた写しを返します。一覧に無い検査の gate は、入口の行を数えません。
func withCheckSet(gates []gate, set string, targets []string) []gate {
	out := make([]gate, len(gates))
	for i, g := range gates {
		out[i] = g
		if slices.Contains(targets, strings.TrimPrefix(g.check, "make ")) {
			out[i].marks = regexp.MustCompile(g.marks.String() + `|` + makeRun(regexp.QuoteMeta(set)).String())
		}
	}

	return out
}
