package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"scripts/lib/harden"
)

// newStepCheck は、src の step を見る、前置きが "p: " の文脈を返す。
func newStepCheck(t *testing.T, src string) *stepCheck {
	t.Helper()
	st := node(t, src)
	return &stepCheck{st: st, ks: keys(st), uses: lookup(st, "uses"), run: lookup(st, "run"), prefix: "p: "}
}

func Test_stepCheck_add(t *testing.T) {
	t.Parallel()

	t.Run("前置きに続けて書式の文を違反として足す", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "run: a\n")
		c.add("x %d", 1)
		c.add("y")
		assert.Equal(t, []string{"p: x 1", "p: y"}, c.violations)
	})
}

func Test_stepCheck_checkRecovery(t *testing.T) {
	t.Parallel()

	t.Run("生成器の描く script で決めた鍵だけなら違反なし", func(t *testing.T) {
		t.Parallel()
		recovery := strings.Join(harden.RecoveryScript(), "\n") + "\n"
		c := newStepCheck(t, "name: x\nrun: |\n  "+strings.ReplaceAll(strings.TrimSuffix(recovery, "\n"), "\n", "\n  ")+"\n")
		c.checkRecovery()
		assert.Empty(t, c.violations)
	})

	t.Run("uses: の step と決めていない鍵は違反", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "uses: a@x\nwith: {}\n")
		c.checkRecovery()
		assert.Equal(t, []string{"p: 生成器が描く再試行の準備の形ではありません"}, c.violations[:1])
		assert.True(t, contains(c.violations, "この step の uses: は使えません"), "%q", c.violations)
	})
}

func Test_stepCheck_checkRun(t *testing.T) {
	t.Parallel()

	want := runStep{run: "a", env: map[string]string{"K": "v"}}

	t.Run("決めた run: と env: なら違反なし", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "run: a\nenv:\n  K: v\n")
		c.checkRun(want)
		assert.Empty(t, c.violations)
	})

	t.Run("uses: の step はそれだけを違反にして、ほかを見ない", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "uses: a@x\nif: x\n")
		c.checkRun(want)
		assert.Equal(t, []string{"p: run: の step ではありません"}, c.violations)
	})

	t.Run("複数行の run: と違う env: は違反", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "run: |\n  a\n  b\nenv:\n  K: w\n")
		c.checkRun(want)
		assert.True(t, contains(c.violations, "p: run: は1行に限ります"), "%q", c.violations)
		assert.True(t, contains(c.violations, `p: run: は "a"（env は map[K:v]）に限ります`), "%q", c.violations)
	})
}

func Test_stepCheck_checkUses(t *testing.T) {
	t.Parallel()

	t.Run("決めた action と入力なら違反なし", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "uses: actions/checkout@x\nwith:\n  persist-credentials: false\n")
		c.checkUses(stepSpec{kind: kindCheckout, uses: "actions/checkout@", with: checkoutWith})
		assert.Empty(t, c.violations)
	})

	t.Run("違う action はそれだけを違反にする", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "uses: evil/checkout@x\nif: x\n")
		c.checkUses(stepSpec{kind: kindCheckout, uses: "actions/checkout@", with: checkoutWith})
		assert.Equal(t, []string{"p: actions/checkout@ に限ります"}, c.violations)
	})

	t.Run("種類ごとに決めた鍵のほかは違反", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "uses: actions/checkout@x\nif: x\n")
		c.checkUses(stepSpec{kind: kindCheckout, uses: "actions/checkout@"})
		assert.True(t, contains(c.violations, "この step の if: は使えません"), "%q", c.violations)
		c = newStepCheck(t, "uses: bullfrogsec/bullfrog@x\nif: x\nenv: {}\n")
		c.checkUses(stepSpec{kind: kindHarden, uses: "bullfrogsec/bullfrog@"})
		assert.Len(t, c.violations, 1)
		assert.True(t, contains(c.violations, "この step の env: は使えません"), "%q", c.violations)
	})

	t.Run("artifact の step は if: も見る", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "uses: actions/download-artifact@x\nif: x\n")
		c.checkUses(stepSpec{kind: kindDownload, uses: "actions/download-artifact@"})
		assert.Equal(t, []string{"p: if: は置けません（取得を飛ばさせない）"}, c.violations)
	})
}

func Test_stepCheck_checkArtifactIf(t *testing.T) {
	t.Parallel()

	t.Run("download は if: が無く、upload は hardenedAlways なら違反なし", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "uses: a@x\n")
		c.checkArtifactIf(kindDownload)
		assert.Empty(t, c.violations)
		c = newStepCheck(t, "uses: a@x\nif: "+hardenedAlways+"\n")
		c.checkArtifactIf(kindUpload)
		assert.Empty(t, c.violations)
	})

	t.Run("upload の if: が無いか違えば違反", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "uses: a@x\n")
		c.checkArtifactIf(kindUpload)
		assert.Equal(t, []string{"p: if: は " + hardenedAlways + " に限ります"}, c.violations)
	})
}

func Test_stepCheck_checkWith(t *testing.T) {
	t.Parallel()

	t.Run("want が nil なら with: を見ない", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "with: [x]\n")
		c.checkWith(nil)
		assert.Empty(t, c.violations)
	})

	t.Run("with: が無いか違えば違反", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "uses: a@x\n")
		c.checkWith(map[string]string{"k": "v"})
		assert.Equal(t, []string{"p: with: は map[k:v] に限ります（あったもの: map[]）"}, c.violations)
	})
}

func Test_stepCheck_scalarsOf(t *testing.T) {
	t.Parallel()

	t.Run("鍵の値を写しで返し、無ければ空の写し", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "env:\n  K: v\n")
		assert.Equal(t, map[string]string{"K": "v"}, c.scalarsOf("env", "読めない"))
		assert.Equal(t, map[string]string{}, c.scalarsOf("with", "読めない"))
		assert.Empty(t, c.violations)
	})

	t.Run("scalar の mapping でなければ違反を足して nil", func(t *testing.T) {
		t.Parallel()
		c := newStepCheck(t, "env: [x]\n")
		assert.Nil(t, c.scalarsOf("env", "読めない"))
		assert.Equal(t, []string{"p: 読めない"}, c.violations)
	})
}
