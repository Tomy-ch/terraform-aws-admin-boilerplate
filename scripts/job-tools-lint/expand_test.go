package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMain は、make が SHELL として起動したこのテストのバイナリを、記録の役として走らせます。
func TestMain(m *testing.M) {
	if rec := os.Getenv(recordEnv); rec != "" {
		os.Exit(recordMain(os.Args[1:], rec, os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

// testExpander は、dir を木として、PATH の make とこのテストのバイナリで expander を作ります。
func testExpander(t *testing.T, dir string) *expander {
	t.Helper()
	_, err := exec.LookPath("make")
	require.NoError(t, err, "make が要ります")
	self, err := os.Executable()
	require.NoError(t, err)
	e, err := newExpander(dir, self, t.TempDir())
	require.NoError(t, err)
	return e
}

func writeMakefile(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Makefile"), []byte(content), 0o600))
	return dir
}

func Test_newExpander(t *testing.T) {
	t.Parallel()
	_, err := newExpander("/r", "/s", "/e")
	require.NoError(t, err)
	_, err = newExpander("r", "/s", "/e")
	require.ErrorIs(t, err, errExpand, "絶対パスでない")
}

func Test_expander_expand(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		dir := writeMakefile(t, `RULESET = $(shell mise where github:x/ruleset)/r
MODE ?= container
a:
	@echo $(MODE) $(V) $$HOME
	@tflint --plugin $(RULESET) \
	--x
	@$(MAKE) b
	-@touch never-run
b:
	@echo b
`)
		e := testExpander(t, dir)
		x, err := e.expand(context.Background(), makeInvocation{Args: []string{"a", "V=v"}, Env: map[string]string{"MODE": "host"}})
		require.NoError(t, err)
		require.Len(t, x.Lines, 4)
		assert.Equal(t, "echo host v $HOME", x.Lines[0], "env が ?= に勝ち、引数の変数が届く")
		assert.Equal(t, []string{"tflint", "--plugin", "/job-tools-lint/mise-where/github:x_ruleset/r", "--x"}, strings.Fields(x.Lines[1]), "継続を1行に戻す")
		assert.Contains(t, x.Records, "mise where github:x/ruleset", "$(shell) を記録する")
		assert.NoFileExists(t, filepath.Join(dir, "never-run"), "recipe は実行しない")
		var recursive bool
		for _, r := range x.Records {
			if r == x.Lines[2] {
				recursive = true
			}
		}
		assert.True(t, recursive, "$(MAKE) の行は、実行せずに記録の役へ渡る")
	})

	// G204 の抑止の理由が言う「recipe を実行させない」を固定する。recipe の行、-n でも実行される $(MAKE) の行、$(shell) の
	// どれも走らず、子の PATH は空のディレクトリである。
	t.Run("recipe の行も子の make の行も shell 関数も実行しない", func(t *testing.T) {
		t.Parallel()
		dir := writeMakefile(t, `X := $(shell touch shell-ran)
$(info PATH=$(PATH))
a:
	@touch recipe-ran
	@$(MAKE) b; touch recursive-ran
b:
	@touch child-ran
`)
		e := testExpander(t, dir)
		x, err := e.expand(context.Background(), makeInvocation{Args: []string{"a"}})
		require.NoError(t, err)
		for _, f := range []string{"shell-ran", "recipe-ran", "recursive-ran", "child-ran"} {
			assert.NoFileExists(t, filepath.Join(dir, f))
		}
		require.NotEmpty(t, x.Lines)
		assert.Equal(t, "PATH="+e.emptyDir, x.Lines[0], "子の PATH は空のディレクトリ")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		e := testExpander(t, writeMakefile(t, "a:\n\t@true\n"))
		_, err := e.expand(context.Background(), makeInvocation{Args: []string{"missing"}})
		require.ErrorIs(t, err, errExpand, "無い入口")
	})
}

func Test_joinRecipeLines(t *testing.T) {
	t.Parallel()
	got := joinRecipeLines("a b \\\n c\n\nd\n")
	require.Len(t, got, 2)
	assert.Equal(t, []string{"a", "b", "c"}, strings.Fields(got[0]))
	assert.Equal(t, "d", got[1])
	assert.Equal(t, []string{"tail"}, joinRecipeLines("tail\\"), "最後の継続")
	assert.Empty(t, joinRecipeLines(""))
}

func Test_splitRecords(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a\nb", "c"}, splitRecords([]byte("a\nb\x00c\x00")))
	assert.Empty(t, splitRecords(nil))
}

func Test_recordMain(t *testing.T) {
	t.Parallel()
	rec := filepath.Join(t.TempDir(), "rec")
	require.NoError(t, os.WriteFile(rec, nil, 0o600))
	var out, errOut bytes.Buffer
	assert.Equal(t, 0, recordMain([]string{"-c", "echo x"}, rec, &out, &errOut))
	assert.Empty(t, out.String(), "一覧の外の問い合わせには何も返さない")
	assert.Equal(t, 0, recordMain([]string{"-c", "mise where a/b"}, rec, &out, &errOut))
	assert.Equal(t, "/job-tools-lint/mise-where/a_b", out.String())
	raw, err := os.ReadFile(rec)
	require.NoError(t, err)
	assert.Equal(t, []string{"echo x", "mise where a/b"}, splitRecords(raw))
	assert.Equal(t, 2, recordMain([]string{"-ec", "x"}, rec, &out, &errOut), "SHELL の引数の形が違う")
	assert.Equal(t, 2, recordMain([]string{"-c", "x"}, filepath.Join(t.TempDir(), "missing", "rec"), &out, &errOut), "記録を書けない")
}

func Test_queryAnswer(t *testing.T) {
	t.Parallel()
	v, ok := queryAnswer("mise where github:a/b 2>/dev/null")
	assert.True(t, ok)
	assert.Equal(t, "/job-tools-lint/mise-where/github:a_b", v)
	_, ok = queryAnswer("git symbolic-ref HEAD")
	assert.False(t, ok, "一覧の外は値を返さない（collectQuery が判定する）")
}
