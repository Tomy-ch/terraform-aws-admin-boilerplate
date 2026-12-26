package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"scripts/lib/lintreport"
)

// composePart は、runner.mk のツールランナーの前置きと同じ形です（4行）。
const composePart = `HOST_GITHUB_TOKEN = GITHUB_TOKEN="$${GITHUB_TOKEN:-$$(gh auth token 2>/dev/null || true)}"
COMPOSE_RUN = RUNNER_UID=$$(id -u) RUNNER_GID=$$(id -g) RUNNER_GIT_COMMON_DIR="$$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null)" \
	$(HOST_GITHUB_TOKEN) \
	$(call RUN_SCRIPT_HOST_ARGS,toolchain/compose-run) run $(1)
`

// goodLauncher は、runner.mk の GitHub 用の前置きと同じ形です（3行）。
const goodLauncher = `RUN_SCRIPT_HOST_GITHUB = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; \
	if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; \
	elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; \
	find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
	$(or $(3),GITHUB_TOKEN)="$${$(or $(3),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" exec "$$d/$(notdir $(1))" $(2)'
`

const goodArgsLauncher = `RUN_SCRIPT_HOST_GITHUB_ARGS = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; \
	if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; \
	elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; \
	find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
	$(or $(2),GITHUB_TOKEN)="$${$(or $(2),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" exec "$$d/$(notdir $(1))" "$$@"' $(notdir $(1))
`

// plainRunScript と plainRunScriptHost は、runner.mk の token に触れない前置きと同じ形です。
const plainRunScript = `RUN_SCRIPT = $(GO_TOOL) sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_RUN_DIR); \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_RUN_DIR)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	if id=$$( (go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_RUN_DIR)/.run.$(notdir $(1)).$$id"; \
	if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; \
	elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; \
	find "$$PWD/$(SCRIPT_RUN_DIR)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
	exec "$$d/$(notdir $(1))" $(2)'
`

const plainRunScriptHost = `RUN_SCRIPT_HOST = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX"); \
	(go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
	if id=$$( (go tool buildid "$$d/$(notdir $(1))")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id"; \
	if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/$(notdir $(1))" "$$t/$(notdir $(1))"; then rmdir "$$d" || true; d="$$t"; fi; \
	elif touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; d="$$t"; fi; fi; \
	find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.$(notdir $(1)).*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
	exec "$$d/$(notdir $(1))" $(2)'
`

// plainHost は、token に触れないホストの前置きです（4行）。
const plainHost = `## コメントの GITHUB_TOKEN は読まない。
RUN_SCRIPT_HOST = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
	go -C scripts build -o "$$PWD/$(SCRIPT_BIN)/$(notdir $(1))" ./$(1); \
	exec "./$(SCRIPT_BIN)/$(notdir $(1))" $(2)'
`

// goodCompose は、docker-compose.yaml と同じ token の経路です。
const goodCompose = "services:\n" +
	"  go_tool_runner:\n" +
	"    build:\n" +
	"      context: .\n" +
	"      secrets:\n" +
	"        - github_token\n" +
	"    environment:\n" +
	"      HOME: /tmp\n" +
	"  other:\n" +
	"    image: x\n" +
	"secrets:\n" +
	"  # mise の解決を認証付きにするビルド時トークン。GITHUB_TOKEN はコメントなので読まない。\n" +
	"  github_token:\n" +
	"    environment: GITHUB_TOKEN\n"

// goodHostArgs は、runner.mk の、ビルドの環境から token を外すだけのホストの前置きと同じ形です。
const goodHostArgs = "RUN_SCRIPT_HOST_ARGS = sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \\\n" +
	"\td=$$(mktemp -d \"$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).tmp.XXXXXX\"); \\\n" +
	"\t(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o \"$$d/$(notdir $(1))\" ./$(1)) || { rc=$$?; rmdir \"$$d\" || true; exit $$rc; }; \\\n" +
	"\tif id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid \"$$d/$(notdir $(1))\")) && id=$$(printf \"%s\" \"$$id\" | sed \"s|/|_|g\") && [ -n \"$$id\" ]; then t=\"$$PWD/$(SCRIPT_BIN)/.run.$(notdir $(1)).$$id\"; \\\n" +
	"\tif mkdir \"$$t\" 2>/dev/null; then if mv -f \"$$d/$(notdir $(1))\" \"$$t/$(notdir $(1))\"; then rmdir \"$$d\" || true; d=\"$$t\"; fi; \\\n" +
	"\telif touch -c \"$$t\" 2>/dev/null || true; [ -x \"$$t/$(notdir $(1))\" ]; then rm -rf \"$$d\" || true; d=\"$$t\"; fi; fi; \\\n" +
	"\tfind \"$$PWD/$(SCRIPT_BIN)\" -maxdepth 1 -type d -name \".run.$(notdir $(1)).*\" ! -path \"$$d\" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \\\n" +
	"\texec \"$$d/$(notdir $(1))\" \"$$@\"' $(notdir $(1))\n"

const goodRunner = composePart + plainHost + goodLauncher + goodArgsLauncher + goodHostArgs

func writeFile(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	return path
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("決定4 の形なら、canary の後に通る", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			require.NoError(t, run([]string{"-runner", writeFile(t, "runner.mk", goodRunner), "-compose", writeFile(t, "c.yaml", goodCompose)}, &out))

			assert.Contains(t, out.String(), "✅ canary")
			assert.Contains(t, out.String(), "GitHub 用の前置き 2 件")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("runner.mk を読めなければ、違反なしと言わずに番兵で返す", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			err := run([]string{"-runner", filepath.Join(t.TempDir(), "missing.mk"), "-compose", writeFile(t, "c.yaml", goodCompose)}, &out)

			require.ErrorIs(t, err, errUnreadable)
			assert.NotContains(t, out.String(), "✅ runner-token-lint")
		})

		t.Run("compose を読めなければ、違反なしと言わずに番兵で返す", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			err := run([]string{"-runner", writeFile(t, "runner.mk", goodRunner), "-compose", filepath.Join(t.TempDir(), "missing.yaml")}, &out)

			require.ErrorIs(t, err, errUnreadable)
			assert.NotContains(t, out.String(), "✅ runner-token-lint")
		})

		// 不在だけでなく、在るのに読めない（ディレクトリ）ものも番兵で返す。読み取りの誤りを
		// 不在の時だけ拾う退行を落とす。
		t.Run("runner.mk のパスがディレクトリなら、番兵で返す", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			err := run([]string{"-runner", t.TempDir(), "-compose", writeFile(t, "c.yaml", goodCompose)}, &out)

			require.ErrorIs(t, err, errUnreadable)
			assert.NotContains(t, out.String(), "✅ runner-token-lint")
		})

		t.Run("compose のパスがディレクトリなら、番兵で返す", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			err := run([]string{"-runner", writeFile(t, "runner.mk", goodRunner), "-compose", t.TempDir()}, &out)

			require.ErrorIs(t, err, errUnreadable)
			assert.NotContains(t, out.String(), "✅ runner-token-lint")
		})

		t.Run("compose が YAML として読めなければ、番兵で返す", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			err := run([]string{"-runner", writeFile(t, "runner.mk", goodRunner), "-compose", writeFile(t, "c.yaml", "services: [")}, &out)

			require.ErrorIs(t, err, errUnreadable)
		})

		t.Run("空の runner.mk は、前置きが無いので落ちる", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			err := run([]string{"-runner", writeFile(t, "runner.mk", ""), "-compose", writeFile(t, "c.yaml", goodCompose)}, &out)

			require.ErrorIs(t, err, errFindings)
			assert.Contains(t, out.String(), "前置き RUN_SCRIPT_HOST_GITHUB が見つかりません")
			assert.Contains(t, out.String(), "前置き COMPOSE_RUN が見つかりません")
		})

		t.Run("unset を消した前置きは、違反として位置つきで報告する", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			body := composePart + plainHost + strings.Replace(goodLauncher, "(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && ", "(", 1) + goodArgsLauncher

			err := run([]string{"-runner", writeFile(t, "runner.mk", body), "-compose", writeFile(t, "c.yaml", goodCompose)}, &out)

			require.ErrorIs(t, err, errFindings)
			assert.Contains(t, out.String(), ":9  RUN_SCRIPT_HOST_GITHUB: ビルドと起動が決定4 の形ではありません")
		})

		t.Run("runner.mk と compose の両方の違反を、同じ報告に載せる", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			runner := goodRunner + "LEAK = GH_TOKEN=x\n"
			compose := strings.Replace(goodCompose, "HOME: /tmp", "HOME: /tmp\n      GH_TOKEN: x", 1)

			err := run([]string{"-runner", writeFile(t, "runner.mk", runner), "-compose", writeFile(t, "c.yaml", compose)}, &out)

			require.ErrorIs(t, err, errFindings)
			assert.Contains(t, out.String(), "❌ runner-token-lint: 2 件")
			assert.Contains(t, out.String(), ":33  LEAK は GitHub 用の前置きではないのに")
			assert.Contains(t, out.String(), ":9  services.go_tool_runner.environment の key GH_TOKEN が token の変数です")
		})

		t.Run("引数を読めなければ、検査せずに返す", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer

			err := run([]string{"-unknown"}, &out)

			require.Error(t, err)
			assert.NotContains(t, out.String(), "canary")
		})
	})
}

func Test_readDefs(t *testing.T) {
	t.Parallel()

	t.Run("行の継続をつなぎ、定義が始まる行を持つ", func(t *testing.T) {
		t.Parallel()

		defs := readDefs("A := 1\n# B = コメント GITHUB_TOKEN\nC = x \\\n\ty\n\trecipe\nD ?= z\n")

		require.Len(t, defs, 3)
		assert.Equal(t, def{name: "A", value: "1", line: 1}, defs[0])
		assert.Equal(t, def{name: "C", value: "x  y", line: 3}, defs[1])
		assert.Equal(t, def{name: "D", value: "z", line: 6}, defs[2])
	})

	t.Run("define の本文を値として読む", func(t *testing.T) {
		t.Parallel()

		defs := readDefs("define TOKENED\n\tGITHUB_TOKEN=x\nendef\nE = 1\n")

		require.Len(t, defs, 2)
		assert.Equal(t, "TOKENED", defs[0].name)
		assert.Equal(t, "\tGITHUB_TOKEN=x", defs[0].value)
		assert.Equal(t, "E", defs[1].name)
	})

	t.Run("最後の行が継続で終わっても、そこまでを1つの定義として読む", func(t *testing.T) {
		t.Parallel()

		defs := readDefs("F = a \\")

		require.Len(t, defs, 1)
		assert.Equal(t, "F", defs[0].name)
	})

	t.Run("空なら定義は0件", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, readDefs(""))
	})

	t.Run("override と export の付いた代入も、定義として読む", func(t *testing.T) {
		t.Parallel()

		defs := readDefs("override G = 1\nexport override H := 2\n")

		require.Len(t, defs, 2)
		assert.Equal(t, def{name: "G", value: "1", line: 1}, defs[0])
		assert.Equal(t, def{name: "H", value: "2", line: 2}, defs[1])
	})

	t.Run("定義として読めない行が token に触れていれば、名前の空の定義として返す", func(t *testing.T) {
		t.Parallel()

		defs := readDefs("ifeq ($(GH_TOKEN),)\nendif\nrule:\n\tGITHUB_TOKEN=x tool\n\techo ok\n")

		require.Len(t, defs, 2)
		assert.Equal(t, def{value: "ifeq ($(GH_TOKEN),)", line: 1}, defs[0])
		assert.Equal(t, def{value: "\tGITHUB_TOKEN=x tool", line: 4}, defs[1])
	})
}

func Test_judge(t *testing.T) {
	t.Parallel()

	t.Run("決定4 の形なら違反は0件", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, judge("r.mk", readDefs(goodRunner)))
	})

	t.Run("GitHub 用の前置きが1つ欠けたら、その名前を挙げる", func(t *testing.T) {
		t.Parallel()

		got := judge("r.mk", readDefs(composePart+plainHost+goodLauncher+goodHostArgs))

		assert.Equal(t, []lintreport.Finding{{File: "r.mk", Line: 1, Message: "前置き RUN_SCRIPT_HOST_GITHUB_ARGS が見つかりません"}}, got)
	})

	t.Run("ほかの変数が token の変数に触れたら、その変数を挙げる", func(t *testing.T) {
		t.Parallel()

		got := judge("r.mk", readDefs(goodRunner+"LEAK = GH_TOKEN=$$(gh auth token) $(GO_TOOL)\n"))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "LEAK は GitHub 用の前置きではないのに")
		assert.Equal(t, 33, got[0].Line)
	})

	t.Run("export で token の変数そのものを定義したら落とす", func(t *testing.T) {
		t.Parallel()

		got := judge("r.mk", readDefs(goodRunner+"export GITHUB_TOKEN = $(OTHER_SECRET)\n"))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "変数 GITHUB_TOKEN は token の変数そのものです")
	})

	t.Run("token の変数 GH_TOKEN そのものを定義したら落とす", func(t *testing.T) {
		t.Parallel()

		got := judge("r.mk", readDefs(goodRunner+"export GH_TOKEN = $(OTHER_SECRET)\n"))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "変数 GH_TOKEN は token の変数そのものです")
	})

	t.Run("HOST_GITHUB_TOKEN が欠けたら、その名前を挙げる", func(t *testing.T) {
		t.Parallel()

		got := judge("r.mk", readDefs(strings.TrimPrefix(goodRunner, composePart[:strings.Index(composePart, "\n")+1])))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "前置き HOST_GITHUB_TOKEN が見つかりません")
	})

	t.Run("override で上書きした定義も判定する", func(t *testing.T) {
		t.Parallel()

		got := judge("r.mk", readDefs(goodRunner+"override RUN_SCRIPT_HOST = GH_TOKEN=x sh -c y\n"))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "RUN_SCRIPT_HOST は GitHub 用の前置きではないのに")
	})

	t.Run("定義として読めない行が token に触れたら落とす", func(t *testing.T) {
		t.Parallel()

		got := judge("r.mk", readDefs(goodRunner+"ifneq ($(GH_TOKEN),)\nendif\n"))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "変数の定義として読めない行が token の変数に触れています")
	})

	t.Run("HOST_GITHUB_TOKEN の形が崩れたら落とす", func(t *testing.T) {
		t.Parallel()

		body := strings.Replace(goodRunner, `HOST_GITHUB_TOKEN = GITHUB_TOKEN="`, `HOST_GITHUB_TOKEN = GH_TOKEN="`, 1)

		got := judge("r.mk", readDefs(body))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "HOST_GITHUB_TOKEN: 値が ")
	})

	// ビルドの環境から token を外すだけの前置きは token を渡さないので通す（RUN_SCRIPT_HOST_ARGS の形）。
	hostArgs := goodHostArgs

	for _, name := range []string{"RUN_SCRIPT", "RUN_SCRIPT_HOST"} {
		t.Run(name+" は token に触れないので通す", func(t *testing.T) {
			t.Parallel()

			body := map[string]string{"RUN_SCRIPT": plainRunScript, "RUN_SCRIPT_HOST": plainRunScriptHost}[name]
			assert.Empty(t, judge("r.mk", readDefs(goodRunner+body)))
		})

		t.Run(name+" の道具の直前に token を代入したら落とす", func(t *testing.T) {
			t.Parallel()

			body := map[string]string{"RUN_SCRIPT": plainRunScript, "RUN_SCRIPT_HOST": plainRunScriptHost}[name]
			got := judge("r.mk", readDefs(goodRunner+strings.Replace(body, `exec "$$d/$(notdir $(1))"`, `GH_TOKEN="$$(gh auth token)" exec "$$d/$(notdir $(1))"`, 1)))
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Message, name+" は GitHub 用の前置きではないのに")
		})
	}

	t.Run("RUN_SCRIPT_HOST_ARGS が、決めた形でビルドの unset で token を外すだけなら通す", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, judge("r.mk", readDefs(goodRunner+hostArgs)))
	})

	t.Run("同じ unset の形でも、RUN_SCRIPT_HOST_ARGS でない前置きなら落とす", func(t *testing.T) {
		t.Parallel()

		got := judge("r.mk", readDefs(goodRunner+strings.Replace(hostArgs, "RUN_SCRIPT_HOST_ARGS", "RUN_SCRIPT_OTHER", 1)))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "RUN_SCRIPT_OTHER は GitHub 用の前置きではないのに")
	})

	t.Run("実行されない文字列の中に unset を置いても、例外にしない", func(t *testing.T) {
		t.Parallel()

		body := goodRunner + "RUN_SCRIPT_HOST_ARGS = sh -c ': \"(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS; go -C scripts build)\"; go -C scripts build -o x ./$(1); exec ./x'\n"

		got := judge("r.mk", readDefs(body))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "RUN_SCRIPT_HOST_ARGS は GitHub 用の前置きではないのに")
	})

	t.Run("ビルドの直前の unset を2つ置いたら落とす", func(t *testing.T) {
		t.Parallel()

		body := goodRunner + strings.Replace(hostArgs, "exec ", "(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS; go -C scripts build -o y ./y); exec ", 1)

		got := judge("r.mk", readDefs(body))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "RUN_SCRIPT_HOST_ARGS は GitHub 用の前置きではないのに")
	})

	t.Run("ほかのホストの前置きが、unset に加えて token を渡したら落とす", func(t *testing.T) {
		t.Parallel()

		body := goodRunner + "RUN_SCRIPT_HOST_ARGS = sh -c '(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS; go -C scripts build -o x ./$(1)); GH_TOKEN=x exec ./x'\n"

		got := judge("r.mk", readDefs(body))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "RUN_SCRIPT_HOST_ARGS は GitHub 用の前置きではないのに")
	})

	t.Run("ほかのホストの前置きが、unset をビルドから離したら落とす", func(t *testing.T) {
		t.Parallel()

		body := goodRunner + "RUN_SCRIPT_HOST_ARGS = sh -c '(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS; true); go -C scripts build -o x ./$(1); exec ./x'\n"

		got := judge("r.mk", readDefs(body))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "RUN_SCRIPT_HOST_ARGS は GitHub 用の前置きではないのに")
	})

	t.Run("ほかのホストの前置きが、unset を2回置いたら落とす", func(t *testing.T) {
		t.Parallel()

		body := goodRunner + "RUN_SCRIPT_HOST_ARGS = sh -c '(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS; go -C scripts build -o x ./$(1)); (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS; true); exec ./x'\n"

		got := judge("r.mk", readDefs(body))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "RUN_SCRIPT_HOST_ARGS は GitHub 用の前置きではないのに")
	})

	t.Run("ほかのホストの前置きの unset の字面が違えば、token に触れたとして落とす", func(t *testing.T) {
		t.Parallel()

		body := goodRunner + "RUN_SCRIPT_HOST_ARGS = sh -c '(unset GH_TOKEN; go -C scripts build -o x ./$(1)); exec ./x'\n"

		got := judge("r.mk", readDefs(body))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "RUN_SCRIPT_HOST_ARGS は GitHub 用の前置きではないのに")
	})

	t.Run("ほかの変数が HOST_GITHUB_TOKEN を参照したら、その変数を挙げる", func(t *testing.T) {
		t.Parallel()

		got := judge("r.mk", readDefs(goodRunner+"OTHER = $(HOST_GITHUB_TOKEN) sh -c x\n"))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "OTHER は GitHub 用の前置きではないのに")
	})

	t.Run("ツールランナーの前置きが HOST_GITHUB_TOKEN を通さずに token に触れたら落とす", func(t *testing.T) {
		t.Parallel()

		body := strings.Replace(goodRunner, "\t$(HOST_GITHUB_TOKEN) \\", "\tGH_TOKEN=\"$$(gh auth token)\" \\", 1)

		got := judge("r.mk", readDefs(body))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "COMPOSE_RUN: $(HOST_GITHUB_TOKEN) がちょうど1回ではありません（0 回）")
	})

	t.Run("ツールランナーの前置きが HOST_GITHUB_TOKEN に加えて token に触れても落とす", func(t *testing.T) {
		t.Parallel()

		body := strings.Replace(goodRunner, "\t$(HOST_GITHUB_TOKEN) \\", "\t$(HOST_GITHUB_TOKEN) GH_TOKEN=x \\", 1)

		got := judge("r.mk", readDefs(body))

		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "COMPOSE_RUN: token の受け渡しが決定4 の形ではありません")
	})
}

func Test_joinContinued(t *testing.T) {
	t.Parallel()

	t.Run("行末の継続をつなぎ、最後の行の添字を返す", func(t *testing.T) {
		t.Parallel()

		got, last := joinContinued([]string{"A = x \\", "\ty \\", "  z", "B = 1"}, 0)

		assert.Equal(t, "A = x  y  z", got)
		assert.Equal(t, 2, last)
	})

	t.Run("継続が最後の行まで届けば、最後の行もつなぐ", func(t *testing.T) {
		t.Parallel()

		got, last := joinContinued([]string{"A = x \\", "y"}, 0)

		assert.Equal(t, "A = x  y", got)
		assert.Equal(t, 1, last)
	})

	t.Run("継続の無い行はそのまま返し、添字を進めない", func(t *testing.T) {
		t.Parallel()

		got, last := joinContinued([]string{"A = 1  ", "B = 2"}, 0)

		assert.Equal(t, "A = 1", got)
		assert.Equal(t, 0, last)
	})

	t.Run("最後の行が継続で終われば、そこで止める", func(t *testing.T) {
		t.Parallel()

		got, last := joinContinued([]string{"A = 1 \\"}, 0)

		assert.Equal(t, `A = 1 \`, got)
		assert.Equal(t, 0, last)
	})
}

func Test_defineBody(t *testing.T) {
	t.Parallel()

	t.Run("endef までの本文と、endef の行の添字を返す", func(t *testing.T) {
		t.Parallel()

		got, last := defineBody([]string{"define X", "\ta", "\tb", "  endef", "Y = 1"}, 0)

		assert.Equal(t, "\ta\n\tb", got)
		assert.Equal(t, 3, last)
	})

	t.Run("開始の添字が0でなくても、endef の行の添字を lines の中の位置で返す", func(t *testing.T) {
		t.Parallel()

		got, last := defineBody([]string{"P = 0", "define X", "\ta", "\tb", "endef"}, 1)

		assert.Equal(t, "\ta\n\tb", got)
		assert.Equal(t, 4, last)
	})

	t.Run("本文が空なら空の値を返す", func(t *testing.T) {
		t.Parallel()

		got, last := defineBody([]string{"define X", "endef"}, 0)

		assert.Empty(t, got)
		assert.Equal(t, 1, last)
	})

	t.Run("endef が無ければ末尾までを本文とし、末尾の次の添字を返す", func(t *testing.T) {
		t.Parallel()

		got, last := defineBody([]string{"define X", "a", "b"}, 0)

		assert.Equal(t, "a\nb", got)
		assert.Equal(t, 3, last)
	})
}

func Test_readAssignment(t *testing.T) {
	t.Parallel()

	t.Run("代入なら名前と値と行を返す", func(t *testing.T) {
		t.Parallel()

		got, ok := readAssignment("export override A ::= x y", 7)

		require.True(t, ok)
		assert.Equal(t, def{name: "A", value: "x y", line: 7}, got)
	})

	t.Run("代入として読めない行が token に触れていれば、名前の空の定義として返す", func(t *testing.T) {
		t.Parallel()

		got, ok := readAssignment("ifeq ($(GH_TOKEN),)", 3)

		require.True(t, ok)
		assert.Equal(t, def{value: "ifeq ($(GH_TOKEN),)", line: 3}, got)
	})

	t.Run("修飾の付いた行が代入として読めなければ、修飾を外す前の行の全文を値に残す", func(t *testing.T) {
		t.Parallel()

		got, ok := readAssignment("export GH_TOKEN", 3)

		require.True(t, ok)
		assert.Equal(t, def{value: "export GH_TOKEN", line: 3}, got)
	})

	t.Run("代入として読めず token にも触れない行は返さない", func(t *testing.T) {
		t.Parallel()

		got, ok := readAssignment("rule: dep", 3)

		assert.False(t, ok)
		assert.Equal(t, def{}, got)
	})
}

func Test_stripModifiers(t *testing.T) {
	t.Parallel()

	cases := map[string]struct{ in, want string }{
		"修飾が無ければそのまま返す": {"A = 1", "A = 1"},
		"override を外す":  {"override A = 1", "A = 1"},
		"export を外す":    {"export A = 1", "A = 1"},
		"重なった修飾を順を問わず外し、間の空白も詰める": {"export   override  export A = 1", "A = 1"},
		"語の一部の override は外さない":    {"overrideA = 1", "overrideA = 1"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, stripModifiers(c.in))
		})
	}
}

func Test_unreadableDef(t *testing.T) {
	t.Parallel()

	t.Run("token に触れる行は、名前の空の定義として返す", func(t *testing.T) {
		t.Parallel()

		got, ok := unreadableDef("\tgh  auth token", 4)

		require.True(t, ok)
		assert.Equal(t, def{value: "\tgh  auth token", line: 4}, got)
	})

	t.Run("token に触れない行は返さない", func(t *testing.T) {
		t.Parallel()

		got, ok := unreadableDef("\techo ok", 4)

		assert.False(t, ok)
		assert.Equal(t, def{}, got)
	})
}

func Test_missingLaunchers(t *testing.T) {
	t.Parallel()

	t.Run("すべて在れば空", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, missingLaunchers(readDefs(goodRunner)))
	})

	t.Run("定義が0件なら、求める前置きをすべて順に挙げる", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{"RUN_SCRIPT_HOST_GITHUB", "RUN_SCRIPT_HOST_GITHUB_ARGS", "COMPOSE_RUN", "HOST_GITHUB_TOKEN", "RUN_SCRIPT_HOST_ARGS"}, missingLaunchers(nil))
	})

	t.Run("名前の空の定義は前置きに数えない", func(t *testing.T) {
		t.Parallel()

		defs := append(readDefs(composePart+goodLauncher), def{value: "RUN_SCRIPT_HOST_GITHUB_ARGS GH_TOKEN", line: 9})

		assert.Equal(t, []string{"RUN_SCRIPT_HOST_GITHUB_ARGS", "RUN_SCRIPT_HOST_ARGS"}, missingLaunchers(defs))
	})
}

func Test_judgeDef(t *testing.T) {
	t.Parallel()

	defsByName := map[string]def{}
	for _, d := range readDefs(goodRunner) {
		defsByName[d.name] = d
	}

	t.Run("決めた形の前置きと、token に触れない変数は理由なし", func(t *testing.T) {
		t.Parallel()

		for _, name := range []string{"RUN_SCRIPT_HOST_GITHUB", "RUN_SCRIPT_HOST_GITHUB_ARGS", "COMPOSE_RUN", "HOST_GITHUB_TOKEN", "RUN_SCRIPT_HOST"} {
			d, ok := defsByName[name]
			require.True(t, ok, name)
			assert.Nil(t, judgeDef(d), name)
		}
	})

	t.Run("RUN_SCRIPT_HOST_ARGS が決めた値の全体と一致すれば理由なし", func(t *testing.T) {
		t.Parallel()

		assert.Nil(t, judgeDef(def{name: "RUN_SCRIPT_HOST_ARGS", value: hostUnsetValues["RUN_SCRIPT_HOST_ARGS"]}))
	})

	cases := map[string]struct {
		d    def
		want []string
	}{
		"名前の空の定義": {
			def{value: "ifeq ($(GH_TOKEN),)"},
			[]string{"変数の定義として読めない行が token の変数に触れています"},
		},
		"GITHUB_TOKEN そのものの定義": {
			def{name: "GITHUB_TOKEN", value: "x"},
			[]string{"変数 GITHUB_TOKEN は token の変数そのものです。make の変数として定義しないでください"},
		},
		"GH_TOKEN そのものの定義": {
			def{name: "GH_TOKEN", value: "x"},
			[]string{"変数 GH_TOKEN は token の変数そのものです。make の変数として定義しないでください"},
		},
		"GitHub 用の前置きの形が崩れたら、名前を頭に付けた理由": {
			def{name: "RUN_SCRIPT_HOST_GITHUB", value: "x"},
			[]string{"RUN_SCRIPT_HOST_GITHUB: 道具のビルド（go -C scripts build）がちょうど1回ではありません（0 回）"},
		},
		"HOST_GITHUB_TOKEN の形が崩れたら、名前を頭に付けた理由": {
			def{name: "HOST_GITHUB_TOKEN", value: "x"},
			[]string{"HOST_GITHUB_TOKEN: 値が " + hostGitHubValue + " ではありません"},
		},
		"COMPOSE_RUN の形が崩れたら、名前を頭に付けた理由": {
			def{name: "COMPOSE_RUN", value: "x"},
			[]string{"COMPOSE_RUN: $(HOST_GITHUB_TOKEN) がちょうど1回ではありません（0 回）"},
		},
		"RUN_SCRIPT_HOST_ARGS が決めた値と違い token に触れれば、ほかの変数と同じに落とす": {
			def{name: "RUN_SCRIPT_HOST_ARGS", value: "(unset GH_TOKEN; x)"},
			[]string{"RUN_SCRIPT_HOST_ARGS は GitHub 用の前置きではないのに token の変数に触れています。token を渡すなら githubLaunchers に足し、同じ形にしてください"},
		},
		"RUN_SCRIPT_HOST_ARGS が token の unset ごと外されたら、COMPOSE_RUN が token を渡すビルドとして落とす": {
			def{name: "RUN_SCRIPT_HOST_ARGS", value: strings.ReplaceAll(hostUnsetValues["RUN_SCRIPT_HOST_ARGS"], buildUnset, "(")},
			[]string{"RUN_SCRIPT_HOST_ARGS: COMPOSE_RUN が token を渡したまま起動するので、ビルドの前に token を外す形でなければなりません。期待する値: " + hostUnsetValues["RUN_SCRIPT_HOST_ARGS"]},
		},
		"ほかの変数が token に触れる": {
			def{name: "LEAK", value: "gh auth token"},
			[]string{"LEAK は GitHub 用の前置きではないのに token の変数に触れています。token を渡すなら githubLaunchers に足し、同じ形にしてください"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, judgeDef(c.d))
		})
	}
}

func Test_isHostUnset(t *testing.T) {
	t.Parallel()

	want := hostUnsetValues["RUN_SCRIPT_HOST_ARGS"]
	cases := map[string]struct {
		d    def
		want bool
	}{
		"決めた値の全体と一致する":          {def{name: "RUN_SCRIPT_HOST_ARGS", value: want}, true},
		"空白の並びと前後の空白が違っても一致とする": {def{name: "RUN_SCRIPT_HOST_ARGS", value: "  " + strings.ReplaceAll(want, " ", " \t ") + "\n"}, true},
		"値が1字違えば一致としない":         {def{name: "RUN_SCRIPT_HOST_ARGS", value: want + "x"}, false},
		"同じ値でも一覧に無い名前なら一致としない":  {def{name: "RUN_SCRIPT_OTHER", value: want}, false},
		"一覧に無い名前で値が空でも一致としない":   {def{name: "RUN_SCRIPT_OTHER"}, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, isHostUnset(c.d))
		})
	}
}

func Test_prefixed(t *testing.T) {
	t.Parallel()

	t.Run("空でない理由それぞれの頭に名前を付ける", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{"N: a", "N: b %s"}, prefixed("N", "a", "", "b %s"))
	})

	t.Run("理由がすべて空なら nil", func(t *testing.T) {
		t.Parallel()

		assert.Nil(t, prefixed("N", ""))
		assert.Nil(t, prefixed("N"))
	})
}

func Test_checkGitHubLauncher(t *testing.T) {
	t.Parallel()

	value := readDefs(goodLauncher)[0].value
	argsValue := readDefs(goodArgsLauncher)[0].value

	t.Run("決定4 の形なら、引数の番号が 3 でも 2 でも違反は無い", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, checkGitHubLauncher("RUN_SCRIPT_HOST_GITHUB", value))
		assert.Empty(t, checkGitHubLauncher("RUN_SCRIPT_HOST_GITHUB_ARGS", argsValue))
	})

	const notShape = "ビルドと起動が決定4 の形ではありません"
	tests := map[string]struct {
		from, to string
		want     string
	}{
		"起動の前に実行の跡を出す": {
			from: `set -eu;`, to: `set -eux;`, want: notShape,
		},
		"token の代入と起動の間に別のコマンドを挟む": {
			from: `}" exec "$$d/`, to: `}"; echo; exec "$$d/`, want: notShape,
		},
		"引数の番号を ARGS 版のものに取り違える": {
			from: `$(or $(3),GITHUB_TOKEN)="$${$(or $(3),`, to: `$(or $(2),GITHUB_TOKEN)="$${$(or $(2),`, want: notShape,
		},
		"ビルドが無い": {
			from: `go -C scripts build`, to: `true`, want: "ちょうど1回ではありません（0 回）",
		},
		"ビルドが2回": {
			from: `set -eu;`, to: `set -eu; go -C scripts build -o y ./y;`, want: "ちょうど1回ではありません（2 回）",
		},
		"ただ1つのビルドが subshell の外": {
			from: `MFLAGS && go -C scripts build -o "$$d/$(notdir $(1))" ./$(1))`, to: `MFLAGS && true); go -C scripts build -o "$$d/$(notdir $(1))" ./$(1)`, want: notShape,
		},
		"unset が落ちてもビルドへ進む": {
			from: `MFLAGS && go -C`, to: `MFLAGS; go -C`, want: notShape,
		},
		"ビルドの終了コードを捨てる": {
			from: `exit $$rc;`, to: `exit 1;`, want: notShape,
		},
		"起動の直前に token の代入が無い": {
			from: `$(or $(3),GITHUB_TOKEN)="$${$(or $(3),GITHUB_TOKEN):-$$(gh auth token 2>/dev/null || true)}" exec`, to: `exec`, want: notShape,
		},
		"token を別の変数へ代入する": {
			from: `$(or $(3),GITHUB_TOKEN)="$${`, to: `OTHER="$${`, want: notShape,
		},
		"起動する道具がビルドした道具と違う": {
			from: `exec "$$d/$(notdir $(1))"`, to: `exec "./other"`, want: notShape,
		},
		"起動する道具の名前に続きがある": {
			from: `exec "$$d/$(notdir $(1))"`, to: `exec "$$d/$(notdir $(1))".old`, want: notShape,
		},
		"ビルドの出力先が起動する道具と違う": {
			from: `-o "$$d/$(notdir $(1))"`, to: `-o "$(SCRIPT_BIN)/$(notdir $(1))"`, want: notShape,
		},
		"共有の tmp/bin の道具を起動する": {
			from: `exec "$$d/$(notdir $(1))"`, to: `exec "./$(SCRIPT_BIN)/$(notdir $(1))"`, want: notShape,
		},
		"置いた binary を書き換える": {
			from: `if mkdir "$$t" 2>/dev/null; then`, to: `if mkdir -p "$$t" 2>/dev/null; then`, want: notShape,
		},
		"置く先が build ID で決まらない": {
			from: `go tool buildid "$$d/$(notdir $(1))"`, to: `date`, want: notShape,
		},
		"build ID が空でも置く": {
			from: ` && [ -n "$$id" ]`, to: ``, want: notShape,
		},
		"古いディレクトリを接頭辞で絞らずに消す": {
			from: `-name ".run.$(notdir $(1)).*"`, to: `-name ".run.*"`, want: notShape,
		},
		"経過時間で絞らずに消す": {
			from: ` -mmin +60`, to: ``, want: notShape,
		},
		"起動するディレクトリも消す": {
			from: ` ! -path "$$d"`, to: ``, want: notShape,
		},
		"使ったディレクトリを新しくしない": {
			from: `touch -c "$$t" 2>/dev/null || true; `, to: ``, want: notShape,
		},
		"消されたディレクトリの名前で空のファイルを作る": {
			from: `touch -c "$$t"`, to: `touch "$$t"`, want: notShape,
		},
		"新しくする前に起動できるかを確かめる": {
			from: `touch -c "$$t" 2>/dev/null || true; [ -x "$$t/$(notdir $(1))" ]; then rm -rf "$$d" || true; `,
			to:   `[ -x "$$t/$(notdir $(1))" ]; then touch -c "$$t" 2>/dev/null || true; rm -rf "$$d" || true; `, want: notShape,
		},
		"build の前に token を export する": {
			from: `set -eu;`, to: `set -eu; export GITHUB_TOKEN="$$(gh auth token)";`, want: notShape,
		},
		"起動の後に引数を足す": {
			from: `exec "$$d/$(notdir $(1))" $(2)`, to: `exec "$$d/$(notdir $(1))" $(2) "$$GH_TOKEN"`, want: notShape,
		},
		"ビルドの unset が GITHUB_TOKEN を外さない": {
			from: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build`, to: `unset GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build`, want: notShape,
		},
		"ビルドの unset が GH_TOKEN を外さない": {
			from: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build`, to: `unset GITHUB_TOKEN MAKEFLAGS MFLAGS && go -C scripts build`, want: notShape,
		},
		"ビルドの unset が MAKEFLAGS を外さない": {
			from: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build`, to: `unset GITHUB_TOKEN GH_TOKEN MFLAGS && go -C scripts build`, want: notShape,
		},
		"ビルドの unset が MFLAGS を外さない": {
			from: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build`, to: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS && go -C scripts build`, want: notShape,
		},
		"build ID の読み取りの unset が GITHUB_TOKEN を外さない": {
			from: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid`, to: `unset GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid`, want: notShape,
		},
		"build ID の読み取りの unset が GH_TOKEN を外さない": {
			from: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid`, to: `unset GITHUB_TOKEN MAKEFLAGS MFLAGS && go tool buildid`, want: notShape,
		},
		"build ID の読み取りの unset が MAKEFLAGS を外さない": {
			from: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid`, to: `unset GITHUB_TOKEN GH_TOKEN MFLAGS && go tool buildid`, want: notShape,
		},
		"build ID の読み取りの unset が MFLAGS を外さない": {
			from: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid`, to: `unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS && go tool buildid`, want: notShape,
		},
	}

	for name, tt := range tests {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()
			require.Contains(t, value, tt.from, "fixture の置き換え元が無い")

			got := checkGitHubLauncher("RUN_SCRIPT_HOST_GITHUB", strings.Replace(value, tt.from, tt.to, 1))

			require.Len(t, got, 1)
			assert.Contains(t, got[0], tt.want)
		})
	}

	t.Run("行の継続の空白が違っても、同じ形として読む", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, checkGitHubLauncher("RUN_SCRIPT_HOST_GITHUB", strings.ReplaceAll(value, " ", "  ")))
	})
}

func Test_tokenRefs(t *testing.T) {
	t.Parallel()

	t.Run("3つの印の位置を昇順で返す", func(t *testing.T) {
		t.Parallel()

		v := "GH_TOKEN x gh auth token y GITHUB_TOKEN GITHUB_TOKEN"

		assert.Equal(t, []int{0, 11, 27, 40}, tokenRefs(v))
	})

	t.Run("gh auth token の語の間の空白が多くても拾う", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []int{2}, tokenRefs("x gh  auth\ttoken"))
	})

	t.Run("印が無ければ空", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, tokenRefs("RUN_SCRIPT = go build"))
	})
}

func Test_checkHostToken(t *testing.T) {
	t.Parallel()

	t.Run("決められた形なら通る", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, checkHostToken(`GITHUB_TOKEN="$${GITHUB_TOKEN:-$$(gh auth token 2>/dev/null || true)}"`))
	})

	tests := map[string]string{
		"GITHUB_TOKEN 以外への代入": `OTHER="$${GITHUB_TOKEN:-$$(gh auth token 2>/dev/null || true)}"`,
		"代入が2つ":               `GITHUB_TOKEN="$${GITHUB_TOKEN:-$$(gh auth token 2>/dev/null || true)}" OTHER="y"`,
		"右辺で別のコマンドを起動する":      `GITHUB_TOKEN="$$(cat secret)"`,
		"GH_TOKEN から取る":       `GITHUB_TOKEN="$${GH_TOKEN}"`,
	}
	for name, v := range tests {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()

			assert.Contains(t, checkHostToken(v), "ではありません")
		})
	}
}

func Test_checkComposeLauncher(t *testing.T) {
	t.Parallel()

	value := strings.TrimSpace(spaces.ReplaceAllString(readDefs(composePart)[1].value, " "))

	t.Run("決められた形なら、行の継続の空白が違っても通る", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, checkComposeLauncher(value))
		assert.Empty(t, checkComposeLauncher(strings.ReplaceAll(value, " ", "  ")))
	})

	const notShape = "token の受け渡しが決定4 の形ではありません"
	tests := map[string]struct{ from, to, want string }{
		"参照が無い":             {from: "$(HOST_GITHUB_TOKEN) ", to: "", want: "ちょうど1回ではありません（0 回）"},
		"参照が2回":             {from: "$(HOST_GITHUB_TOKEN) ", to: "$(HOST_GITHUB_TOKEN) $(HOST_GITHUB_TOKEN) ", want: "ちょうど1回ではありません（2 回）"},
		"直に token に触れる":     {from: " $(call", to: " GH_TOKEN=x $(call", want: notShape},
		"参照が別のコマンドの引数":      {from: "RUNNER_UID=", to: "echo RUNNER_UID=", want: notShape},
		"代入だけの文の後に道具を起動する":  {from: "$(HOST_GITHUB_TOKEN) $(call", to: "$(HOST_GITHUB_TOKEN); $(call", want: notShape},
		"token を外す前置きを替える":  {from: "RUN_SCRIPT_HOST_ARGS,", to: "RUN_SCRIPT_HOST,", want: notShape},
		"run のサブコマンドを外す":    {from: " run $(1)", to: " $(1)", want: notShape},
		"ほかのサブコマンドを起動する":    {from: " run $(1)", to: " check-build $(1)", want: notShape},
		"前の形の引数で起動する":       {from: " run $(1)", to: ` -lock "$(CURDIR)/tmp/compose-build.lock" $(1)`, want: notShape},
		"知らない引数を足す":         {from: " run $(1)", to: ` run -lock "$(CURDIR)/tmp/compose-build.lock" $(1)`, want: notShape},
		"make の参照で区切りを変えうる": {from: "RUNNER_UID=", to: "RUNNER_UID=${OTHER} ", want: notShape},
	}
	for name, tt := range tests {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()
			require.Contains(t, value, tt.from, "fixture の置き換え元が無い")

			assert.Contains(t, checkComposeLauncher(strings.Replace(value, tt.from, tt.to, 1)), tt.want)
		})
	}
}

func Test_resolve(t *testing.T) {
	t.Parallel()

	t.Run("alias をたどり、alias でなければそのまま返す", func(t *testing.T) {
		t.Parallel()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte("a: &x 1\nb: *x\n"), &doc))
		m := doc.Content[0]

		assert.Equal(t, "1", resolve(m.Content[3]).Value)
		assert.Same(t, m.Content[1], resolve(m.Content[1]))
		assert.Nil(t, resolve(nil))
	})
}

func Test_judgeCompose(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("token がトップレベルの secrets の environment にだけあれば違反は0件", func(t *testing.T) {
			t.Parallel()

			got, err := judgeCompose("c.yaml", []byte(goodCompose))

			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("引用符付きの文字列の key \"<<\" はマージキーとして扱わない", func(t *testing.T) {
		t.Parallel()
		compose := strings.Replace(goodCompose, "  other:\n    image: x", "  other:\n    image: x\n    labels:\n      \"<<\": v", 1)

		got, err := judgeCompose("c.yaml", []byte(compose))

		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("token を持たない secret は、実行時に渡しても違反にしない", func(t *testing.T) {
		t.Parallel()
		compose := strings.Replace(goodCompose, "  other:\n    image: x", "  other:\n    image: x\n    secrets: [plain]", 1) + "  plain:\n    file: ./plain.txt\n"

		got, err := judgeCompose("c.yaml", []byte(compose))

		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			from, to string
			want     string
		}{
			"service の environment の key に token を足す": {
				from: "HOME: /tmp", to: "HOME: /tmp\n      GITHUB_TOKEN: x", want: "services.go_tool_runner.environment の key GITHUB_TOKEN",
			},
			"service の environment の値で token を参照する": {
				from: "HOME: /tmp", to: "HOME: /tmp\n      TOKEN: ${GH_TOKEN}", want: "services.go_tool_runner.environment.TOKEN が token の変数",
			},
			"service の environment を list で書いて token を渡す": {
				from: "    environment:\n      HOME: /tmp", to: "    environment:\n      - GITHUB_TOKEN", want: "services.go_tool_runner.environment が token の変数",
			},
			"secrets を経ずに build 引数で渡す": {
				from: "      secrets:\n        - github_token", to: "      args:\n        TOKEN: ${GITHUB_TOKEN}", want: "services.go_tool_runner.build.args.TOKEN",
			},
			"secrets の別の欄に token を書く": {
				from: "    environment: GITHUB_TOKEN", to: "    file: GITHUB_TOKEN", want: "secrets.github_token.file が token の変数",
			},
			"env_file を置く": {
				from: "  other:\n    image: x", to: "  other:\n    image: x\n    env_file: .env", want: "services.other に env_file があります",
			},
			"トップレベルの secrets 以外の environment に token を書く": {
				from: "secrets:\n  # mise", to: "x-other:\n  name:\n    environment: GITHUB_TOKEN\nsecrets:\n  # mise", want: "x-other.name.environment が token の変数",
			},
			"secrets の environment の下の深い欄に token を書く": {
				from: "    environment: GITHUB_TOKEN", to: "    environment:\n      inner: GITHUB_TOKEN", want: "secrets.github_token.environment.inner が token の変数",
			},
			"token の secret を実行時の secrets に短形式で渡す": {
				from: "    environment:\n      HOME: /tmp", to: "    secrets: [github_token]\n    environment:\n      HOME: /tmp", want: "services.go_tool_runner.secrets が token の secret github_token を実行時に渡しています",
			},
			"token の secret を実行時の secrets に長形式で渡す": {
				from: "    environment:\n      HOME: /tmp", to: "    secrets:\n      - source: github_token\n        target: t\n    environment:\n      HOME: /tmp", want: "services.go_tool_runner.secrets が token の secret github_token を実行時に渡しています",
			},
			"token の secret を実行時の secrets に alias で渡す": {
				from: "  other:\n    image: x", to: "  other:\n    image: x\n    labels: {k: &sec github_token}\n    secrets: [*sec]", want: "services.other.secrets が token の secret github_token を実行時に渡しています",
			},
			"マージキーで欄を継承する": {
				from: "  other:\n    image: x", to: "  other:\n    image: x\n    <<: {secrets: [github_token]}", want: "services.other にマージキー（<<）があります",
			},
			"anchor で token を service へ持ち込む": {
				from: "  other:\n    image: x", to: "  other:\n    image: x\n    environment: &tok\n      GH_TOKEN: x\n  third:\n    environment: *tok", want: "services.third.environment の key GH_TOKEN",
			},
		}

		for name, tt := range tests {
			t.Run(name+"と落とす", func(t *testing.T) {
				t.Parallel()
				require.Contains(t, goodCompose, tt.from, "fixture の置き換え元が無い")

				got, err := judgeCompose("c.yaml", []byte(strings.Replace(goodCompose, tt.from, tt.to, 1)))

				require.NoError(t, err)
				require.NotEmpty(t, got)
				msgs := make([]string, 0, len(got))
				for _, f := range got {
					msgs = append(msgs, f.Message)
				}
				assert.Contains(t, strings.Join(msgs, "\n"), tt.want)
			})
		}

		unreadable := map[string]struct{ body, want string }{
			"YAML として読めない": {"services: [", "YAML として読めません"},
			"空":            {"", "YAML として読めません"},
			"トップレベルが mapping でない":                        {"- a\n- b\n", "トップレベルが mapping ではありません"},
			"services が無い":                               {"secrets: {}\n", "services が1件もありません"},
			"services が空":                                {"services: {}\n", "services が1件もありません"},
			"services が mapping でない":                     {"services: [a]\n", "services が1件もありません"},
			"service が mapping でない":                      {"services:\n  a: x\n", "service a が mapping ではありません"},
			"文書が2つある":                                    {"services:\n  a: {}\n---\nservices:\n  b:\n    environment:\n      GH_TOKEN: x\n", "YAML の文書が1つではありません"},
			"mapping の alias が自分の祖先を指す循環":                {"services:\n  a: &x\n    image: busybox\n    b: *x\n", "循環"},
			"sequence の alias が自分の祖先を指す循環":               {"services:\n  a:\n    command: &x\n      - echo\n      - *x\n", "循環"},
			"sequence を挟んで alias が祖先の mapping を指す循環":     {"services:\n  a: &x\n    command:\n      - *x\n", "循環"},
			"mapping の key の alias が自分を含む mapping を指す循環": {"services:\n  a:\n    image: busybox\nx-loop: &x\n  ? *x\n  : ok\n", "循環"},
			"共有の anchor の重なりで展開が上限を超える":                  {"services:\n  a:\n    image: busybox\n" + sharedAnchors("x-l", 64), "上限"},
		}
		for name, tc := range unreadable {
			t.Run(name+"なら、違反なしと言わずに番兵で返す", func(t *testing.T) {
				t.Parallel()

				_, err := judgeCompose("c.yaml", []byte(tc.body))

				require.ErrorIs(t, err, errUnreadable)
				assert.Contains(t, err.Error(), tc.want)
			})
		}

		t.Run("走査した node が上限ちょうどなら最後の node まで見て通し、1つ超えたら番兵で返す", func(t *testing.T) {
			t.Parallel()

			// 走査は mapping の値だけをたどる。root・services の値・a の値・image の値・x-pad の
			// sequence で 5 node、そこに n 個の scalar を足して 5+n node になる。
			body := func(n int) string {
				return "services:\n  a:\n    image: busybox\nx-pad: [" + strings.Repeat("v,", n-1) + "GH_TOKEN]\n"
			}

			got, err := judgeCompose("c.yaml", []byte(body(maxWalkVisits-5)))
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Message, "x-pad が token の変数（GH_TOKEN）を持ちます")

			_, err = judgeCompose("c.yaml", []byte(body(maxWalkVisits-4)))
			require.ErrorIs(t, err, errUnreadable)
			assert.Contains(t, err.Error(), "上限")
		})

		t.Run("同じ anchor を循環せずに2回参照するなら、循環として落とさず、その先の token も見る", func(t *testing.T) {
			t.Parallel()

			body := "x-env: &env\n  GH_TOKEN: x\nservices:\n  a:\n    environment: *env\n  b:\n    environment: *env\n"

			got, err := judgeCompose("c.yaml", []byte(body))

			require.NoError(t, err)
			require.Len(t, got, 3)
			joined := joinMessages(got)
			assert.Contains(t, joined, "services.a.environment の key GH_TOKEN")
			assert.Contains(t, joined, "services.b.environment の key GH_TOKEN")
		})
	})
}

// sharedAnchors は、各段が1つ前の段を2回参照する anchor を depth 段重ねた YAML の mapping の行です。
// 参照のたびに展開すると、2 の depth 乗の node をたどる。
func sharedAnchors(prefix string, depth int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s0: &l0 [x]\n", prefix)
	for i := 1; i <= depth; i++ {
		fmt.Fprintf(&b, "%s%d: &l%d [*l%d, *l%d]\n", prefix, i, i, i-1, i-1)
	}
	return b.String()
}

// joinMessages は、所見の文を改行でつないだものです。
func joinMessages(got []lintreport.Finding) string {
	msgs := make([]string, 0, len(got))
	for _, f := range got {
		msgs = append(msgs, f.Message)
	}
	return strings.Join(msgs, "\n")
}

func Test_readCompose(t *testing.T) {
	t.Parallel()

	t.Run("トップレベルの mapping と services を返す", func(t *testing.T) {
		t.Parallel()

		root, services, err := readCompose("c.yaml", []byte("services:\n  a:\n    image: busybox\n"))

		require.NoError(t, err)
		assert.Equal(t, yaml.MappingNode, root.Kind)
		assert.Same(t, root.Content[1], services)
	})

	t.Run("alias の循環なら、循環と名指して番兵で返す", func(t *testing.T) {
		t.Parallel()

		_, _, err := readCompose("c.yaml", []byte("services:\n  a: &x\n    b: *x\n"))

		require.ErrorIs(t, err, errUnreadable)
		assert.Contains(t, err.Error(), "2 行目の node を、その中の alias が指しています（循環）")
	})

	t.Run("service が mapping でなければ、その service を名指して番兵で返す", func(t *testing.T) {
		t.Parallel()

		_, _, err := readCompose("c.yaml", []byte("services:\n  a: x\n"))

		require.ErrorIs(t, err, errUnreadable)
		assert.Contains(t, err.Error(), "service a が mapping ではありません")
	})
}

func Test_composeWalk_add(t *testing.T) {
	t.Parallel()

	t.Run("ファイル・行・書式を埋めた文で所見を足す", func(t *testing.T) {
		t.Parallel()

		w := &composeWalk{path: "c.yaml"}
		w.add(3, "%s と %d", "a", 1)

		assert.Equal(t, []lintreport.Finding{{File: "c.yaml", Line: 3, Message: "a と 1"}}, w.findings)
	})
}

func Test_tokenSecretNames(t *testing.T) {
	t.Parallel()

	parseRoot := func(t *testing.T, body string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(body), &doc))

		return doc.Content[0]
	}

	t.Run("environment に token の変数を持つ secret だけを返す", func(t *testing.T) {
		t.Parallel()

		got := tokenSecretNames(parseRoot(t, "secrets:\n  gh:\n    environment: GH_TOKEN\n  other:\n    environment: OTHER\n  file:\n    file: ./x\n"))

		assert.Equal(t, map[string]bool{"gh": true}, got)
	})

	t.Run("secrets が無い・mapping でないなら空を返す", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, tokenSecretNames(parseRoot(t, "services: {}\n")))
		assert.Empty(t, tokenSecretNames(parseRoot(t, "secrets: [a]\n")))
	})
}

func Test_runtimeSecretFindings(t *testing.T) {
	t.Parallel()

	t.Run("token の secret を実行時に渡す項目だけを、短形式と source の長形式の両方で所見にする", func(t *testing.T) {
		t.Parallel()

		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte("a:\n  secrets: [gh, other]\nb:\n  secrets:\n    - source: gh\nc:\n  image: x\n"), &doc))
		w := &composeWalk{path: "c.yaml"}

		runtimeSecretFindings(doc.Content[0], map[string]bool{"gh": true}, w)

		require.Len(t, w.findings, 2)
		joined := joinMessages(w.findings)
		assert.Contains(t, joined, "services.a.secrets が token の secret gh を実行時に渡しています")
		assert.Contains(t, joined, "services.b.secrets が token の secret gh を実行時に渡しています")
	})
}

func Test_secretName(t *testing.T) {
	t.Parallel()

	t.Run("短形式は値、長形式は source、source の無い長形式は空を返す", func(t *testing.T) {
		t.Parallel()

		node := func(body string) *yaml.Node {
			var doc yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte(body), &doc))

			return doc.Content[0]
		}

		assert.Equal(t, "gh", secretName(node("gh")))
		assert.Equal(t, "gh", secretName(node("source: gh\ntarget: t\n")))
		assert.Empty(t, secretName(node("target: t\n")))
	})
}

func Test_walkCompose(t *testing.T) {
	t.Parallel()

	walkBody := func(t *testing.T, body string) *composeWalk {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(body), &doc))
		w := &composeWalk{path: "c.yaml"}
		walkCompose(doc.Content[0], nil, w)

		return w
	}

	t.Run("mapping の key と値、sequence の要素、alias の先を、参照元の key の経路で所見にする", func(t *testing.T) {
		t.Parallel()

		w := walkBody(t, "x: &e [GH_TOKEN]\na:\n  env_file: f\n  c: [ok, GITHUB_TOKEN]\n  d: *e\n")

		joined := joinMessages(w.findings)
		assert.Contains(t, joined, "a に env_file があります")
		assert.Contains(t, joined, "a.c が token の変数（GITHUB_TOKEN）を持ちます")
		assert.Contains(t, joined, "a.d が token の変数（GH_TOKEN）を持ちます")
		assert.Contains(t, joined, "x が token の変数（GH_TOKEN）を持ちます")
		assert.Len(t, w.findings, 4)
	})

	t.Run("たどった node が上限ちょうどなら最後の node まで見て、1つ超えたら超過を残す", func(t *testing.T) {
		t.Parallel()

		// root の mapping と x-pad の sequence で 2 node、そこに n 個の scalar を足して 2+n node になる。
		body := func(n int) string {
			return "x-pad: [" + strings.Repeat("v,", n-1) + "GH_TOKEN]\n"
		}

		at := walkBody(t, body(maxWalkVisits-2))
		assert.Equal(t, maxWalkVisits, at.visits)
		require.Len(t, at.findings, 1)
		assert.Contains(t, at.findings[0].Message, "x-pad が token の変数（GH_TOKEN）を持ちます")

		over := walkBody(t, body(maxWalkVisits-1))
		assert.Greater(t, over.visits, maxWalkVisits)
		assert.Empty(t, over.findings, "上限の外の node は検査しない")
	})

	t.Run("共有の anchor の重なりで上限を超えたら、走査し続けずに返る", func(t *testing.T) {
		t.Parallel()

		w := walkBody(t, sharedAnchors("x-l", 64))

		assert.Equal(t, maxWalkVisits+1, w.visits, "超えた後は、親の mapping・sequence も残りをたどらない")
	})
}

func Test_checkComposeKey(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		key  *yaml.Node
		want string
	}{
		"マージキー":          {&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!merge", Value: "<<", Line: 2}, "a.b にマージキー（<<）があります"},
		"env_file":       {&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "env_file", Line: 2}, "a.b に env_file があります"},
		"token の変数の key": {&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "GH_TOKEN", Line: 2}, "a.b の key GH_TOKEN が token の変数です"},
	}
	for name, tc := range cases {
		t.Run(name+"なら、その行で所見にする", func(t *testing.T) {
			t.Parallel()

			w := &composeWalk{path: "c.yaml"}
			checkComposeKey(tc.key, []string{"a", "b"}, w)

			require.Len(t, w.findings, 1)
			assert.Equal(t, 2, w.findings[0].Line)
			assert.Contains(t, w.findings[0].Message, tc.want)
		})
	}

	t.Run("ふつうの key なら所見にしない", func(t *testing.T) {
		t.Parallel()

		w := &composeWalk{path: "c.yaml"}
		checkComposeKey(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "image"}, []string{"a"}, w)

		assert.Empty(t, w.findings)
	})
}

func Test_checkComposeScalar(t *testing.T) {
	t.Parallel()

	scalar := &yaml.Node{Kind: yaml.ScalarNode, Value: "GH_TOKEN", Line: 4}

	t.Run("トップレベルの secrets.<名前>.environment なら所見にしない", func(t *testing.T) {
		t.Parallel()

		w := &composeWalk{path: "c.yaml"}
		checkComposeScalar(scalar, []string{"secrets", "gh", "environment"}, w)

		assert.Empty(t, w.findings)
	})

	t.Run("ほかの場所の token の変数は、その行で所見にする", func(t *testing.T) {
		t.Parallel()

		w := &composeWalk{path: "c.yaml"}
		checkComposeScalar(scalar, []string{"services", "a", "environment"}, w)

		require.Len(t, w.findings, 1)
		assert.Equal(t, 4, w.findings[0].Line)
		assert.Contains(t, w.findings[0].Message, "services.a.environment が token の変数（GH_TOKEN）を持ちます")
	})

	t.Run("token の変数を持たない値は所見にしない", func(t *testing.T) {
		t.Parallel()

		w := &composeWalk{path: "c.yaml"}
		checkComposeScalar(&yaml.Node{Kind: yaml.ScalarNode, Value: "busybox"}, []string{"services", "a", "image"}, w)

		assert.Empty(t, w.findings)
	})
}

func Test_mappingValue(t *testing.T) {
	t.Parallel()

	t.Run("key の値を返し、無ければ nil", func(t *testing.T) {
		t.Parallel()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte("a: 1\nb: 2\n"), &doc))
		root := doc.Content[0]

		require.NotNil(t, mappingValue(root, "b"))
		assert.Equal(t, "2", mappingValue(root, "b").Value)
		assert.Nil(t, mappingValue(root, "c"))
	})
}

func Test_runCanary(t *testing.T) {
	t.Parallel()

	t.Run("組み込みの canary はすべて狙った違反で落ち、土台の形は通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, runCanary(canaryCases))
	})

	t.Run("狙いと違う違反で落ちる組は、canary の失敗として名前つきで返す", func(t *testing.T) {
		t.Parallel()
		cases := map[string]canaryCase{"別の理由": {runner: "", compose: canaryCompose, want: "env_file"}}

		err := runCanary(cases)

		require.ErrorIs(t, err, errCanary)
		assert.Contains(t, err.Error(), "「別の理由」を狙った違反で落としません")
	})

	t.Run("compose を読めない組は、canary の失敗として返す", func(t *testing.T) {
		t.Parallel()
		cases := map[string]canaryCase{"読めない": {runner: canaryRunner, compose: "services: [", want: "x"}}

		err := runCanary(cases)

		require.ErrorIs(t, err, errCanary)
		assert.Contains(t, err.Error(), "「読めない」を読めません")
	})

	t.Run("落ちない組は、canary の失敗として返す", func(t *testing.T) {
		t.Parallel()
		cases := map[string]canaryCase{"落ちない": {runner: canaryRunner, compose: canaryCompose, want: "x"}}

		require.ErrorIs(t, runCanary(cases), errCanary)
	})

	// 登録表から1件を消すと本体とテストの両方から消えるので、期待する組を名前で固定する。
	want := map[string]string{
		"unset が無い":                            "RUN_SCRIPT_HOST_GITHUB: ビルドと起動が決定4 の形ではありません",
		"build の前に token を export する":          "RUN_SCRIPT_HOST_GITHUB: ビルドと起動が決定4 の形ではありません",
		"ビルドを tmp/bin へ直に書く":                   "RUN_SCRIPT_HOST_GITHUB: ビルドと起動が決定4 の形ではありません",
		"共有の tmp/bin の道具を起動する":                 "RUN_SCRIPT_HOST_GITHUB: ビルドと起動が決定4 の形ではありません",
		"古い一時ディレクトリを接頭辞で絞らずに消す":                "RUN_SCRIPT_HOST_GITHUB: ビルドと起動が決定4 の形ではありません",
		"経過時間で絞らずに消す":                          "RUN_SCRIPT_HOST_GITHUB: ビルドと起動が決定4 の形ではありません",
		"起動するディレクトリも消す":                        "RUN_SCRIPT_HOST_GITHUB: ビルドと起動が決定4 の形ではありません",
		"置いた binary を書き換える":                    "RUN_SCRIPT_HOST_GITHUB: ビルドと起動が決定4 の形ではありません",
		"ARGS 版のビルドを tmp/bin へ直に書く":            "RUN_SCRIPT_HOST_GITHUB_ARGS: ビルドと起動が決定4 の形ではありません",
		"GitHub 用の前置きが無い":                      "前置き RUN_SCRIPT_HOST_GITHUB_ARGS が見つかりません",
		"ほかの前置きが token を渡す":                    "RUN_SCRIPT_HOST は GitHub 用の前置きではないのに",
		"ツールランナーの前置きが token を直に渡す":             "COMPOSE_RUN: token の受け渡しが決定4 の形ではありません",
		"ツールランナーが起動に使う前置きが、ビルドの前に token を外さない": "RUN_SCRIPT_HOST_ARGS: COMPOSE_RUN が token を渡したまま起動するので",
		"ツールランナーが起動に使う前置きが無い":                  "前置き RUN_SCRIPT_HOST_ARGS が見つかりません",
		"service の environment に token を足す":    "services.runner.environment の key GITHUB_TOKEN",
		"secrets を経ずに build 引数で渡す":             "services.runner.build.args.TOKEN",
		"token の secret を実行時に渡す":               "services.runner.secrets が token の secret github_token",
		"env_file を置く":                         "services.runner に env_file があります",
	}

	t.Run("canary の登録は、期待する組と過不足なく一致する", func(t *testing.T) {
		t.Parallel()

		got := make([]string, 0, len(canaryCases))
		for name := range canaryCases {
			got = append(got, name)
		}
		names := make([]string, 0, len(want))
		for name := range want {
			names = append(names, name)
		}
		assert.ElementsMatch(t, names, got)
	})

	for name, msg := range want {
		t.Run("「"+name+"」は compose を読めて、狙った違反を挙げる", func(t *testing.T) {
			t.Parallel()
			c, ok := canaryCases[name]
			require.True(t, ok, "canary の登録が無い")

			msgs, err := canaryVerdict(c)

			require.NoError(t, err)
			assert.Contains(t, strings.Join(msgs, "\n"), msg)
		})
	}
}

func Test_canaryVerdict(t *testing.T) {
	t.Parallel()

	t.Run("土台の形は違反0件", func(t *testing.T) {
		t.Parallel()

		msgs, err := canaryVerdict(canaryCase{runner: canaryRunner, compose: canaryCompose})

		require.NoError(t, err)
		assert.Empty(t, msgs)
	})

	t.Run("runner.mk の違反の文を返す", func(t *testing.T) {
		t.Parallel()

		msgs, err := canaryVerdict(canaryCase{runner: "", compose: canaryCompose})

		require.NoError(t, err)
		assert.Contains(t, strings.Join(msgs, "\n"), "前置き COMPOSE_RUN が見つかりません")
	})

	t.Run("compose を読めなければ、文を返さずにそのエラーを返す", func(t *testing.T) {
		t.Parallel()

		msgs, err := canaryVerdict(canaryCase{runner: canaryRunner, compose: "services: ["})

		require.ErrorIs(t, err, errUnreadable)
		assert.Nil(t, msgs)
	})
}

func Test_aliasCycle(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, body string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(body), &doc))

		return &doc
	}

	t.Run("循環が無ければ nil を返す（同じ anchor の2回の参照を含む）", func(t *testing.T) {
		t.Parallel()

		assert.Nil(t, aliasCycle(parse(t, "x: &a {k: v}\ny: *a\nz: [*a, *a]\n"), map[*yaml.Node]bool{}))
	})

	t.Run("値の alias が祖先を指せば、戻った先の node を返す", func(t *testing.T) {
		t.Parallel()

		doc := parse(t, "a: &x\n  b: *x\n")

		got := aliasCycle(doc, map[*yaml.Node]bool{})

		require.NotNil(t, got)
		assert.Same(t, doc.Content[0].Content[1], got, "alias が戻った先の anchor の node")
		assert.Equal(t, yaml.MappingNode, got.Kind)
		assert.Equal(t, 1, got.Line, "anchor を置いた行")
	})

	t.Run("key の alias が自分を含む mapping を指せば、戻った先の node を返す", func(t *testing.T) {
		t.Parallel()

		doc := parse(t, "x: &x\n  ? *x\n  : ok\n")

		got := aliasCycle(doc, map[*yaml.Node]bool{})

		require.NotNil(t, got)
		assert.Same(t, doc.Content[0].Content[1], got, "alias が戻った先の anchor の node")
		assert.Equal(t, yaml.MappingNode, got.Kind)
	})

	t.Run("共有の anchor が重なっても、走査を終えた node をたどり直さずに返る", func(t *testing.T) {
		t.Parallel()

		// たどり直すと 2 の 64 乗の走査になり、返らない。
		assert.Nil(t, aliasCycle(parse(t, sharedAnchors("l", 64)), map[*yaml.Node]bool{}))
	})

	t.Run("nil なら nil を返す", func(t *testing.T) {
		t.Parallel()

		assert.Nil(t, aliasCycle(nil, map[*yaml.Node]bool{}))
	})
}
