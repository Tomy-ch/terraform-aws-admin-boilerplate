package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
	"terraform-aws-boilerplate/scripts/lib/testenv"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()

	for rel, body := range files {
		path := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}
}

// wantForbiddenNames は forbiddenNames の名前の期待。本体の一覧から作らないのは、本体から名前を
// 消したときにテストが緑のまま残らないようにするためである。
var wantForbiddenNames = []string{
	"setup-bootstrap-check-account",
	"setup-bootstrap-verify",
	"setup-host-tools-install",
	"setup-sso-login",
	"setup-workflows-enable",
}

// quietDecl は、run が求める静かに走らせる入口の宣言。
const quietDecl = "override AI_QUIET_PREFIX := ai-\n$(AI_QUIET_PREFIX)%: .always\n.PHONY: .always\n"

// namesDecls は、agentrules.ErrUnknownName を避けるために run のフィクスチャが持つ wantForbiddenNames の宣言。
func namesDecls() string {
	var b bytes.Buffer
	for _, name := range wantForbiddenNames {
		b.WriteString(".PHONY: " + name + " ## 説明\n")
	}
	b.WriteString(quietDecl)

	return b.String()
}

// asksDecls は、agentrules.ErrUnknownName・ErrUnclassified・ErrReadRecipe を避けるために run のフィクスチャが持つ、
// make の名指しの分類の宣言と、読み取りの recipe。wantForbiddenNames に在る名前は names.mk が宣言し、ここは規則と recipe
// だけを持つ。
func asksDecls() string {
	var b bytes.Buffer
	names := map[string]bool{}
	for _, n := range wantForbiddenNames {
		names[n] = true
	}
	for _, a := range agentrules.MakeRules() {
		if !names[a.Target] {
			b.WriteString(".PHONY: " + a.Target + " ## 確認\n")
		}
		b.WriteString(a.Target + ":\n")
		if rec := a.Recipe(); rec != "" {
			b.WriteString("\t" + rec + "\n")
		}
	}

	return b.String()
}

// branchesDecl は、run が読む保護ブランチの宣言。
const branchesDecl = `{"deploy": [{"branch": "production", "env": "prd", "from": ["release/"], "release_base": true}], ` +
	`"lines": {"release": "release/", "hotfix": "hotfix/"}, "line_version": "v<major>.<minor>.<patch>", "revert": "revert/"}` + "\n"

// soundTree は、run が通る最小の木です。
func soundTree(t *testing.T) string {
	t.Helper()

	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"Makefile":                       "include .makefiles/a.mk\ninclude .makefiles/names.mk\ninclude .makefiles/asks.mk\ninclude .makefiles/recovery.mk\n",
		".makefiles/recovery.mk":         ".PHONY: agent-hook-build ## build\n.PHONY: agent-rules-apply ## 生成\n",
		".makefiles/a.mk":                ".PHONY: apply-x ## x を適用\napply-x:\n\t@true\n.PHONY: egress-apply ## 宣言を反映\n",
		".makefiles/names.mk":            namesDecls(),
		".makefiles/asks.mk":             asksDecls(),
		".github/settings/branches.json": branchesDecl,
	})

	return root
}

func Test_run(t *testing.T) {
	t.Parallel()

	rulesPath := func(root string) string { return filepath.Join(root, agentrules.MakeTargetsFile) }

	t.Run("apply は rules を書き、続く check は一致を報告する", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		var out bytes.Buffer

		require.NoError(t, run([]string{"apply"}, root, &out))
		assert.Contains(t, out.String(), "✅ agent-rules: 生成物")

		got, err := os.ReadFile(rulesPath(root))
		require.NoError(t, err)
		assert.Contains(t, string(got), `"apply-x",`)
		assert.Contains(t, string(got), `"ai-apply-x",`)
		assert.Contains(t, string(got), `"./apply-x",`, "make は goal の先頭の ./ を落とすので、その綴りも禁止する")
		assert.Contains(t, string(got), `"./ai-apply-x",`)
		assert.NotContains(t, string(got), `"egress-apply"`)
		assert.NotContains(t, string(got), `"./egress-apply"`)
		assert.NotContains(t, string(got), `"ai-egress-apply"`)

		out.Reset()
		require.NoError(t, run([]string{"check"}, root, &out))
		assert.Contains(t, out.String(), "✅ agent-rules: 生成物")
	})

	t.Run("apply は .claude/settings.json も書き、check は settings.json が無ければ errDrift でその path を名指す", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		settings := filepath.Join(root, agentrules.SettingsFile)
		got, err := os.ReadFile(settings)
		require.NoError(t, err)
		assert.Contains(t, string(got), `"Bash(make setup-branch-protection-apply)"`)
		assert.NotContains(t, string(got), `"Bash(make apply-x)"`, "Codex の禁止に当たるだけの target は規則なし")
		assert.NotContains(t, string(got), `"Bash(make ci-trail)"`, "読み取りの ci-trail は規則なし")
		assert.Contains(t, string(got), `"Bash(git switch production)"`)

		require.NoError(t, os.Remove(settings))
		var out bytes.Buffer
		err = run([]string{"check"}, root, &out)
		require.ErrorIs(t, err, errDrift)
		require.ErrorContains(t, err, agentrules.SettingsFile)
		assert.NotContains(t, out.String(), "✅")
		assert.NoFileExists(t, settings, "check は書かない")
	})

	t.Run("apply は .codex/hooks.json も書き、check はそれが無いか手で変えられていれば errDrift でその path を名指す", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		hooks := filepath.Join(root, filepath.FromSlash(agentrules.CodexHooksFile))
		got, err := os.ReadFile(hooks)
		require.NoError(t, err)
		assert.Contains(t, string(got), "load-codex-instructions.sh")
		assert.Contains(t, string(got), `closed-loop -agent codex`)

		require.NoError(t, os.WriteFile(hooks, append(got, ' '), 0o600))
		err = run([]string{"check"}, root, &bytes.Buffer{})
		require.ErrorIs(t, err, errDrift)
		require.ErrorContains(t, err, agentrules.CodexHooksFile)

		require.NoError(t, os.Remove(hooks))
		err = run([]string{"check"}, root, &bytes.Buffer{})
		require.ErrorIs(t, err, errDrift)
		require.ErrorContains(t, err, agentrules.CodexHooksFile)
		assert.NoFileExists(t, hooks, "check は書かない")
	})

	t.Run("check は壊れた settings.json を errDrift でその path を名指し、元のバイトを変えない", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		settings := filepath.Join(root, agentrules.SettingsFile)
		require.NoError(t, os.WriteFile(settings, []byte("{ 壊れた"), 0o600))

		err := run([]string{"check"}, root, &bytes.Buffer{})
		require.ErrorIs(t, err, errDrift)
		require.ErrorContains(t, err, agentrules.SettingsFile)
		got, err := os.ReadFile(settings)
		require.NoError(t, err)
		assert.Equal(t, "{ 壊れた", string(got))
	})

	for name, tc := range map[string]struct {
		breakDecl func(t *testing.T, path string)
		want      error
	}{
		"無い": {breakDecl: func(t *testing.T, path string) { require.NoError(t, os.Remove(path)) }, want: fs.ErrNotExist},
		"読めない": {breakDecl: func(t *testing.T, path string) {
			require.NoError(t, os.Remove(path))
			require.NoError(t, os.MkdirAll(path, 0o750))
		}, want: syscall.EISDIR},
	} {
		t.Run("保護ブランチの宣言が"+name+"なら誤りで、前に書いた生成物を1バイトも変えない", func(t *testing.T) {
			t.Parallel()
			root := soundTree(t)
			require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
			before := generatedFiles(t, root)
			require.Contains(t, before, agentrules.SettingsFile)
			require.Contains(t, before, ".codex/rules/rtk.rules")
			writeTree(t, root, map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x\n.PHONY: tag-y ## y\n"})
			tc.breakDecl(t, filepath.Join(root, ".github", "settings", "branches.json"))
			var out bytes.Buffer

			require.ErrorIs(t, run([]string{"apply"}, root, &out), tc.want)
			assert.NotContains(t, out.String(), "✅")
			assert.Equal(t, before, generatedFiles(t, root))
		})
	}

	t.Run("check は .codex/rules の生成物でない *.rules を errDrift で名指し、apply はそれを消す", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		extra := filepath.Join(root, ".codex", "rules", "obsolete.rules")
		require.NoError(t, os.WriteFile(extra, []byte("prefix_rule(pattern = [\"x\"], decision = \"forbidden\")\n"), 0o600))
		other := filepath.Join(root, ".codex", "rules", "README.txt")
		require.NoError(t, os.WriteFile(other, []byte("x\n"), 0o600))

		err := run([]string{"check"}, root, &bytes.Buffer{})
		require.ErrorIs(t, err, errDrift)
		require.ErrorContains(t, err, ".codex/rules/obsolete.rules")
		assert.FileExists(t, extra, "check は消さない")

		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		assert.NoFileExists(t, extra)
		assert.FileExists(t, other, "*.rules でないファイルは触らない")
		require.NoError(t, run([]string{"check"}, root, &bytes.Buffer{}))
	})

	t.Run("apply は表から生成する rules も書き、check はそれが手で変えられれば errDrift でその path を名指す", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		gitRules := filepath.Join(root, ".codex", "rules", "git.rules")
		got, err := os.ReadFile(gitRules)
		require.NoError(t, err)
		assert.Contains(t, string(got), `pattern = ["git", "commit", "--amend"],`)

		require.NoError(t, os.WriteFile(gitRules, []byte("# 手で書いた\n"), 0o600))
		err = run([]string{"check"}, root, &bytes.Buffer{})
		require.ErrorIs(t, err, errDrift)
		require.ErrorContains(t, err, ".codex/rules/git.rules")
	})

	t.Run("check は rules が無ければ errDrift", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer

		require.ErrorIs(t, run([]string{"check"}, soundTree(t), &out), errDrift)
		assert.NotContains(t, out.String(), "✅")
	})

	t.Run("check は rules が手で変えられていれば errDrift で、書き換えない", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		require.NoError(t, os.WriteFile(rulesPath(root), []byte("# 手で書いた\n"), 0o600))

		require.ErrorIs(t, run([]string{"check"}, root, &bytes.Buffer{}), errDrift)
		got, err := os.ReadFile(rulesPath(root))
		require.NoError(t, err)
		assert.Equal(t, "# 手で書いた\n", string(got))
	})

	t.Run("check は target が足されて禁止が欠ければ errDrift", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		writeTree(t, root, map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x\n.PHONY: tag-y ## y\n"})

		require.ErrorIs(t, run([]string{"check"}, root, &bytes.Buffer{}), errDrift)
	})

	t.Run("変数で書いた prerequisite を辿って禁止へ届く target も禁止する", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		writeTree(t, root, map[string]string{
			".makefiles/a.mk": ".PHONY: apply-x ## x\n.PHONY: lint ## 検査\nDEP := apply-x\nlint: \\\n\t$(DEP)\n",
		})

		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		got, err := os.ReadFile(rulesPath(root))
		require.NoError(t, err)
		assert.Contains(t, string(got), `"lint",`)
		assert.Contains(t, string(got), `"ai-lint",`)
	})

	t.Run("静かに走らせる入口が宣言に無ければ agentrules.ErrNoQuiet で、rules を書かない", func(t *testing.T) {
		t.Parallel()
		for name, decl := range map[string]string{
			"変数が無い":             "x%: .always\n",
			"規則が無い":             "override AI_QUIET_PREFIX := ai-\n",
			"接頭辞の形でない":          "override AI_QUIET_PREFIX := ai\nai%: .always\n",
			"別の接頭辞の規則だけ在る":      "override AI_QUIET_PREFIX := ai-\nq-%: .always\n",
			"override で代入していない": "AI_QUIET_PREFIX := ai-\nai-%: .always\n",
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				root := soundTree(t)
				writeTree(t, root, map[string]string{".makefiles/names.mk": strings.ReplaceAll(namesDecls(), quietDecl, decl)})

				require.ErrorIs(t, run([]string{"apply"}, root, &bytes.Buffer{}), agentrules.ErrNoQuiet)
				assert.NoFileExists(t, rulesPath(root))
			})
		}
	})

	t.Run("接頭辞を変えれば、rules はその接頭辞の綴りを禁止する", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		writeTree(t, root, map[string]string{".makefiles/names.mk": strings.ReplaceAll(namesDecls(), quietDecl,
			"override AI_QUIET_PREFIX := q-\n$(AI_QUIET_PREFIX)%: .always\n.PHONY: .always\n")})

		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		got, err := os.ReadFile(rulesPath(root))
		require.NoError(t, err)
		assert.Contains(t, string(got), `"q-apply-x",`)
		assert.NotContains(t, string(got), `"ai-apply-x"`)
	})

	t.Run("入口の検査で落ちたら、前に書いた rules を変えない", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			files map[string]string
			want  error
		}{
			"agentrules.ErrNoQuiet":   {files: map[string]string{".makefiles/names.mk": strings.ReplaceAll(namesDecls(), quietDecl, "x%:\n")}, want: agentrules.ErrNoQuiet},
			"agentrules.ErrQuietName": {files: map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x\n.PHONY: ai-lint ## 検査\n"}, want: agentrules.ErrQuietName},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				root := soundTree(t)
				require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
				before, err := os.ReadFile(rulesPath(root))
				require.NoError(t, err)
				writeTree(t, root, tc.files)

				require.ErrorIs(t, run([]string{"apply"}, root, &bytes.Buffer{}), tc.want)
				after, err := os.ReadFile(rulesPath(root))
				require.NoError(t, err)
				assert.Equal(t, string(before), string(after))
			})
		}
	})

	t.Run("接頭辞で始まる target は agentrules.ErrQuietName で、rules を書かない", func(t *testing.T) {
		t.Parallel()
		for name, decl := range map[string]string{
			"一覧に出す宣言":       ".PHONY: apply-x ## x\n.PHONY: ai-lint ## 検査\n",
			"一覧に出ない規則":      ".PHONY: apply-x ## x\nai-lint: apply-x\n",
			"接頭辞で始まるパターン規則": ".PHONY: apply-x ## x\nai-report-%:\n",
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				root := soundTree(t)
				writeTree(t, root, map[string]string{".makefiles/a.mk": decl})

				require.ErrorIs(t, run([]string{"apply"}, root, &bytes.Buffer{}), agentrules.ErrQuietName)
				assert.NoFileExists(t, rulesPath(root))
			})
		}
	})

	for _, name := range wantForbiddenNames {
		t.Run("名前で挙げた "+name+" は apply が書く rules に出る", func(t *testing.T) {
			t.Parallel()
			root := soundTree(t)

			require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
			got, err := os.ReadFile(rulesPath(root))
			require.NoError(t, err)
			assert.Contains(t, string(got), strconv.Quote(name)+",")
		})
	}

	usages := []struct {
		name string
		args []string
	}{
		{name: "サブコマンドが無ければ errUsage", args: nil},
		{name: "知らないサブコマンドは errUsage", args: []string{"lint"}},
		{name: "サブコマンドが2つなら errUsage", args: []string{"apply", "check"}},
	}
	for _, tc := range usages {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, run(tc.args, soundTree(t), &bytes.Buffer{}), errUsage)
		})
	}

	t.Run("既存の rules がある木で、宣言が壊れた apply は rules を1バイトも変えない", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		before, err := os.ReadFile(rulesPath(root))
		require.NoError(t, err)
		writeTree(t, root, map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x\n.PHONY: tag-y ## y\nlint: $(NONE)\n"})
		var out bytes.Buffer

		require.ErrorIs(t, run([]string{"apply"}, root, &out), makedecl.ErrShape)
		assert.NotContains(t, out.String(), "✅")
		got, err := os.ReadFile(rulesPath(root))
		require.NoError(t, err)
		assert.Equal(t, before, got)
	})

	t.Run("既存の rules がある木で、書き込めない apply は rules を1バイトも変えない", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "特権実行では読み取り専用ディレクトリへも書けるため検証できない")
		root := soundTree(t)
		require.NoError(t, run([]string{"apply"}, root, &bytes.Buffer{}))
		before, err := os.ReadFile(rulesPath(root))
		require.NoError(t, err)
		writeTree(t, root, map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x\n.PHONY: tag-y ## y\n"})
		dir := filepath.Dir(rulesPath(root))
		require.NoError(t, os.Chmod(dir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o750) })
		var out bytes.Buffer

		require.ErrorIs(t, run([]string{"apply"}, root, &out), fs.ErrPermission)
		assert.NotContains(t, out.String(), "✅")
		got, err := os.ReadFile(rulesPath(root))
		require.NoError(t, err)
		assert.Equal(t, before, got)
	})

	t.Run("apply は rules のディレクトリを作れなければその誤りを返し、何も書かない", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		writeTree(t, root, map[string]string{".codex": "ディレクトリでない\n"})
		var out bytes.Buffer

		err := run([]string{"apply"}, root, &out)
		require.ErrorIs(t, err, syscall.ENOTDIR)
		assert.NotContains(t, out.String(), "✅")
		assert.NoFileExists(t, rulesPath(root))
	})

	t.Run("check は rules を読めなければ、errDrift ではなくその誤りを返す", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		require.NoError(t, os.MkdirAll(rulesPath(root), 0o750))
		var out bytes.Buffer

		err := run([]string{"check"}, root, &out)
		require.ErrorIs(t, err, syscall.EISDIR)
		require.NotErrorIs(t, err, errDrift)
		assert.NotContains(t, out.String(), "✅")
	})

	failures := []struct {
		name  string
		files map[string]string
		want  error
	}{
		{
			name:  "宣言が1件も無ければ makedecl.ErrNoTargets で、何も書かない",
			files: map[string]string{".makefiles/a.mk": "apply-x:\n", ".makefiles/names.mk": "", ".makefiles/asks.mk": "", ".makefiles/recovery.mk": ""},
			want:  makedecl.ErrNoTargets,
		},
		{
			name:  "読めない include があれば makedecl.ErrRead で、何も書かない",
			files: map[string]string{"Makefile": "include .makefiles/a.mk\ninclude .makefiles/missing.mk\ninclude .makefiles/names.mk\n"},
			want:  makedecl.ErrRead,
		},
		{
			name:  "形の違う宣言があれば makedecl.ErrShape で、何も書かない",
			files: map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x\n.PHONY: tag-y tag-z ## y\n"},
			want:  makedecl.ErrShape,
		},
		{
			name:  "保護ブランチの宣言が空なら branchdecl.ErrEmpty で、何も書かない",
			files: map[string]string{".github/settings/branches.json": "{}\n"},
			want:  branchdecl.ErrEmpty,
		},
		{
			name:  "読み取りの recipe が違えば agentrules.ErrReadRecipe で、何も書かない",
			files: map[string]string{".makefiles/asks.mk": strings.Replace(asksDecls(), ",dns-signing-check", ",dns-signing-check, -apply", 1)},
			want:  agentrules.ErrReadRecipe,
		},
		{
			name:  "分類の無い setup- の入口があれば agentrules.ErrUnclassified で、何も書かない",
			files: map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x を適用\n.PHONY: setup-new-entry ## 新しい入口\n"},
			want:  agentrules.ErrUnclassified,
		},
		{
			name:  "宣言の無い明示の setup- の規則があれば agentrules.ErrUnclassified で、何も書かない",
			files: map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x を適用\nsetup-example: ; @true\n"},
			want:  agentrules.ErrUnclassified,
		},
		{
			name:  "setup- に重なるパターン規則があれば agentrules.ErrUnclassified で、何も書かない",
			files: map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x を適用\nsetup-example-%: ; @true\n"},
			want:  agentrules.ErrUnclassified,
		},
		{
			name:  "ask の接頭辞に重なるパターン規則があれば agentrules.ErrUnclassified で、何も書かない",
			files: map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x を適用\nci-unlock-example-%: ; @true\n"},
			want:  agentrules.ErrUnclassified,
		},
		{
			name:  "規則なしの ci-trail の recipe が呼び先を変えれば agentrules.ErrReadRecipe で、何も書かない",
			files: map[string]string{".makefiles/asks.mk": strings.Replace(asksDecls(), "RUN_SCRIPT_HOST_ARGS,ci-trail)", "RUN_SCRIPT_HOST_ARGS,ops-migrate)", 1)},
			want:  agentrules.ErrReadRecipe,
		},
		{
			name:  "規則なしの setup-bootstrap-verify の下位コマンドが変われば agentrules.ErrReadRecipe で、何も書かない",
			files: map[string]string{".makefiles/asks.mk": strings.Replace(asksDecls(), "RUN_SCRIPT_HOST_ARGS,bootstrap-check) verify", "RUN_SCRIPT_HOST_ARGS,bootstrap-check) apply", 1)},
			want:  agentrules.ErrReadRecipe,
		},
		{
			name:  "規則なしの ci-trail の見出しに ; の recipe を足せば agentrules.ErrReadRecipe で、何も書かない",
			files: map[string]string{".makefiles/asks.mk": strings.Replace(asksDecls(), "ci-trail:\n", "ci-trail: ; @true\n", 1)},
			want:  agentrules.ErrReadRecipe,
		},
		{
			name:  "左辺に ./ を付けた setup- の規則があれば agentrules.ErrUnclassified で、何も書かない",
			files: map[string]string{".makefiles/a.mk": ".PHONY: apply-x ## x を適用\n./setup-example: ; @true\n"},
			want:  agentrules.ErrUnclassified,
		},
		{
			name:  "分類した入口の説明だけを外せば agentrules.ErrUnknownName で、何も書かない",
			files: map[string]string{".makefiles/asks.mk": strings.Replace(asksDecls(), ".PHONY: setup-labels-delete-all ## 確認\n", "", 1)},
			want:  agentrules.ErrUnknownName,
		},
		{
			name:  "分類に在って make に無い入口があれば agentrules.ErrUnknownName で、何も書かない",
			files: map[string]string{".makefiles/asks.mk": strings.Replace(asksDecls(), ".PHONY: setup-labels-delete-all ## 確認\nsetup-labels-delete-all:\n", "", 1)},
			want:  agentrules.ErrUnknownName,
		},
		{
			name:  "名前の一覧の target が宣言に無ければ agentrules.ErrUnknownName で、何も書かない",
			files: map[string]string{".makefiles/names.mk": ".PHONY: other ## 説明\n" + quietDecl},
			want:  agentrules.ErrUnknownName,
		},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := soundTree(t)
			writeTree(t, root, tc.files)
			var out bytes.Buffer

			require.ErrorIs(t, run([]string{"apply"}, root, &out), tc.want)
			assert.NotContains(t, out.String(), "✅")
			assert.NoFileExists(t, rulesPath(root))
			require.ErrorIs(t, run([]string{"check"}, root, &out), tc.want, "check も同じ誤りで落ちる")
			assert.NotContains(t, out.String(), "✅")
		})
	}
}

func Test_extraRules(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("生成物でない *.rules だけを返し、ほかのファイルとディレクトリは見ない", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{
				".codex/rules/a.rules": "", ".codex/rules/b.rules": "", ".codex/rules/c.txt": "", ".codex/rules/d.rules/x": "",
			})
			got, err := extraRules(root, map[string]string{".codex/rules/a.rules": ""})
			require.NoError(t, err)
			assert.Equal(t, []string{".codex/rules/b.rules"}, got)
		})

		t.Run("置き場が無ければ無い", func(t *testing.T) {
			t.Parallel()
			got, err := extraRules(t.TempDir(), nil)
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("置き場を読めなければ誤り", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{".codex/rules": "ファイル\n"})
			_, err := extraRules(root, nil)
			require.Error(t, err)
		})
	})
}

// generatedFiles は、木の settings.json と .codex/hooks.json と .codex/rules の下のすべてのファイルの、path から中身への map を返します。
func generatedFiles(t *testing.T, root string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	b, err := os.ReadFile(filepath.Join(root, agentrules.SettingsFile))
	require.NoError(t, err)
	out[agentrules.SettingsFile] = b
	b, err = os.ReadFile(filepath.Join(root, filepath.FromSlash(agentrules.CodexHooksFile)))
	require.NoError(t, err)
	out[agentrules.CodexHooksFile] = b
	entries, err := os.ReadDir(filepath.Join(root, ".codex", "rules"))
	require.NoError(t, err)
	for _, e := range entries {
		rel := ".codex/rules/" + e.Name()
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		require.NoError(t, err)
		out[rel] = b
	}

	return out
}

func Test_generate(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		gen, err := generate(soundTree(t))
		require.NoError(t, err)
		assert.Contains(t, gen.Files, agentrules.MakeTargetsFile)
		assert.Contains(t, gen.Files, agentrules.SettingsFile)
		assert.Positive(t, gen.Forbidden)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		root := soundTree(t)
		writeTree(t, root, map[string]string{".github/settings/branches.json": "{}\n"})
		_, err := generate(root)
		require.ErrorIs(t, err, branchdecl.ErrEmpty, "保護ブランチの宣言が空")
	})
}

func Test_check(t *testing.T) {
	t.Parallel()

	gen := agentrules.Output{Files: map[string]string{"a.txt": "A\n"}, Targets: 3, Forbidden: 1}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"a.txt": "A\n"})
		var out bytes.Buffer
		require.NoError(t, check(root, gen, []string{"a.txt"}, nil, &out))
		assert.Contains(t, out.String(), "生成物 1 個が宣言どおりです（make target 3 件のうち禁止 1 件）")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"a.txt": "B\n"})
		var out bytes.Buffer
		err := check(root, gen, []string{"a.txt"}, []string{".codex/rules/old.rules"}, &out)
		require.ErrorIs(t, err, errDrift)
		assert.Contains(t, err.Error(), ".codex/rules/old.rules、a.txt", "生成物でない rules と中身のずれをどちらも挙げる")
		assert.Empty(t, out.String())
	})
}

func Test_apply(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{".codex/rules/old.rules": "x\n"})
		gen := agentrules.Output{Files: map[string]string{"d/a.txt": "A\n"}, Targets: 2, Forbidden: 1}
		var out bytes.Buffer
		require.NoError(t, apply(root, gen, []string{"d/a.txt"}, []string{".codex/rules/old.rules"}, &out))
		got, err := os.ReadFile(filepath.Join(root, "d", "a.txt"))
		require.NoError(t, err)
		assert.Equal(t, "A\n", string(got), "ディレクトリを作って書く")
		assert.NoFileExists(t, filepath.Join(root, ".codex", "rules", "old.rules"), "生成物でない rules を消す")
		assert.Contains(t, out.String(), "生成物 1 個を書きました（make target 2 件のうち禁止 1 件）")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		gen := agentrules.Output{Files: map[string]string{"a.txt": "A\n"}}
		err := apply(root, gen, []string{"a.txt"}, []string{".codex/rules/missing.rules"}, &bytes.Buffer{})
		require.ErrorIs(t, err, os.ErrNotExist, "消す rules が無ければその誤り")
	})
}
