// Package agentrules は、AI エージェントに走らせない・確かめてから走らせる操作の宣言を1つに持ち、そこから
// Claude Code の設定（.claude/settings.json）と Codex CLI の rules（.codex/rules/*.rules）と hook（.codex/hooks.json）を
// 生成する。
//
// 宣言は歯止めであって境界ではない。資格情報を持たせないことに代わるものではない。
package agentrules

import (
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrTable は、宣言の表が生成できない形であること。
var ErrTable = xerrors.New("宣言の表が不正です")

// Verdict は、1つの操作への判定。
type Verdict string

const (
	// None は、当たる規則が無いこと。
	None Verdict = "none"
	// Allow は、Claude の静的な allow。
	Allow Verdict = "allow"
	// Ask は、Claude で確かめてから走らせること。
	Ask Verdict = "ask"
	// Deny は、Claude で走らせないこと。
	Deny Verdict = "deny"
	// Forbidden は、Codex で走らせないこと。
	Forbidden Verdict = "forbidden"
)

// rank は、Claude の判定の強さを返します。知らない判定は -1。
func rank(v Verdict) int {
	switch v {
	case None:
		return 0
	case Allow:
		return 1
	case Ask:
		return 2
	case Deny:
		return 3
	default:
		return -1
	}
}

// Stronger は、a と b のうち強い方（deny ＞ ask ＞ allow ＞ none）を返します。
func Stronger(a, b Verdict) Verdict {
	if rank(b) > rank(a) {
		return b
	}

	return a
}

// Op は、宣言の1行。1つの操作の字句の形と、Codex と Claude それぞれの判定を持つ。
//
// Codex の rule は Pattern を先頭からの字句の一致として出す。Claude の guard は、道具の global option を除いた argv が
// Pattern に先頭から当たり、Match が無いか当たるときに Claude の判定を出す。Claude の静的な規則は Static と
// StaticFromPattern が明示するものだけで、その綴りに当たる起動がすべてその判定になるものに限る。
type Op struct {
	// ID は一意の名前。診断・README・fixture の鍵。
	ID string
	// Pattern は、argv の先頭からの字句の選択肢の列（Codex の prefix_rule の pattern と同じ形）。先頭は道具の名前。
	Pattern [][]string
	// Match は、Pattern の後ろに課す条件。nil なら Pattern だけで当てる。
	Match Matcher
	// Codex は Forbidden か None（空も None）。
	Codex Verdict
	// CodexFile は、Codex の rule を書く生成物の path。Codex が Forbidden の行だけが持つ。
	CodexFile string
	// CodexMatch は、Codex が rules の読み込みで当たることを確かめる例（無ければ出さない）。
	CodexMatch [][]string
	// Claude は Deny・Ask・Allow か None（空も None）。
	Claude Verdict
	// Unknown は、Pattern か Match に要る語が字面で決まらないときの Claude の判定（Ask か Deny）。Claude が Deny か
	// Ask の行は必ず持つ。
	Unknown Verdict
	// StaticFromPattern は、Pattern の字句の組み合わせごとに、Claude の静的な規則の対（`Bash(X)` と `Bash(X *)`）を出すか。
	StaticFromPattern bool
	// Static は、Claude の静的な規則の中身（`Bash(...)` の括弧の中）。`{deploy}` はデプロイブランチの名前ごとに、
	// `{line}` は線の接頭辞ごとに展開する。
	Static []string
	// Reason は、判定の理由。Codex の rule の justification と、guard の診断に使う。
	Reason string
	// Basis は、判定の根拠（guard の診断に添える）。
	Basis string
}

// codexHeaders は、表から生成する Codex の rules のファイルと、その先頭に置く注記。ファイルの順は生成の順である。
var codexHeaders = []struct {
	path   string
	header []string
}{
	{path: ".codex/rules/git.rules", header: []string{
		"Codex が走らせてよい Git の操作の境界。正本は AGENTS.md の *Git 規約* と *トリップワイヤ* 7 であり、",
		"ここはそれを Codex の実行時に止める側である。",
	}},
	{path: ".codex/rules/github.rules", header: []string{
		"GitHub への書き込みの境界。PR の作成と更新、issue への記録までは開発の流れの中で行い、",
		"merge・設定・秘密・workflow の起動・削除は人が行う。",
	}},
	{path: ".codex/rules/local-safety.rules", header: []string{
		"作業ツリーの外と実環境へ及ぶ操作の境界。実環境への apply は AGENTS.md の *トリップワイヤ* 8 に当たる。",
		"make の入口は make-targets.rules（生成物）が持つ。",
	}},
	{path: ".codex/rules/rtk.rules", header: []string{
		"Codex は rtk を走らせない。rtk は引数を実体のコマンドへ渡すサブコマンド（`rtk git push`・`rtk bypass` など）を",
		"多く持ち、ほかの rules の先頭の字句の一致を外す。rules は禁止が許可に勝つので、許す形だけを残すことはできない。",
	}},
}

const (
	gitRules   = ".codex/rules/git.rules"
	ghRules    = ".codex/rules/github.rules"
	localRules = ".codex/rules/local-safety.rules"
	rtkRules   = ".codex/rules/rtk.rules"
)

// 表の行が繰り返し使う字句と根拠。
const (
	flagForce        = "--force"
	flagDelete       = "--delete"
	basisGitRules    = "AGENTS.md Git 規約"
	basisNoApplyRule = "AGENTS.md トリップワイヤ 8"
	basisOwnerOp     = "所有者が行う操作"
	basisRTKPromise  = "P4 の rtk の約束"
)

// ops は、make の外の操作の宣言。make の target は MakeVerdicts が make の宣言から導く。
var ops = []Op{
	{
		ID: "git.push.codex", Pattern: [][]string{{"git"}, {"push"}, {flagForce, "--force-with-lease", "--force-if-includes", "-f", flagDelete, "-d", "--mirror"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "履歴の書き換えと remote の ref の削除をしない（AGENTS.md Git 規約）",
	},
	{
		ID: "git.destructive.codex", Pattern: [][]string{{"git"}, {"rebase", "filter-branch", "filter-repo", "reset", "clean", "gc", "prune", "update-ref", "restore", "checkout"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "履歴や作業ツリーを失わせる操作をしない。ブランチの切り替えは git switch を使う",
	},
	{
		ID: "git.pull.rebase.codex", Pattern: [][]string{{"git"}, {"pull"}, {"--rebase", "-r", "--rebase=true", "--rebase=merges", "--rebase=interactive"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "rebase をしない。取り込みは merge で行う（AGENTS.md Git 規約）",
	},
	{
		ID: "git.amend.codex", Pattern: [][]string{{"git"}, {"commit"}, {"--amend"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "amend をしない。修正は新しい commit として積む（AGENTS.md Git 規約）",
	},
	{
		ID: "git.branch.codex", Pattern: [][]string{{"git"}, {"branch"}, {"-d", "-D", flagDelete, "-f", flagForce}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "ブランチを消さない",
	},
	{
		ID: "git.tag.codex", Pattern: [][]string{{"git"}, {"tag"}, {"-d", flagDelete, "-f", flagForce}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "タグを消さない・付け替えない。リリースのタグは make tag-version を所有者が打つ",
	},
	{
		ID: "git.stash.codex", Pattern: [][]string{{"git"}, {"stash"}, {"clear", "drop", "pop"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "stash は全 worktree で共有される。他の作業者の stash を失わせない",
	},
	{
		ID: "git.worktree.codex", Pattern: [][]string{{"git"}, {"worktree"}, {"remove"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "worktree には他の作業の未追跡の記録（tmp/）が残っていることがある",
	},
	{
		ID: "git.global.codex", Pattern: [][]string{{"git"}, {"-C", "-c", "--git-dir", "--work-tree"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "先頭の global option は後ろの rules の一致を外す。作業ディレクトリへ移ってから git を走らせる",
	},
	{
		ID: "git.rm.codex", Pattern: [][]string{{"git"}, {"rm"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "削除をしない。消すべきものがあれば理由を添えて報告する",
	},
	{
		ID: "gh.pr.merge.codex", Pattern: [][]string{{"gh"}, {"pr"}, {"merge"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "merge はデプロイブランチやリリース線への適用と同義である（AGENTS.md Git 規約）。人が行う",
	},
	{
		ID: "gh.global.codex", Pattern: [][]string{{"gh"}, {"-R", "--repo"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "先頭の global option は後ろの rules の一致を外す。対象のリポジトリの作業ツリーで gh を走らせる",
	},
	{
		ID: "gh.api.codex", Pattern: [][]string{{"gh"}, {"api"}, {"-X", "--method", "-f", "-F", "--field", "--raw-field", "--input"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "gh api での書き込みをしない",
	},
	{
		ID: "gh.auth.codex", Pattern: [][]string{{"gh"}, {"auth"}, {"login", "logout", "refresh", "setup-git", "switch", "token"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "資格情報を取り出さず、変えない。gh auth status で状態を確かめるだけにする",
	},
	{
		ID: "gh.settings.codex", Pattern: [][]string{{"gh"}, {"config", "extension", "secret", "variable", "ruleset", "ssh-key", "gpg-key", "cache"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "gh の設定、リポジトリの設定と秘密に触れない",
	},
	{
		ID: "gh.workflow", Pattern: [][]string{{"gh"}, {"workflow"}, {"run", "enable", "disable"}},
		Codex: Forbidden, CodexFile: ghRules,
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "workflow_dispatch の起動と workflow の有効・無効は人が行う",
		Basis:  basisGitRules,
	},
	{
		ID: "gh.run.codex", Pattern: [][]string{{"gh"}, {"run"}, {"rerun", "cancel", "delete"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "CI の実行は人が操作する",
	},
	{
		ID: "gh.edit.codex", Pattern: [][]string{{"gh"}, {"repo", "release", "label", "issue", "project", "gist"}, {"delete", "archive", "rename", "transfer", "edit", "lock"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "削除と、リポジトリ・リリース・既存の記録の書き換えをしない",
	},
	{
		ID: "gh.pr.lock.codex", Pattern: [][]string{{"gh"}, {"pr"}, {"lock"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "PR の会話を閉じない",
	},
	{
		ID: "gh.release.create.codex", Pattern: [][]string{{"gh"}, {"release"}, {"create"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "リリースの公開は所有者が make tag-version の後に行う",
	},
	{
		ID: "gh.pr.review.codex", Pattern: [][]string{{"gh"}, {"pr"}, {"close", "review"}},
		Codex: Forbidden, CodexFile: ghRules,
		Reason: "PR を閉じることと承認・差し戻しのレビューは人が行う",
	},
	{
		ID: "rm.codex", Pattern: [][]string{{"rm", "rmdir", "unlink", "shred", "srm"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "削除をしない。消すべきものがあれば理由を添えて報告する",
	},
	{
		ID: "tf.change.codex", Pattern: [][]string{{"terraform"}, {"apply", "destroy", "import", "state", "taint", "untaint", "force-unlock", "workspace", "login", "logout"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "実環境と state を変えない（AGENTS.md トリップワイヤ 8）",
	},
	{
		ID: "tf.refresh.codex", Pattern: [][]string{{"terraform"}, {"refresh"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "実環境と state を変えない（AGENTS.md トリップワイヤ 8）",
	},
	{
		ID: "tf.init.migrate.codex", Pattern: [][]string{{"terraform"}, {"init"}, {"-migrate-state", "-force-copy", "-reconfigure"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "backend の state を移さず、backend の設定を置き換えない（AGENTS.md トリップワイヤ 8）",
	},
	{
		ID: "aws.codex", Pattern: [][]string{{"aws"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "AWS の API を呼ばない。確かめは mock・plan・CI で行う（ADR-0501 決定30）",
	},
	{
		ID: "install.codex", Pattern: [][]string{{"sudo", "brew", "npm", "pnpm", "pip", "pip3", "uv", "go"}, {"install", "add", "i"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "道具を自分の判断で install しない（AGENTS.md 道具の導入）",
	},
	{
		ID: "mise.codex", Pattern: [][]string{{"mise"}, {"install", "use", "upgrade", "self-update"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "道具の version は mise.toml が pin する。install と版の変更をしない",
	},
	{
		ID: "env.codex", Pattern: [][]string{{"env"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "コマンドを包むと rules の一致が外れる。変数は make の引数か、コマンドの前の代入で渡す",
	},
	{
		ID: "shell-c.codex", Pattern: [][]string{{"sh", "bash", "zsh"}, {"-c"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "文字列で包んだコマンドには rules が当たらない。コマンドをそのまま走らせる",
	},
	{
		ID: "rtk.codex", Pattern: [][]string{{"rtk"}},
		Codex: Forbidden, CodexFile: rtkRules,
		CodexMatch: [][]string{{"rtk", "git", "diff"}, {"rtk", "git", "push", flagForce}, {"rtk", "bypass", "rm", "x"}, {"rtk", "grep", "x"}},
		Reason:     "Codex は rtk を使わない。出力は原文で読む（AGENTS.md 使うコマンド、.codex/README.md）",
	},

	// ここから下は Claude だけの行。Codex の判定は上の行が持つ。
	//
	// Claude の deny は、所有者がどんな状況でも許さない操作だけに置く（履歴の書き換え、保護 ref への push、実環境への
	// apply、秘密を出力に載せる操作）。迷う操作は ask にする。ask は所有者が答えるまでセッションを止めるので、無人で
	// 進むのは規則の無い操作だけである。
	{
		ID: "git.push.force", Pattern: [][]string{{"git"}, {"push"}}, Match: gitPushMatcher{kind: pushForce},
		Claude: Deny, Unknown: Deny,
		Static: pairs("git push --force", "git push -f", "git push --force-with-lease", "git push --force-if-includes", "git push --mirror"),
		Reason: "履歴を書き換える push をしない", Basis: basisGitRules,
	},
	{
		ID: "git.push.protected", Pattern: [][]string{{"git"}, {"push"}}, Match: gitPushMatcher{kind: pushProtected},
		Claude: Deny, Unknown: Ask,
		Reason: "保護ブランチへ push・削除をしない", Basis: ".github/settings/branches.json、AGENTS.md トリップワイヤ 7",
	},
	{
		ID: "git.push.tag", Pattern: [][]string{{"git"}, {"push"}}, Match: gitPushMatcher{kind: pushTag},
		Claude: Ask, Unknown: Ask, Static: pairs("git push --tags"),
		Reason: "tag を push しない。リリースのタグは所有者が打つ", Basis: basisGitRules,
	},
	{
		ID: "git.rebase", Pattern: [][]string{{"git"}, {"rebase"}},
		Claude: Deny, Unknown: Deny, StaticFromPattern: true,
		Reason: "rebase をしない（--abort も人が止める）", Basis: basisGitRules,
	},
	{
		ID: "git.pull.rebase", Pattern: [][]string{{"git"}, {"pull"}}, Match: gitPullRebase{},
		Claude: Deny, Unknown: Deny, Static: pairs("git pull --rebase", "git pull -r"),
		Reason: "rebase をしない。取り込みは merge で行う", Basis: basisGitRules,
	},
	{
		ID: "git.amend", Pattern: [][]string{{"git"}, {"commit"}}, Match: gitAmend{},
		Claude: Ask, Unknown: Ask, Static: pairs("git commit --amend"),
		Reason: "amend をしない。修正は新しい commit として積む", Basis: basisGitRules,
	},
	{
		ID: "git.history", Pattern: [][]string{{"git"}, {"filter-branch", "filter-repo"}},
		Claude: Deny, Unknown: Deny, StaticFromPattern: true,
		Reason: "履歴を書き換えない", Basis: basisGitRules,
	},
	{
		ID: "git.switch.protected", Pattern: [][]string{{"git"}, {"switch", "checkout", "worktree"}}, Match: gitSwitchProtected{},
		Claude: Ask, Unknown: Ask,
		Static: []string{"git switch {deploy}", "git switch {deploy} *", "git switch {line}*", "git checkout {deploy}"},
		Reason: "保護ブランチへ切り替えない", Basis: "AGENTS.md Git 規約（保護ブランチの checkout）",
	},
	{
		ID: "tf.apply", Pattern: [][]string{{"terraform"}, {"apply", "destroy"}},
		Claude: Deny, Unknown: Deny, StaticFromPattern: true,
		Reason: "実環境へ apply しない", Basis: basisNoApplyRule,
	},
	{
		ID: "tf.change", Pattern: [][]string{{"terraform"}, {"import", "refresh", "taint", "untaint", "force-unlock"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "state を変える。回復で所有者が許して走らせる", Basis: basisNoApplyRule,
	},
	{
		ID: "tf.state.change", Pattern: [][]string{{"terraform"}, {"state"}, {"mv", "rm", "push", "replace-provider"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "state を書き換える", Basis: basisNoApplyRule,
	},
	{
		ID: "tf.workspace.change", Pattern: [][]string{{"terraform"}, {"workspace"}, {"new", "delete", "select"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "backend の workspace を作る・消す・手元の選択を書く", Basis: basisNoApplyRule,
	},
	{
		ID: "tf.init.migrate", Pattern: [][]string{{"terraform"}, {"init"}}, Match: anyFlag{names: []string{"-migrate-state", "-force-copy", "-reconfigure"}},
		Claude: Ask, Unknown: Ask,
		Reason: "backend の state を移す・backend の設定を置き換える", Basis: basisNoApplyRule,
	},
	{
		ID: "tf.console", Pattern: [][]string{{"terraform"}, {"console"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "実 backend の state を読む。state の lock などの副作用を確かめていない", Basis: "所有者が規則なしに名指した terraform の読み取りに含まれない",
	},
	{
		ID: "tf.lock", Pattern: [][]string{{"terraform"}, {"providers"}, {"lock"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "provider の lock は make tf-providers-lock で作る", Basis: ".makefiles/terraform/gates.mk の tf-providers-lock",
	},
	{
		ID: "aws.secret", Pattern: [][]string{{"aws"}}, Match: awsSecret{},
		Claude: Deny, Unknown: Ask, Static: awsSecretStatic(),
		Reason: "秘密・資格情報・復号の結果を返す操作を走らせない（許した時点で値が出力に載る）",
		Basis:  "Service Authorization Reference の access level と、CLI の command reference",
	},
	{
		ID: "aws.debug", Pattern: [][]string{{"aws"}}, Match: awsDebug{},
		Claude: Deny, Unknown: Ask, Static: pairs("aws --debug", "aws * --debug"),
		Reason: "--debug を使わない（資格情報を出力する）",
		Basis:  "実測（偽の endpoint で session token を出力した）",
	},
	{
		ID: "aws.write", Pattern: [][]string{{"aws"}}, Match: awsWrite{},
		Claude: Ask, Unknown: Ask,
		Reason: "AWS の書き込み・権限とタグの変更・認証は確かめてから走らせる",
		Basis:  "Service Authorization Reference の access level と、CLI の command reference",
	},
	{
		ID: "aws.inject", Pattern: [][]string{{"aws"}}, Match: awsInject{},
		Claude: Ask, Unknown: Ask,
		Reason: "入力をファイルや JSON から差し込む形は、字面から操作の中身が決まらない",
		Basis:  "--cli-input-json・file:// の値は guard が読まない",
	},
	{
		ID: "aws.s3-upload", Pattern: [][]string{{"aws"}, {"s3"}, {"cp", "sync"}}, Match: s3Upload{},
		Claude: Ask, Unknown: Ask,
		Reason: "S3 へ書く", Basis: "Service Authorization Reference の s3:PutObject（Write）",
	},
	{
		ID: "aws.any", Pattern: [][]string{{"aws"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "AWS の API は確かめてから走らせる。確かめは mock・plan・CI で行う（ADR-0501 決定30）",
		Basis:  "所有者の決定（aws は既定で確かめてから走らせる）。上の aws の行は、同じ ask のときに理由を名指すために先に置く",
	},
	{
		ID: "gh.secret.write", Pattern: [][]string{{"gh"}, {"secret"}, {"set", "delete", "remove"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "secret を書かない", Basis: basisOwnerOp,
	},
	{
		ID: "gh.variable.write", Pattern: [][]string{{"gh"}, {"variable"}, {"set", "delete"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "variable を書かない", Basis: basisOwnerOp,
	},
	{
		ID: "gh.repo.edit", Pattern: [][]string{{"gh"}, {"repo"}, {"edit"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "リポジトリの設定を変えない", Basis: basisOwnerOp,
	},
	{
		ID: "gh.release.write", Pattern: [][]string{{"gh"}, {"release"}, {"create", "delete", "edit", "upload"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "リリースを書かない。公開は所有者が make tag-version の後に行う", Basis: basisOwnerOp,
	},
	{
		ID: "gh.api.write", Pattern: [][]string{{"gh"}, {"api"}}, Match: ghAPIWrite{},
		Claude: Ask, Unknown: Ask,
		Reason: "gh api で ruleset・environment・secret・variable・workflow・保護・リリース・保護 ref を書かない",
		Basis:  "所有者が行う操作（CLI の下位コマンドと対にした REST の path）",
	},
	{
		ID: "gh.graphql.mutation", Pattern: [][]string{{"gh"}, {"api"}}, Match: ghGraphQLMutation{},
		Claude: Ask, Unknown: Ask,
		Reason: "GraphQL の mutation を送らない。書き込みは CLI の下位コマンドか REST で行う",
		Basis:  "複数の操作を持つ文書では、選ばれる操作が字面から決まらない",
	},
	{
		ID: "rtk.allow", Pattern: [][]string{{"rtk"}, {"git"}, {"diff", "status", "log"}},
		Claude: Allow, StaticFromPattern: true,
		Reason: "rtk の読み取りの形", Basis: basisRTKPromise,
	},
	{
		ID: "rtk.allow.files", Pattern: [][]string{{"rtk"}, {"ls", "find"}},
		Claude: Allow, StaticFromPattern: true,
		Reason: "rtk の読み取りの形", Basis: basisRTKPromise,
	},
	{
		ID: "rtk.find-exec", Pattern: [][]string{{"rtk"}, {"find"}}, Match: anyFlag{names: []string{"-exec", "-execdir", "-ok", "-okdir", "-delete"}},
		Claude: Ask, Unknown: Ask,
		Static: pairs(
			"rtk find -exec", "rtk find * -exec", "rtk find -execdir", "rtk find * -execdir",
			"rtk find -ok", "rtk find * -ok", "rtk find -okdir", "rtk find * -okdir",
			"rtk find -delete", "rtk find * -delete",
		),
		Reason: "rtk find からコマンドを起動せず、消さない", Basis: basisRTKPromise,
	},
	{
		ID: "rtk.passthrough", Pattern: [][]string{{"rtk"}, {"bypass", "proxy", "err", "test", "pipe", "npx", "rg", "gh", "aws", "curl"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "rtk から実体のコマンドへ引数を渡さない", Basis: "rtk 1.3.0 の下位コマンド（P4）",
	},
	{
		ID: "rtk.blocked", Pattern: [][]string{{"rtk"}, {"run", "read", "log", "grep", "init", "summary", "smart"}},
		Claude: Ask, Unknown: Ask, StaticFromPattern: true,
		Reason: "rtk のこの下位コマンドは使わない", Basis: basisRTKPromise,
	},
	{
		ID: "rtk.other", Pattern: [][]string{{"rtk"}}, Match: rtkOutside{},
		Claude: Ask, Unknown: Ask,
		Reason: "rtk の読み取りの5つの形の外は確かめてから走らせる", Basis: basisRTKPromise,
	},
}

// Validate は、表が生成できる形かを確かめます。誤りは ErrTable。
//
// ID は空でなく一意、Pattern は空でない。判定は知っている値だけで、Codex か Claude のどちらかを持つ。Claude が Deny か
// Ask の行は Unknown（Ask か Deny）を持ち、判定の無い行は Match・Unknown・静的な規則を持たない。Allow の行は Match を
// 持たない（guard は allow を返さない）。静的な規則は Bash の規則として読める形である。
func Validate(table []Op) error {
	if len(table) == 0 {
		return xerrors.Wrap(ErrTable, "行が1つもない")
	}
	seen := map[string]bool{}
	for _, op := range table {
		if err := validateOpShape(op, seen); err != nil {
			return err
		}
		seen[op.ID] = true
		if err := validateOpVerdicts(op); err != nil {
			return err
		}
		for _, spec := range op.Static {
			if _, _, err := ParseClaudeRule("Bash(" + spec + ")"); err != nil {
				return xerrors.Wrapf(ErrTable, "%s: 読めない静的な規則 %q", op.ID, spec)
			}
		}
	}

	return nil
}

// validateOpShape は、行の ID が空でなく seen に無く、Pattern と理由を持ち、Pattern のどの位置も選択肢を持つかを確かめます。
func validateOpShape(op Op, seen map[string]bool) error {
	at := op.ID
	switch {
	case op.ID == "":
		return xerrors.Wrap(ErrTable, "ID の無い行")
	case seen[op.ID]:
		return xerrors.Wrapf(ErrTable, "%s: ID の重複", at)
	case len(op.Pattern) == 0:
		return xerrors.Wrapf(ErrTable, "%s: Pattern が無い", at)
	case op.Reason == "":
		return xerrors.Wrapf(ErrTable, "%s: 理由が無い", at)
	}
	for _, alts := range op.Pattern {
		if len(alts) == 0 {
			return xerrors.Wrapf(ErrTable, "%s: 選択肢の無い位置", at)
		}
	}

	return nil
}

// validateOpVerdicts は、行の Codex と Claude の判定が知っている値で、判定ごとに持ってよい欄だけを持つかを確かめます。
func validateOpVerdicts(op Op) error {
	at := op.ID
	codex := normalize(op.Codex)
	if codex != None && codex != Forbidden {
		return xerrors.Wrapf(ErrTable, "%s: 知らない Codex の判定 %q", at, op.Codex)
	}
	switch normalize(op.Claude) {
	case None:
		if op.Match != nil || op.Unknown != "" || op.StaticFromPattern || len(op.Static) > 0 {
			return xerrors.Wrapf(ErrTable, "%s: Claude の判定が無いのに条件か静的な規則を持つ", at)
		}
		if codex == None {
			return xerrors.Wrapf(ErrTable, "%s: Codex にも Claude にも判定が無い", at)
		}
	case Allow:
		if op.Match != nil || op.Unknown != "" {
			return xerrors.Wrapf(ErrTable, "%s: allow の行は条件と Unknown を持たない", at)
		}
	case Ask, Deny:
		if op.Unknown != Ask && op.Unknown != Deny {
			return xerrors.Wrapf(ErrTable, "%s: Unknown が Ask か Deny でない", at)
		}
	default:
		return xerrors.Wrapf(ErrTable, "%s: 知らない Claude の判定 %q", at, op.Claude)
	}

	return nil
}

// normalize は、空の判定を None として読みます。
func normalize(v Verdict) Verdict {
	if v == "" {
		return None
	}

	return v
}
