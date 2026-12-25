package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"

	"scripts/lib/fakeexec"
)

var testNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

// childCall は、偽の runChild が受けた起動の1回。
type childCall struct {
	name string
	args []string
}

// fixture は、gate と status の外界を差し替えたもの。
type fixture struct {
	d     deps
	out   *bytes.Buffer
	calls *[]childCall
	// env は、lookupEnv が返す CI 以外の環境変数。
	env map[string]string
}

// testChecks は、fixture の .github/settings/checks.json。go-test は scripts/ の、terraform-gates と infra-code-gate は
// usecases/ の変更で走る。
const testChecks = `{"checks": [
	{"name": "go-test", "workflow": "go-test.yaml", "paths": ["scripts/**"], "scope": "tree", "required": true},
	{"name": "terraform-gates", "workflow": "terraform-gates.yaml", "paths": ["usecases/**"], "scope": "tree", "required": true},
	{"name": "infra-code-gate", "workflow": "infra-code-gate.yaml", "paths": ["usecases/**"], "scope": "tree", "required": true}
]}`

// newFixture は、16 CPU・load の値 load・CI の変数 ci（nil なら立っていない）・6件の動いている worktree・
// scripts/ と usecases/ の両方を変える commit の外界を作ります。declared が true なら、checks.json と任せる先の
// workflow を置く。
func newFixture(t *testing.T, load float64, loadErr error, ci *string, declared bool) fixture {
	t.Helper()

	root, common := repoFixture(t, "a", "b", "c", "d", "e")
	touch(t, filepath.Join(common, "index"), testNow)

	for _, n := range []string{"a", "b", "c", "d", "e"} {
		touch(t, filepath.Join(common, "worktrees", n, "index"), testNow)
	}

	index := newFakeIndex("")
	if declared {
		index = newFakeIndex(testChecks, "go-test.yaml", "terraform-gates.yaml", "infra-code-gate.yaml")
	}

	out := &bytes.Buffer{}
	calls := &[]childCall{}
	env := map[string]string{}

	return fixture{
		d: deps{
			root: root,
			lookupEnv: func(k string) (string, bool) {
				if k == "CI" && ci != nil {
					return *ci, true
				}

				v, ok := env[k]

				return v, ok
			},
			load:   func() (float64, error) { return load, loadErr },
			cpus:   16,
			now:    testNow,
			staged: func() ([]string, error) { return []string{"scripts/a.go", "usecases/x/main.tf"}, nil },
			index:  index,
			out:    out,
			runChild: func(name string, args []string) error {
				*calls = append(*calls, childCall{name, args})

				return nil
			},
		},
		out:   out,
		calls: calls,
		env:   env,
	}
}

// fakeIndex は、git の外で index の項と blob を返す [indexReader]。
type fakeIndex struct {
	items map[string]indexEntry
	blobs map[string][]byte
	err   error
}

// newFakeIndex は、checksJSON を checks.json に、名前を挙げた workflow を通常のファイルとして持つ index を返します。
// checksJSON が空なら checks.json を持たない。
func newFakeIndex(checksJSON string, workflows ...string) fakeIndex {
	f := fakeIndex{items: map[string]indexEntry{}, blobs: map[string][]byte{}}
	if checksJSON != "" {
		f.items[".github/settings/checks.json"] = indexEntry{mode: "100644", blob: "decl"}
		f.blobs["decl"] = []byte(checksJSON)
	}

	for _, wf := range workflows {
		f.items[".github/workflows/"+wf] = indexEntry{mode: "100644", blob: "wf-" + wf}
	}

	return f
}

func (f fakeIndex) entries() (map[string]indexEntry, error) { return f.items, f.err }

func (f fakeIndex) blob(name string, _ int) ([]byte, error) {
	b, ok := f.blobs[name]
	if !ok {
		return nil, errIndexEntry
	}

	return b, nil
}

func strPtr(s string) *string { return &s }

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("status は帯と根拠の2行を出し、子を起動しない", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		require.NoError(t, run([]string{"status"}, f.d))
		assert.Equal(t,
			"load-band: 帯は limited です\n"+
				"reason=load-threshold band=limited load1=12 cpus=16 ratio=0.75 limited_at=0.75 defer_at=1 active=6 window=1h0m0s jobs=none\n",
			f.out.String())
		assert.Empty(t, *f.calls)
	})

	t.Run("status は load が読めなくても normal と理由を出す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, errLoadFormat, nil, true)
		require.NoError(t, run([]string{"status"}, f.d))
		assert.Contains(t, f.out.String(), "load-band: 帯は normal です\n")
		assert.Contains(t, f.out.String(), "reason=load-unreadable(")
		assert.Contains(t, f.out.String(), "load1=unknown")
	})

	usage := []struct {
		name string
		args []string
	}{
		{"引数が無ければ誤り", nil},
		{"知らない下位コマンドは誤り", []string{"stat"}},
		{"status に余計な引数があれば誤り", []string{"status", "x"}},
	}

	for _, tc := range usage {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 0, nil, nil, true)
			require.ErrorIs(t, run(tc.args, f.d), errUsage)
			assert.Empty(t, *f.calls)
		})
	}

	t.Run("gate へ渡す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, nil, nil, true)
		require.NoError(t, run([]string{"gate", "-make", "make", "go-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"go-test"}}}, *f.calls)
	})
}

func Test_gate(t *testing.T) {
	t.Parallel()

	t.Run("normal の帯では元の make を1回起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 11.99, nil, nil, true)
		require.NoError(t, gate([]string{"-make", "/usr/bin/make", "tf-validate-test"}, f.d))
		assert.Equal(t, []childCall{{"/usr/bin/make", []string{"-k", "tf-validate", "tf-test", "tf-policy", "check-plan-expected"}}}, *f.calls)
		assert.True(t, strings.HasPrefix(f.out.String(), "load-band: tf-validate-test を手元で実行します\nreason=load-threshold band=normal "))
	})

	t.Run("limited の帯では tf-validate-test に TF_GATES_JOBS を足す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		require.NoError(t, gate([]string{"-make", "make", "tf-validate-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"-k", "tf-validate", "tf-test", "tf-policy", "check-plan-expected", "TF_GATES_JOBS=2"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "（負荷が高いので並列度を 2 に絞ります）\n")
		assert.Contains(t, f.out.String(), " active=6 window=1h0m0s jobs=2\n")
	})

	t.Run("limited の帯でも、呼び出し元が決めた TF_GATES_JOBS は上書きしない", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		f.env["TF_GATES_JOBS"] = "1"
		require.NoError(t, gate([]string{"-make", "make", "tf-validate-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"-k", "tf-validate", "tf-test", "tf-policy", "check-plan-expected"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "（負荷は高いが、この検査の並列度は変えません）\n")
		assert.Contains(t, f.out.String(), " jobs=none\n")
	})

	t.Run("limited の帯で、空の TF_GATES_JOBS は決めていないものとして足す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		f.env["TF_GATES_JOBS"] = ""
		require.NoError(t, gate([]string{"-make", "make", "tf-validate-test"}, f.d))
		assert.Contains(t, (*f.calls)[0].args, "TF_GATES_JOBS=2")
	})

	t.Run("limited の帯でも並列度のつまみの無い検査は元の引数のまま", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 15.99, nil, nil, true)
		require.NoError(t, gate([]string{"-make", "make", "go-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"go-test"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "（負荷は高いが、この検査の並列度は変えません）\n")
		assert.Contains(t, f.out.String(), " jobs=none\n")
	})

	t.Run("limited の帯で worktree を数えられなければ並列度 1", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		testenv.RemoveUnder(t, f.d.root, ".git")
		require.NoError(t, gate([]string{"-make", "make", "tf-validate-test"}, f.d))
		assert.Equal(t, "TF_GATES_JOBS=1", (*f.calls)[0].args[len((*f.calls)[0].args)-1])
		assert.Contains(t, f.out.String(), " active=unknown(")
	})

	t.Run("defer の帯では子を起動せず、任せた先と根拠を出して成功で返す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		require.NoError(t, gate([]string{"-make", "make", "layer-check"}, f.d))
		assert.Empty(t, *f.calls)
		assert.Equal(t,
			"load-band: layer-check を CI（terraform-gates.yaml）に任せました。手元では実行していません\n"+
				"reason=load-threshold band=defer load1=16 cpus=16 ratio=1 limited_at=0.75 defer_at=1 active=6 window=1h0m0s jobs=none staged=2\n",
			f.out.String())
	})

	t.Run("defer の帯でも、commit の変更が CI の対象外なら手元で起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		f.d.staged = func() ([]string, error) { return []string{"docs/adr/0001-x.md"}, nil }
		require.NoError(t, gate([]string{"-make", "make", "infra-code-gate"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"-k", "infra-code-gate"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "load-band: この commit の変更は CI（infra-code-gate.yaml）の対象外なので、負荷が高くても infra-code-gate を手元で実行します\n")
		assert.Contains(t, f.out.String(), " staged=1\n")
		assert.NotContains(t, f.out.String(), "任せました")
	})

	t.Run("defer の帯でも、commit する変更に checks.json があれば、paths に当たっても手元で起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		f.d.staged = func() ([]string, error) { return []string{".github/settings/checks.json", "usecases/x/main.tf"}, nil }
		require.NoError(t, gate([]string{"-make", "make", "infra-code-gate"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"-k", "infra-code-gate"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "load-band: この commit は .github/settings/checks.json を変えるので、負荷が高くても infra-code-gate を手元で実行します\n")
		assert.Contains(t, f.out.String(), " staged=2\n")
		assert.NotContains(t, f.out.String(), "任せました")
	})

	t.Run("defer の帯で、checks.json を含まず paths に当たる変更なら任せる", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		f.d.staged = func() ([]string, error) { return []string{".github/settings/checks.yaml", "usecases/x/main.tf"}, nil }
		require.NoError(t, gate([]string{"-make", "make", "infra-code-gate"}, f.d))
		assert.Empty(t, *f.calls)
		assert.Contains(t, f.out.String(), "load-band: infra-code-gate を CI（infra-code-gate.yaml）に任せました。手元では実行していません\n")
	})

	t.Run("defer の帯で checks.json を変える commit の根拠の行を書けなければ、子を起動せず誤り", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		f.d.staged = func() ([]string, error) { return []string{".github/settings/checks.json"}, nil }
		rec := &bytes.Buffer{}
		f.d.out = failAfter(1, rec)
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), errClosed)
		assert.Empty(t, *f.calls)
		assert.Equal(t, "load-band: この commit は .github/settings/checks.json を変えるので、負荷が高くても go-test を手元で実行します\n", rec.String())
	})

	t.Run("defer の帯で checks.json を消す commit は、宣言を読まずに手元で起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, false)
		f.d.staged = func() ([]string, error) { return []string{".github/settings/checks.json"}, nil }
		require.NoError(t, gate([]string{"-make", "make", "go-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"go-test"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "load-band: この commit は .github/settings/checks.json を変えるので、負荷が高くても go-test を手元で実行します\n")
	})

	t.Run("defer の帯で checks.json を変える commit でも、子の失敗をそのまま返す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		f.d.staged = func() ([]string, error) { return []string{".github/settings/checks.json"}, nil }
		boom := errors.New("boom")
		f.d.runChild = func(string, []string) error { return boom }
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), boom)
	})

	t.Run("defer の帯でも、commit する変更が0件なら手元で起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		f.d.staged = func() ([]string, error) { return nil, nil }
		require.NoError(t, gate([]string{"-make", "make", "go-test"}, f.d))
		assert.Len(t, *f.calls, 1)
		assert.Contains(t, f.out.String(), " staged=0\n")
	})

	t.Run("defer の帯でも、commit する変更を読めなければ手元で起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		f.d.staged = func() ([]string, error) { return nil, errors.New("git が無い") }
		require.NoError(t, gate([]string{"-make", "make", "go-test"}, f.d))
		assert.Len(t, *f.calls, 1)
		assert.Contains(t, f.out.String(), "load-band: commit する変更を読めないので、負荷が高くても go-test を手元で実行します\n")
		assert.Contains(t, f.out.String(), " staged=unknown(git が無い)\n")
	})

	t.Run("defer の帯で任せる先の宣言が無ければ、任せずに誤りで止める", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, false)
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), errIndexEntry)
		assert.Empty(t, *f.calls)
		assert.NotContains(t, f.out.String(), "任せました")
	})

	t.Run("defer の帯で任せる先の workflow が無ければ、任せずに誤りで止める", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, false)
		f.d.index = newFakeIndex(testChecks, "terraform-gates.yaml")
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), errWorkflowMissing)
		assert.Empty(t, *f.calls)
		assert.NotContains(t, f.out.String(), "任せました")
	})

	writeFailDefer := []struct {
		name   string
		staged func() ([]string, error)
	}{
		{"読めない", func() ([]string, error) { return nil, errors.New("x") }},
		{"対象外", func() ([]string, error) { return []string{"docs/a.md"}, nil }},
	}

	for _, tc := range writeFailDefer {
		t.Run("defer の帯で変更が"+tc.name+"とき判定の行を書けなければ、子を起動せず誤り", func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 16, nil, nil, true)
			f.d.staged = tc.staged
			f.d.out = failWriter{}
			require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), errClosed)
			assert.Empty(t, *f.calls)
		})
	}

	t.Run("defer で任せるとき根拠の行を書けなければ、成功と言わず誤り", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		f.d.out = failAfter(1, nil)
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), errClosed)
		assert.Empty(t, *f.calls)
	})

	t.Run("load が読めなければ、高負荷でも手元で起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 246, errLoadUnsupported, nil, true)
		require.NoError(t, gate([]string{"-make", "make", "go-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"go-test"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "reason=load-unreadable(")
	})

	for _, v := range []string{"true", "", "false"} {
		t.Run("CI が立っていれば（値 "+v+"）飽和していても帯を見ずに起動する", func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 246, nil, strPtr(v), false)
			f.d.load = func() (float64, error) { t.Error("CI の中で load を読んだ"); return 0, nil }
			f.d.staged = func() ([]string, error) { t.Error("CI の中で staged を読んだ"); return nil, nil }
			require.NoError(t, gate([]string{"-make", "make", "root-check"}, f.d))
			assert.Equal(t, []childCall{{"make", []string{"-k", "root-check"}}}, *f.calls)
			assert.Equal(t, "load-band: CI の中なので、帯を見ずに root-check を実行します\nreason=ci\n", f.out.String())
		})
	}

	t.Run("子の失敗をそのまま返す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, nil, nil, true)
		boom := errors.New("boom")
		f.d.runChild = func(string, []string) error { return boom }
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), boom)
	})

	t.Run("CI の中でも子の失敗をそのまま返す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, nil, strPtr("true"), true)
		boom := errors.New("boom")
		f.d.runChild = func(string, []string) error { return boom }
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), boom)
	})

	writeFail := []struct {
		name string
		load float64
		ci   *string
	}{
		{"normal", 0, nil},
		{"limited", 12, nil},
		{"CI", 0, strPtr("true")},
	}

	for _, tc := range writeFail {
		t.Run(tc.name+" で判定の行を書けなければ、子を起動せず誤り", func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, tc.load, nil, tc.ci, true)
			f.d.out = failWriter{}
			require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), errClosed)
			assert.Empty(t, *f.calls)
		})
	}

	t.Run("知らない検査は誤りで、子を起動しない", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, nil, nil, true)
		require.ErrorIs(t, gate([]string{"-make", "make", "tf-fmt-check"}, f.d), errUnknownCheck)
		assert.Empty(t, *f.calls)
	})

	usage := []struct {
		name string
		args []string
	}{
		{"-make が無ければ誤り", []string{"go-test"}},
		{"検査が無ければ誤り", []string{"-make", "make"}},
		{"検査が2つなら誤り", []string{"-make", "make", "go-test", "tf-lint"}},
		{"知らないフラグは誤り", []string{"-x", "-make", "make", "go-test"}},
	}

	for _, tc := range usage {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 0, nil, nil, true)
			require.ErrorIs(t, gate(tc.args, f.d), errUsage)
			assert.Empty(t, *f.calls)
		})
	}

	t.Run("検査ごとの make の引数・任せる先・並列度のつまみは .lefthook.yaml の元の run の行のとおり", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, map[string]check{
			"go-test":              {goals: []string{"go-test"}, ci: "go-test"},
			"tf-validate-test":     {goals: []string{"-k", "tf-validate", "tf-test", "tf-policy", "check-plan-expected"}, ci: "terraform-gates", jobs: true},
			"tf-lint":              {goals: []string{"tf-lint"}, ci: "terraform-gates"},
			"infra-code-gate":      {goals: []string{"-k", "infra-code-gate"}, ci: "infra-code-gate"},
			"resource-order-check": {goals: []string{"-k", "resource-order-check"}, ci: "terraform-gates"},
			"layer-check":          {goals: []string{"-k", "layer-check"}, ci: "terraform-gates"},
			"root-check":           {goals: []string{"-k", "root-check"}, ci: "terraform-gates"},
		}, checks)
	})

	for name, c := range checks {
		t.Run("defer で "+name+" は自分の CI の paths だけに当たれば任せ、別の検査の paths だけなら手元で起動する", func(t *testing.T) {
			t.Parallel()

			own, other := "usecases/x/main.tf", "scripts/a.go"
			if c.ci == "go-test" {
				own, other = other, own
			}

			f := newFixture(t, 16, nil, nil, true)
			f.d.staged = func() ([]string, error) { return []string{own}, nil }
			require.NoError(t, gate([]string{"-make", "make", name}, f.d))
			assert.Empty(t, *f.calls)
			assert.Contains(t, f.out.String(), "（"+c.ci+".yaml）に任せました")

			g := newFixture(t, 16, nil, nil, true)
			g.d.staged = func() ([]string, error) { return []string{other}, nil }
			require.NoError(t, gate([]string{"-make", "make", name}, g.d))
			assert.Equal(t, []childCall{{"make", c.goals}}, *g.calls)
		})
	}

	degenerate := []struct {
		name string
		cpus int
		load func() (float64, error)
	}{
		{"CPU の数が 0", 0, func() (float64, error) { return 246, nil }},
		{"load average が壊れている", 16, func() (float64, error) {
			return readLoad("darwin", func() ([]byte, error) { return []byte("{ NaN }"), nil }, "")
		}},
	}

	for _, tc := range degenerate {
		t.Run(tc.name+"なら normal として元の make を1回起動する", func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 0, nil, nil, true)
			f.d.cpus = tc.cpus
			f.d.load = tc.load
			require.NoError(t, gate([]string{"-make", "make", "go-test"}, f.d))
			assert.Equal(t, []childCall{{"make", []string{"go-test"}}}, *f.calls)
			assert.Contains(t, f.out.String(), " band=normal ")
		})
	}

	t.Run("limited の帯で worktree の一覧が読めなければ並列度 1", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		testenv.RemoveUnder(t, f.d.root, ".git/worktrees")
		require.NoError(t, os.WriteFile(filepath.Join(f.d.root, ".git", "worktrees"), nil, 0o644))
		require.NoError(t, gate([]string{"-make", "make", "tf-validate-test"}, f.d))
		require.Len(t, *f.calls, 1)
		assert.Contains(t, (*f.calls)[0].args, "TF_GATES_JOBS=1")
		assert.Contains(t, f.out.String(), " active=unknown(")
	})
}

func Test_measure(t *testing.T) {
	t.Parallel()

	t.Run("load・CPU・動いている worktree を集める", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 7, nil, nil, true)
		m := measure(f.d)
		require.NoError(t, m.loadErr)
		require.NoError(t, m.actErr)
		assert.InDelta(t, 7, m.load, 1e-9)
		assert.Equal(t, 16, m.cpus)
		assert.Equal(t, 6, m.active)
	})

	t.Run("読めなかったものは誤りとして持つ", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, errLoadFormat, nil, true)
		testenv.RemoveUnder(t, f.d.root, ".git")
		m := measure(f.d)
		require.ErrorIs(t, m.loadErr, errLoadFormat)
		require.Error(t, m.actErr)
	})
}

func Test_activeOrUnknown(t *testing.T) {
	t.Parallel()

	t.Run("数えられたならその数", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 6, activeOrUnknown(measurement{active: 6}))
	})

	t.Run("数えられなければ -1", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, -1, activeOrUnknown(measurement{active: 6, actErr: errGitPointer}))
	})
}

func Test_limitGoals(t *testing.T) {
	t.Parallel()

	t.Run("並列度のつまみを持つ検査には TF_GATES_JOBS を足し、絞った並列度を書く", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		c := checks["tf-validate-test"]
		goals, err := limitGoals("tf-validate-test", c, c.goals, measure(f.d), f.d)
		require.NoError(t, err)
		assert.Equal(t, []string{"-k", "tf-validate", "tf-test", "tf-policy", "check-plan-expected", "TF_GATES_JOBS=2"}, goals)
		assert.True(t, strings.HasPrefix(f.out.String(), "load-band: tf-validate-test を手元で実行します（負荷が高いので並列度を 2 に絞ります）\nreason=load-threshold band=limited "))
		assert.Contains(t, f.out.String(), " jobs=2\n")
	})

	t.Run("呼び出し元が TF_GATES_JOBS を決めていれば goals を変えない", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		f.env["TF_GATES_JOBS"] = "1"
		c := checks["tf-validate-test"]
		goals, err := limitGoals("tf-validate-test", c, c.goals, measure(f.d), f.d)
		require.NoError(t, err)
		assert.Equal(t, c.goals, goals)
		assert.Contains(t, f.out.String(), "（負荷は高いが、この検査の並列度は変えません）\n")
		assert.Contains(t, f.out.String(), " jobs=none\n")
	})

	t.Run("並列度のつまみの無い検査は goals を変えない", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		c := checks["go-test"]
		goals, err := limitGoals("go-test", c, c.goals, measure(f.d), f.d)
		require.NoError(t, err)
		assert.Equal(t, []string{"go-test"}, goals)
	})

	t.Run("書けなければ誤り", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		f.d.out = failWriter{}
		c := checks["tf-validate-test"]
		_, err := limitGoals("tf-validate-test", c, c.goals, measure(f.d), f.d)
		require.ErrorIs(t, err, errClosed)
	})
}

func Test_reasonLine(t *testing.T) {
	t.Parallel()

	t.Run("並列度を変えていなければ jobs=none", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t,
			"reason=load-threshold band=normal load1=7.5 cpus=16 ratio=0.4688 limited_at=0.75 defer_at=1 active=6 window=1h0m0s jobs=none",
			reasonLine(bandNormal, measurement{load: 7.5, cpus: 16, active: 6}, 0))
	})

	t.Run("並列度を変えたなら jobs に値", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, reasonLine(bandLimited, measurement{load: 12, cpus: 16, active: 6}, 2), " jobs=2")
	})

	t.Run("CPU の数が 0 なら ratio は unknown", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, reasonLine(bandNormal, measurement{load: 12}, 0), " ratio=unknown ")
	})
}

// errClosed は、failWriter が返す誤り。
var errClosed = errors.New("closed")

// failWriter は、ok 回の書き込みを受けて rec へ写し、その後は errClosed で失敗させる。
type failWriter struct {
	ok  *int
	rec *bytes.Buffer
}

func (w failWriter) Write(p []byte) (int, error) {
	if w.ok != nil && *w.ok > 0 {
		*w.ok--

		if w.rec != nil {
			w.rec.Write(p)
		}

		return len(p), nil
	}

	return 0, errClosed
}

// failAfter は、n 回の書き込みを受けて rec へ写してから失敗する writer を返します。
func failAfter(n int, rec *bytes.Buffer) failWriter { return failWriter{ok: &n, rec: rec} }

func Test_printLines(t *testing.T) {
	t.Parallel()

	t.Run("1行ずつ改行を付けて書く", func(t *testing.T) {
		t.Parallel()

		var b bytes.Buffer
		require.NoError(t, printLines(&b, "a", "b"))
		assert.Equal(t, "a\nb\n", b.String())
	})

	t.Run("書けなければ誤り", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, printLines(failWriter{}, "a"), errClosed)
	})
}

func Test_failWriter_Write(t *testing.T) {
	t.Parallel()

	t.Run("必ず失敗する", func(t *testing.T) {
		t.Parallel()

		_, err := failWriter{}.Write([]byte("x"))
		require.ErrorIs(t, err, errClosed)
	})

	t.Run("受ける回数を使い切るまでは成功する", func(t *testing.T) {
		t.Parallel()

		rec := &bytes.Buffer{}
		w := failAfter(1, rec)
		n, err := w.Write([]byte("ab"))
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		assert.Equal(t, "ab", rec.String())

		_, err = w.Write([]byte("x"))
		require.ErrorIs(t, err, errClosed)
		assert.Equal(t, "ab", rec.String())
	})
}

func Test_runChild(t *testing.T) {
	t.Parallel()

	t.Run("成功した子は nil", func(t *testing.T) {
		t.Parallel()

		bin := filepath.Join(t.TempDir(), "ok")
		fakeexec.Write(t, bin, "#!/bin/sh\nexit 0\n", 0o755)
		require.NoError(t, runChild(bin, []string{"a"}))
	})

	t.Run("子の終了コードを ExitError で返す", func(t *testing.T) {
		t.Parallel()

		bin := filepath.Join(t.TempDir(), "ng")
		fakeexec.Write(t, bin, "#!/bin/sh\nexit 3\n", 0o755)

		var exitErr *exec.ExitError
		require.ErrorAs(t, runChild(bin, nil), &exitErr)
		assert.Equal(t, 3, exitErr.ExitCode())
	})

	t.Run("起動できなければ誤り", func(t *testing.T) {
		t.Parallel()
		require.Error(t, runChild(filepath.Join(t.TempDir(), "missing"), nil))
	})
}

func Test_childExitCode(t *testing.T) {
	t.Parallel()

	runScript := func(t *testing.T, script string) error {
		t.Helper()

		bin := filepath.Join(t.TempDir(), "child")
		fakeexec.Write(t, bin, "#!/bin/sh\n"+script+"\n", 0o755)

		return runChild(bin, nil)
	}

	t.Run("子の終了コードを返す", func(t *testing.T) {
		t.Parallel()

		code, ok := childExitCode(runScript(t, "exit 3"))
		assert.True(t, ok)
		assert.Equal(t, 3, code)
	})

	t.Run("シグナルで終わった子は 128+シグナル番号", func(t *testing.T) {
		t.Parallel()

		code, ok := childExitCode(runScript(t, "kill -TERM $$"))
		assert.True(t, ok)
		assert.Equal(t, 128+15, code)
	})

	t.Run("子の失敗でない誤りは対象外", func(t *testing.T) {
		t.Parallel()

		_, ok := childExitCode(errors.New("x"))
		assert.False(t, ok)
	})

	t.Run("nil は対象外", func(t *testing.T) {
		t.Parallel()

		_, ok := childExitCode(nil)
		assert.False(t, ok)
	})
}

func Test_newFakeIndex(t *testing.T) {
	t.Parallel()

	t.Run("checks.json と workflow を通常のファイルとして持つ", func(t *testing.T) {
		t.Parallel()

		f := newFakeIndex("{}", "a.yaml")
		assert.True(t, f.items[".github/settings/checks.json"].regular())
		assert.True(t, f.items[".github/workflows/a.yaml"].regular())
	})

	t.Run("空の宣言なら checks.json を持たない", func(t *testing.T) {
		t.Parallel()

		_, ok := newFakeIndex("").items[".github/settings/checks.json"]
		assert.False(t, ok)
	})
}

func Test_fakeIndex_entries(t *testing.T) {
	t.Parallel()

	t.Run("項と誤りをそのまま返す", func(t *testing.T) {
		t.Parallel()

		f := newFakeIndex("{}")
		f.err = errClosed
		got, err := f.entries()
		require.ErrorIs(t, err, errClosed)
		assert.Len(t, got, 1)
	})
}

func Test_fakeIndex_blob(t *testing.T) {
	t.Parallel()

	t.Run("在る blob を返し、無ければ誤り", func(t *testing.T) {
		t.Parallel()

		f := newFakeIndex("{}")
		got, err := f.blob("decl", 10)
		require.NoError(t, err)
		assert.Equal(t, "{}", string(got))

		_, err = f.blob("missing", 10)
		require.ErrorIs(t, err, errIndexEntry)
	})
}
