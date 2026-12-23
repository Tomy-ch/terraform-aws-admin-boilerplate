// Package agentrules は、AI エージェントに走らせない・確かめてから走らせる操作の宣言を1つに持ち、そこから
// Claude Code の設定（.claude/settings.json）と Codex CLI の rules（.codex/rules/*.rules）を生成する。
//
// 宣言は歯止めであって境界ではない。資格情報を持たせないことに代わるものではない。
package agentrules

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
type Op struct {
	// ID は一意の名前。診断・README・fixture の鍵。
	ID string
	// Pattern は、argv の先頭からの字句の選択肢の列（Codex の prefix_rule の pattern と同じ形）。先頭は道具の名前。
	Pattern [][]string
	// Codex は Forbidden か None。
	Codex Verdict
	// CodexFile は、Codex の rule を書く生成物の path。Codex が Forbidden の行だけが持つ。
	CodexFile string
	// CodexMatch は、Codex が rules の読み込みで当たることを確かめる例（無ければ出さない）。
	CodexMatch [][]string
	// Reason は、判定の理由。Codex の rule の justification でもある。
	Reason string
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

// ops は、make の外の操作の宣言。make の target は MakeVerdicts が make の宣言から導く。
var ops = []Op{
	{
		ID: "git.push.codex", Pattern: [][]string{{"git"}, {"push"}, {"--force", "--force-with-lease", "--force-if-includes", "-f", "--delete", "-d", "--mirror"}},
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
		ID: "git.amend", Pattern: [][]string{{"git"}, {"commit"}, {"--amend"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "amend をしない。修正は新しい commit として積む（AGENTS.md Git 規約）",
	},
	{
		ID: "git.branch.codex", Pattern: [][]string{{"git"}, {"branch"}, {"-d", "-D", "--delete", "-f", "--force"}},
		Codex: Forbidden, CodexFile: gitRules,
		Reason: "ブランチを消さない",
	},
	{
		ID: "git.tag.codex", Pattern: [][]string{{"git"}, {"tag"}, {"-d", "--delete", "-f", "--force"}},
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
		Reason: "workflow_dispatch の起動と workflow の有効・無効は人が行う",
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
		ID: "tf.init.migrate", Pattern: [][]string{{"terraform"}, {"init"}, {"-migrate-state", "-force-copy", "-reconfigure"}},
		Codex: Forbidden, CodexFile: localRules,
		Reason: "backend の state を移さず、backend の設定を置き換えない（AGENTS.md トリップワイヤ 8）",
	},
	{
		ID: "aws.any", Pattern: [][]string{{"aws"}},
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
		CodexMatch: [][]string{{"rtk", "git", "diff"}, {"rtk", "git", "push", "--force"}, {"rtk", "bypass", "rm", "x"}, {"rtk", "grep", "x"}},
		Reason:     "Codex は rtk を使わない。出力は原文で読む（AGENTS.md 使うコマンド、.codex/README.md）",
	},
}
