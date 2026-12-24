package agentrules

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// SettingsFile は、Claude Code の設定の生成物の path。ファイルの全体を生成器が持つ。
const SettingsFile = ".claude/settings.json"

// launcher は、hook の起動部の、木の直下からの相対の path。
const launcher = "scripts/agent-hook/launch.sh"

// HookRow は、Claude Code の hook の表の1行。
type HookRow struct {
	Event   string
	Matcher string
	// Sub は、scripts/agent-hook の下位コマンド。
	Sub     string
	Timeout int
}

// hookTable は、settings.json に登録する hook。
var hookTable = []HookRow{
	{Event: "PreToolUse", Matcher: "Bash", Sub: "command-guard", Timeout: 10},
}

// generatedPaths は、生成器と resolver だけが書き換える生成物。Claude の Edit を ask にし、正規の更新の入口を添える。
var generatedPaths = []struct {
	rule  string
	entry string
}{
	{rule: "/" + SettingsFile, entry: "make agent-rules-apply"},
	{rule: "/.codex/rules/*.rules", entry: "make agent-rules-apply"},
	{rule: "**/.terraform.lock.hcl", entry: "make tf-lock-apply・make tf-providers-lock"},
	{rule: "/mise.lock", entry: "make mise-lock"},
	{rule: "/docker/tools/node/pnpm-lock.yaml", entry: "make node-tools-lock"},
	{rule: "/python/pylock.graphify.toml", entry: "make py-lock"},
	{rule: "/scripts/go.sum", entry: "go -C scripts mod tidy"},
	{rule: "/.github/actions-pin.toml", entry: "make pin-actions-resolve"},
	{rule: "/docker/images-pin.toml", entry: "make pin-images-resolve"},
}

// ClaudeInputs は、Claude の設定を作る入力。
type ClaudeInputs struct {
	Ops []Op
	// Make は、make target ごとの判定（MakeVerdicts）。
	Make map[string]MakeVerdict
	// Prefix は、静かに走らせる入口の接頭辞。
	Prefix   string
	Branches branchdecl.Branches
	// Rules・Prefixes は、make の入口の Claude の分類（名指しと接頭辞）。
	Rules    []MakeRule
	Prefixes []MakePrefix
	Unmask   map[string][]string
	Hooks    []HookRow
}

// ClaudePermissions は、表・make の判定・生成物の path から、Claude の静的な規則を返します。
//
// 行の順に並べ、同じ規則は1度だけ置く。make は、deny か ask の target ごとに、先頭のゴールに置く綴りと静かな入口の綴りの
// 対を出す（`make ./<name>`・`make -s <name>`・2つ目以降のゴールは guard が拾う）。規則が1つも無ければ ErrTable。
func ClaudePermissions(in ClaudeInputs) (Permissions, error) {
	if err := Validate(in.Ops); err != nil {
		return Permissions{}, err
	}
	b := &permBuilder{seen: map[string]*[]string{}}
	for _, op := range in.Ops {
		list := b.list(normalize(op.Claude), true)
		if list == nil {
			continue
		}
		for _, spec := range opSpecs(op, in.Branches) {
			b.add(list, "Bash("+spec+")")
		}
	}
	for _, name := range sortedMakeNames(in.Make) {
		list := b.list(in.Make[name].Claude, false)
		if list == nil {
			continue
		}
		for _, spec := range pairs("make "+name, "make "+in.Prefix+name) {
			b.add(list, "Bash("+spec+")")
		}
	}
	for _, g := range generatedPaths {
		b.add(&b.p.Ask, "Edit("+g.rule+")")
	}
	if b.conflict != "" {
		return Permissions{}, xerrors.Wrapf(ErrTable, "同じ規則が違う判定に入る: %s", b.conflict)
	}
	if len(b.p.Deny)+len(b.p.Ask)+len(b.p.Allow) == 0 {
		return Permissions{}, xerrors.Wrap(ErrTable, "Claude の規則が1つもない")
	}

	return b.p, nil
}

// permBuilder は、静的な規則を判定ごとの並びへ、同じ規則を1度だけ置いて集めるもの。conflict は、同じ規則が違う判定に
// 入った最初の規則。
type permBuilder struct {
	p        Permissions
	seen     map[string]*[]string
	conflict string
}

// list は、判定 v の規則の並びを返します。allow は withAllow のときだけ返し、ほかの判定は nil。
func (b *permBuilder) list(v Verdict, withAllow bool) *[]string {
	switch {
	case v == Deny:
		return &b.p.Deny
	case v == Ask:
		return &b.p.Ask
	case v == Allow && withAllow:
		return &b.p.Allow
	default:
		return nil
	}
}

// add は、規則 rule を並び list へ、まだ置いていなければ置きます。別の並びに置いた規則なら conflict に控える。
func (b *permBuilder) add(list *[]string, rule string) {
	prev, ok := b.seen[rule]
	switch {
	case !ok:
		b.seen[rule] = list
		*list = append(*list, rule)
	case prev != list && b.conflict == "":
		b.conflict = rule
	}
}

// opSpecs は、表の行の静的な規則の中身（Pattern の組み合わせの対と、展開した Static）を返します。
func opSpecs(op Op, branches branchdecl.Branches) []string {
	var specs []string
	if op.StaticFromPattern {
		specs = append(specs, pairs(expandPattern(op.Pattern)...)...)
	}
	for _, s := range op.Static {
		specs = append(specs, expandStatic(s, branches)...)
	}

	return specs
}

// sortedMakeNames は、make の判定の target の名前を昇順で返します。
func sortedMakeNames(verdicts map[string]MakeVerdict) []string {
	names := make([]string, 0, len(verdicts))
	for name := range verdicts {
		names = append(names, name)
	}
	sort.Strings(names)

	return names
}

// expandPattern は、Pattern の字句の選択肢の組み合わせを、空白でつないだ綴りの並びにします。
func expandPattern(pattern [][]string) []string {
	out := []string{""}
	for _, alts := range pattern {
		next := make([]string, 0, len(out)*len(alts))
		for _, prefix := range out {
			for _, a := range alts {
				next = append(next, strings.TrimPrefix(prefix+" "+a, " "))
			}
		}
		out = next
	}

	return out
}

// expandStatic は、静的な規則の中身の `{deploy}` をデプロイブランチの名前ごとに、`{line}` を線の接頭辞ごとに展開します。
func expandStatic(spec string, b branchdecl.Branches) []string {
	switch {
	case strings.Contains(spec, "{deploy}"):
		out := make([]string, 0, len(b.Deploy))
		for _, name := range b.DeployNames() {
			out = append(out, strings.ReplaceAll(spec, "{deploy}", name))
		}

		return out
	case strings.Contains(spec, "{line}"):
		prefixes := b.Lines.Prefixes()
		out := make([]string, 0, len(prefixes))
		for _, p := range prefixes {
			out = append(out, strings.ReplaceAll(spec, "{line}", p))
		}

		return out
	default:
		return []string{spec}
	}
}

// ContractVersion は、guard と設定が同じ版の宣言を見ていることを照らす契約の版（a から p の16文字。数字を含まない）を
// 返します。表（行の判定・条件・静的な規則）・make の入口の分類・伏せを外す代入・hook の表から作り、木ごとの make の宣言は
// 含めない。
func ContractVersion(in ClaudeInputs) string {
	type row struct {
		ID, Claude, Unknown, Match string
		Pattern                    [][]string
		Static                     []string
		FromPattern                bool
	}
	rows := make([]row, 0, len(in.Ops))
	for _, op := range in.Ops {
		rows = append(rows, row{
			ID: op.ID, Claude: string(normalize(op.Claude)), Unknown: string(op.Unknown),
			Match: fmt.Sprintf("%T%+v", op.Match, op.Match), Pattern: op.Pattern, Static: op.Static, FromPattern: op.StaticFromPattern,
		})
	}
	b, err := json.Marshal(struct {
		Rows     []row
		Rules    []MakeRule
		Prefixes []MakePrefix
		Unmask   map[string][]string
		Hooks    []HookRow
	}{rows, in.Rules, in.Prefixes, in.Unmask, in.Hooks})
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(b)
	out := make([]byte, 0, 16)
	for _, c := range sum[:8] {
		out = append(out, 'a'+c>>4, 'a'+c&0x0f)
	}

	return string(out)
}

// hookCommand は、hook の command を返します。木の直下（$CLAUDE_PROJECT_DIR）を取れないか、起動部が読める通常のファイル
// でなければ、固定の1行を出して exit 1 で終わる（Claude Code は止めずに続け、静的な規則だけが効く）。起動部は sh で1度だけ
// 起動し（実行ビットや interpreter に依らない）、その終了値と出力をそのまま返す。
func hookCommand(sub, contract string) string {
	l := `"$d/` + launcher + `"`

	return `d="${CLAUDE_PROJECT_DIR:-}"; if [ -z "$d" ] || [ ! -f ` + l + ` ] || [ ! -r ` + l + ` ]; then ` +
		`echo 'agent-hook: 起動部（` + launcher + `）が見つかりません' >&2; exit 1; fi; ` +
		`exec sh ` + l + ` ` + sub + ` -contract ` + contract
}

type settingsJSON struct {
	Permissions Permissions            `json:"permissions"`
	Hooks       map[string][]hookGroup `json:"hooks"`
}

// hookGroup は、settings.json の hooks の event の下の1つの matcher。
type hookGroup struct {
	Matcher string      `json:"matcher"`
	Hooks   []hookEntry `json:"hooks"`
}

// hookEntry は、hookGroup の下の1つの command。
type hookEntry struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Timeout int    `json:"timeout"`
}

// RenderClaude は、settings.json の中身を返します。
//
// hook は、表の行ごとに event と matcher の下へちょうど1つ置く。同じ event と matcher の行が2つ在るか、欄の欠けた行は
// ErrTable で落とす —— 後から hook を足す変更が、先の登録を黙って上書きしないため。
func RenderClaude(in ClaudeInputs) (string, error) {
	p, err := ClaudePermissions(in)
	if err != nil {
		return "", err
	}
	contract := ContractVersion(in)
	hooks := map[string][]hookGroup{}
	seen := map[string]bool{}
	for _, h := range in.Hooks {
		key := h.Event + "\x00" + h.Matcher
		switch {
		case h.Event == "" || h.Matcher == "" || h.Sub == "" || h.Timeout <= 0:
			return "", xerrors.Wrapf(ErrTable, "欄の欠けた hook の行: %+v", h)
		case seen[key]:
			return "", xerrors.Wrapf(ErrTable, "同じ event と matcher の hook が2つある: %s %s", h.Event, h.Matcher)
		}
		seen[key] = true
		hooks[h.Event] = append(hooks[h.Event], hookGroup{
			Matcher: h.Matcher,
			Hooks:   []hookEntry{{Type: "command", Command: hookCommand(h.Sub, contract), Timeout: h.Timeout}},
		})
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(settingsJSON{Permissions: p, Hooks: hooks}); err != nil {
		return "", xerrors.Wrap(err, SettingsFile)
	}

	return b.String(), nil
}
