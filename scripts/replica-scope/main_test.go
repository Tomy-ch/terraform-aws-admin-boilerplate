package main

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"terraform-aws-boilerplate/scripts/lib/gittree"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sha = "1111111111111111111111111111111111111111"

// tarOf は、名前と中身の組の tar を返す。
func tarOf(t *testing.T, files map[string]string) []byte {
	t.Helper()

	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for name, body := range files {
		require.NoError(t, w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(body))}))
		_, err := w.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())

	return b.Bytes()
}

type fakeGit struct {
	present bool
	archive []byte
	calls   []string
}

func (f *fakeGit) run(_ []string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	switch args[0] {
	case "cat-file":
		if !f.present {
			return nil, errors.New("missing")
		}
		return nil, nil
	case "archive":
		if f.archive == nil {
			return nil, errors.New("archive")
		}
		return f.archive, nil
	}

	return nil, errors.New("unexpected")
}

// blockJSON は、hcl-input の最上位の block の1つ。attrs は 最上位の属性の path と式（JSON）と depends_on の参照の root。
func blockJSON(file, typ string, labels []string, attrs map[string]string, deps ...string) map[string]any {
	var as []map[string]any
	for p, e := range attrs {
		as = append(as, map[string]any{"path": p, "parent": -1, "expr": json.RawMessage(e), "refs": []any{}})
	}
	if len(deps) > 0 {
		var refs []map[string]any
		for _, d := range deps {
			root, rest, _ := strings.Cut(d, ".")
			refs = append(refs, map[string]any{"root": root, "steps": []map[string]string{{"name": rest}}})
		}
		as = append(as, map[string]any{"path": "depends_on", "parent": -1, "expr": json.RawMessage(`{}`), "refs": refs})
	}
	if as == nil {
		as = []map[string]any{}
	}

	return map[string]any{"file": file, "type": typ, "labels": labels, "attributes": as}
}

func writeDoc(t *testing.T, dir string, blocks ...map[string]any) string {
	t.Helper()

	raw, err := json.Marshal(map[string]any{"files": []map[string]string{{"path": "x.tf"}}, "blocks": blocks})
	require.NoError(t, err)
	p := filepath.Join(dir, "doc-"+strings.ReplaceAll(t.Name(), "/", "_")+".json")
	require.NoError(t, os.WriteFile(p, raw, 0o600))

	return p
}

func declDirWith(t *testing.T, usecases ...string) string {
	t.Helper()

	dir := t.TempDir()
	for _, u := range usecases {
		require.NoError(t, os.WriteFile(filepath.Join(dir, u+".json"), []byte("{}"), 0o600))
	}

	return dir
}

func readOut(t *testing.T, p string) []string {
	t.Helper()

	raw, err := os.ReadFile(p)
	require.NoError(t, err)

	var got []string
	require.NoError(t, json.Unmarshal(raw, &got))

	return got
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("all は、比べずに宣言のすべての use case を書く", func(t *testing.T) {
		t.Parallel()

		out := filepath.Join(t.TempDir(), "t.json")
		require.NoError(t, run([]string{"all", "-decls", declDirWith(t, "b", "a"), "-out", out}, nil, nil, io.Discard))
		assert.Equal(t, []string{"a", "b"}, readOut(t, out))
	})

	t.Run("all は宣言が0件なら、配列を書かずに errInput", func(t *testing.T) {
		t.Parallel()

		out := filepath.Join(t.TempDir(), "t.json")
		require.ErrorIs(t, run([]string{"all", "-decls", t.TempDir(), "-out", out}, nil, nil, io.Discard), errInput)
		assert.NoFileExists(t, out)
	})

	for name, args := range map[string][]string{
		"引数が無い":      nil,
		"知らない入口":     {"x", "-out", "o"},
		"欠けた flag":   {"all", "-out", "o"},
		"空の flag":    {"all", "-decls", "", "-out", "o"},
		"余分な引数":      {"all", "-decls", "d", "-out", "o", "x"},
		"入口に無い flag": {"all", "-decls", "d", "-out", "o", "-sha", sha},
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, run(args, nil, nil, io.Discard), errUsage)
		})
	}
}

func Test_base(t *testing.T) {
	t.Parallel()

	t.Run("手元の commit の木を取り出す", func(t *testing.T) {
		t.Parallel()

		g := &fakeGit{present: true, archive: tarOf(t, map[string]string{"usecases/a/main.tf": "x"})}
		dir := t.TempDir()
		require.NoError(t, base(os.Environ(), g.run, sha, dir, io.Discard))
		assert.FileExists(t, filepath.Join(dir, "usecases/a/main.tf"))
		assert.Equal(t, []string{"cat-file -e " + sha + "^{commit}", "archive " + sha + " -- usecases modules " + declDir}, g.calls)
	})

	t.Run("commit が手元に無ければ、取り出さずに errBase", func(t *testing.T) {
		t.Parallel()

		g := &fakeGit{}
		require.ErrorIs(t, base(os.Environ(), g.run, sha, t.TempDir(), io.Discard), errBase)
		assert.Len(t, g.calls, 1)
	})

	t.Run("SHA の形でなければ git を起動せずに errUsage", func(t *testing.T) {
		t.Parallel()

		g := &fakeGit{}
		require.ErrorIs(t, base(os.Environ(), g.run, "HEAD", t.TempDir(), io.Discard), errUsage)
		assert.Empty(t, g.calls)
	})

	t.Run("archive の失敗は errGit、空の木は落とす", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, base(os.Environ(), (&fakeGit{present: true}).run, sha, t.TempDir(), io.Discard), errGit)
		require.ErrorIs(t, base(os.Environ(), (&fakeGit{present: true, archive: tarOf(t, nil)}).run, sha, t.TempDir(), io.Discard), gittree.ErrTree)
	})

	t.Run("SHA は40桁と64桁だけを受け付ける", func(t *testing.T) {
		t.Parallel()

		for _, n := range []int{40, 64} {
			g := &fakeGit{}
			require.ErrorIs(t, base(os.Environ(), g.run, strings.Repeat("a", n), t.TempDir(), io.Discard), errBase, n)
		}
		for _, n := range []int{39, 41, 63, 65} {
			g := &fakeGit{}
			require.ErrorIs(t, base(os.Environ(), g.run, strings.Repeat("a", n), t.TempDir(), io.Discard), errUsage, n)
			assert.Empty(t, g.calls, n)
		}
	})
}

func Test_compare(t *testing.T) {
	t.Parallel()

	res := func(uc, name string, attrs map[string]string, deps ...string) map[string]any {
		return blockJSON("usecases/"+uc+"/main.tf", "resource", []string{"aws_s3_bucket", name}, attrs, deps...)
	}

	cases := map[string]struct {
		base, head []map[string]any
		baseDecls  []string
		want       []string
	}{
		"何も変わらなければ空": {
			base: []map[string]any{res("a", "x", nil)}, head: []map[string]any{res("a", "x", nil)}, want: []string{},
		},
		"属性の値だけの変更は選ばない": {
			base: []map[string]any{res("a", "x", map[string]string{"bucket": `"p"`})}, head: []map[string]any{res("a", "x", map[string]string{"bucket": `"q"`})}, want: []string{},
		},
		"resource の追加は、その use case だけ": {
			base: []map[string]any{res("a", "x", nil)}, head: []map[string]any{res("a", "x", nil), res("a", "y", nil)}, want: []string{"a"},
		},
		"depends_on の変更": {
			base: []map[string]any{res("b", "x", nil)}, head: []map[string]any{res("b", "x", nil, "aws_kms_key.k")}, want: []string{"b"},
		},
		"count の有無の変更": {
			base: []map[string]any{res("a", "x", nil)}, head: []map[string]any{res("a", "x", map[string]string{"count": `1`})}, want: []string{"a"},
		},
		"module の source の変更": {
			base: []map[string]any{blockJSON("usecases/a/main.tf", "module", []string{"m"}, map[string]string{"source": `{"kind":"literal","value":"./x"}`})},
			head: []map[string]any{blockJSON("usecases/a/main.tf", "module", []string{"m"}, map[string]string{"source": `{"kind":"literal","value":"./y"}`})},
			want: []string{"a"},
		},
		"最上位の for_each の追加": {
			base: []map[string]any{res("a", "x", nil)}, head: []map[string]any{res("a", "x", map[string]string{"for_each": `{}`})}, want: []string{"a"},
		},
		"modules の宣言の変更は、すべての use case": {
			base: []map[string]any{blockJSON("modules/s3/main.tf", "resource", []string{"aws_s3_bucket", "x"}, nil)},
			head: []map[string]any{blockJSON("modules/s3/main.tf", "resource", []string{"aws_s3_bucket", "y"}, nil)},
			want: []string{"a", "b"},
		},
		"複製の fixture の変更は、その use case": {
			base: []map[string]any{blockJSON("usecases/b/tests/integration/replica/main.tf", "module", []string{"r"}, nil)},
			head: []map[string]any{}, want: []string{"b"},
		},
		"reference・docs・ほかの tests の変更は選ばない": {
			base: []map[string]any{blockJSON("usecases/a/reference/main.tf", "module", []string{"r"}, nil), blockJSON("usecases/a/tests/unit/main.tf", "resource", []string{"x", "y"}, nil)},
			head: []map[string]any{}, want: []string{},
		},
		"base に宣言の無い use case は選ぶ": {
			base: []map[string]any{}, head: []map[string]any{}, baseDecls: []string{"a"}, want: []string{"b"},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			bp := writeDoc(t, dir, c.base...)
			hp := writeDoc(t, t.TempDir(), c.head...)
			baseDecls := c.baseDecls
			if baseDecls == nil {
				baseDecls = []string{"a", "b"}
			}
			out := filepath.Join(dir, "t.json")
			require.NoError(t, compare(bp, hp, declDirWith(t, baseDecls...), declDirWith(t, "a", "b"), out, io.Discard))
			assert.Equal(t, c.want, readOut(t, out))
		})
	}

	t.Run("読めない入力は、配列を書かずに errInput", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		good := writeDoc(t, dir, res("a", "x", nil))
		bad := filepath.Join(dir, "bad.json")
		require.NoError(t, os.WriteFile(bad, []byte(`{"blocks":[]}`), 0o600))
		out := filepath.Join(dir, "t.json")

		for _, c := range [][2]string{{bad, good}, {good, bad}, {filepath.Join(dir, "none"), good}} {
			require.ErrorIs(t, compare(c[0], c[1], declDirWith(t, "a"), declDirWith(t, "a"), out, io.Discard), errInput)
		}
		require.ErrorIs(t, compare(good, good, declDirWith(t, "a"), t.TempDir(), out, io.Discard), errInput)
		assert.NoFileExists(t, out)
	})

	for name, decls := range map[string]func(t *testing.T) string{
		"比較元の宣言が0件":       func(t *testing.T) string { return t.TempDir() },
		"比較元の宣言の置き場を読めない": func(t *testing.T) string { return filepath.Join(t.TempDir(), "none") },
	} {
		t.Run(name+"なら、配列を書かずに errInput", func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			good := writeDoc(t, dir, res("a", "x", nil))
			out := filepath.Join(dir, "t.json")
			require.ErrorIs(t, compare(good, good, decls(t), declDirWith(t, "a"), out, io.Discard), errInput)
			assert.NoFileExists(t, out)
		})
	}
}

func Test_readDoc(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	t.Run("block が0件の JSON は読む", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "empty.json")
		require.NoError(t, os.WriteFile(p, []byte(`{"files":[{"path":"a"}],"blocks":[]}`), 0o600))
		d, err := readDoc(p)
		require.NoError(t, err)
		assert.Empty(t, *d.Blocks)
	})

	for name, body := range map[string]string{
		"JSON でない": "x", "files が無い": `{"blocks":[]}`, "blocks が無い": `{"files":[{"path":"a"}]}`, "files が0件": `{"files":[],"blocks":[]}`,
		"block の種別を読めない": `{"files":[{"path":"a"}],"blocks":[{}]}`, "block の file が無い": `{"files":[{"path":"a"}],"blocks":[{"type":"resource"}]}`,
	} {
		t.Run(name+"なら errInput", func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(dir, strings.ReplaceAll(name, " ", "_")+".json")
			require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
			_, err := readDoc(p)
			require.ErrorIs(t, err, errInput)
		})
	}
}

func Test_declared(t *testing.T) {
	t.Parallel()

	t.Run("json の名前を use case として名前の順に返し、ほかは見ない", func(t *testing.T) {
		t.Parallel()

		dir := declDirWith(t, "b", "a")
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), nil, 0o600))
		got, err := declared(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, got)
	})

	for name, dir := range map[string]func(t *testing.T) string{
		"置き場が無い":         func(t *testing.T) string { return filepath.Join(t.TempDir(), "none") },
		"宣言が0件":          func(t *testing.T) string { return t.TempDir() },
		"use case の形でない": func(t *testing.T) string { return declDirWith(t, "A_B") },
	} {
		t.Run(name+"なら errInput", func(t *testing.T) {
			t.Parallel()
			_, err := declared(dir(t))
			require.ErrorIs(t, err, errInput)
		})
	}
}

func Test_scopeOf(t *testing.T) {
	t.Parallel()

	for f, want := range map[string]string{
		"usecases/a/main.tf": "a", "usecases/a/internal/x/main.tf": "a", "usecases/a/tests/integration/replica/main.tf": "a",
		"modules/s3/main.tf": modulesScope, "usecases/a/reference/main.tf": "", "usecases/a/docs/x.tf": "",
		"usecases/a/tests/unit/main.tf": "", "modules/s3/tests/x.tf": "", "env/dev/main.tf": "", "usecases/a": "",
	} {
		t.Run(f, func(t *testing.T) {
			t.Parallel()
			got, ok := scopeOf(f)
			assert.Equal(t, want != "", ok)
			if ok {
				assert.Equal(t, want, got)
			}
		})
	}
}

func Test_signatures(t *testing.T) {
	t.Parallel()

	t.Run("resource・module・data だけを範囲とディレクトリと鍵で数える", func(t *testing.T) {
		t.Parallel()

		got := signatures(doc{Blocks: &[]block{
			{File: "usecases/a/main.tf", Type: "resource", Labels: []string{"t", "x"}},
			{File: "usecases/a/main.tf", Type: "locals"},
			{File: "usecases/a/x/main.tf", Type: "data", Labels: []string{"t", "x"}},
			{File: "env/dev/main.tf", Type: "resource", Labels: []string{"t", "x"}},
		}})
		assert.Equal(t, map[string]map[string]string{"a": {"usecases/a resource t.x": "", "usecases/a/x data t.x": ""}}, got)
	})

	t.Run("同じ鍵の block（override のファイル）は、すべての字面をつなぐ", func(t *testing.T) {
		t.Parallel()

		var base, over block
		require.NoError(t, json.Unmarshal([]byte(`{"file":"usecases/a/main.tf","type":"resource","labels":["t","x"],"attributes":[{"path":"count","parent":-1,"expr":{}}]}`), &base))
		require.NoError(t, json.Unmarshal([]byte(`{"file":"usecases/a/override.tf","type":"resource","labels":["t","x"],"attributes":[]}`), &over))
		got := signatures(doc{Blocks: &[]block{base, over}})
		assert.Equal(t, map[string]map[string]string{"a": {"usecases/a resource t.x": "count | "}}, got)
		changed := signatures(doc{Blocks: &[]block{{File: base.File, Type: "resource", Labels: base.Labels}, over}})
		assert.NotEqual(t, got, changed)
	})
}

func Test_signature(t *testing.T) {
	t.Parallel()

	t.Run("最上位の count・for_each・source・depends_on だけを字面にする", func(t *testing.T) {
		t.Parallel()

		var b block
		require.NoError(t, json.Unmarshal([]byte(`{"type":"module","attributes":[
{"path":"count","parent":-1,"expr":{}},{"path":"source","parent":-1,"expr":"./m"},
{"path":"depends_on","parent":-1,"expr":{},"refs":[{"root":"aws_x","steps":[{"name":"y"}]}]},
{"path":"for_each","parent":0,"expr":{}},{"path":"bucket","parent":-1,"expr":"b"}]}`), &b))
		assert.Equal(t, `count depends_on=aws_x[{"name":"y"}] source="./m"`, signature(b))
	})

	t.Run("depends_on の参照の添字の違いを分ける", func(t *testing.T) {
		t.Parallel()

		sig := func(index string) string {
			var b block
			require.NoError(t, json.Unmarshal([]byte(`{"type":"resource","attributes":[{"path":"depends_on","parent":-1,"expr":{},"refs":[
{"root":"module","steps":[{"kind":"attr","name":"w"},{"kind":"index","index":{"form":"literal","value":`+index+`}}]}]}]}`), &b))
			return signature(b)
		}
		assert.NotEqual(t, sig("0"), sig("1"))
	})

	t.Run("resource と data の source という名前の引数は字面にしない", func(t *testing.T) {
		t.Parallel()

		for _, typ := range []string{"resource", "data"} {
			var b block
			require.NoError(t, json.Unmarshal([]byte(`{"type":"`+typ+`","attributes":[{"path":"source","parent":-1,"expr":"x"}]}`), &b))
			assert.Empty(t, signature(b), typ)
		}
	})
}

func Test_write(t *testing.T) {
	t.Parallel()

	t.Run("nil は空の配列にする", func(t *testing.T) {
		t.Parallel()

		out := filepath.Join(t.TempDir(), "t.json")
		require.NoError(t, write(out, nil, "x", io.Discard))
		assert.Equal(t, "[]\n", func() string { b, _ := os.ReadFile(out); return string(b) }())
	})

	t.Run("書けなければ errInput", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, write(filepath.Join(t.TempDir(), "none", "t.json"), []string{"a"}, "x", io.Discard), errInput)
	})
}

func Test_execGit(t *testing.T) {
	t.Parallel()

	t.Run("git の stdout を返し、失敗は起動した引数を添えて返す", func(t *testing.T) {
		t.Parallel()

		out, err := execGit(os.Environ(), "--version")
		require.NoError(t, err)
		assert.Contains(t, string(out), "git version")

		dir := t.TempDir()
		_, err = execGit(append(os.Environ(), "GIT_DIR="+filepath.Join(dir, ".git")), "cat-file", "-e", sha+"^{commit}")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "git cat-file -e")
	})
}

func envOf(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }

func Test_getenvOf(t *testing.T) {
	t.Parallel()

	t.Run("名前の値を返し、無ければ空文字", func(t *testing.T) {
		t.Parallel()

		get := getenvOf([]string{"A=b=c", "AB=d"})
		assert.Equal(t, "b=c", get("A"))
		assert.Empty(t, get("X"))
	})
}

func Test_pick(t *testing.T) {
	t.Parallel()

	pushEnv := map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REPOSITORY": "o/r", "GITHUB_REF_NAME": "release/v0.2.0"}
	repoURL := apiRoot + "/repos/o/r"
	runsURL := apiRoot + "/repos/o/r/actions/workflows/terraform-test-sandbox.yaml/runs?status=success&branch=release%2Fv0.2.0&per_page=1"
	repoBody := `{"default_branch":"release/v0.2.0"}`

	// rest は、URL ごとの本文と失敗を返す getFunc。表に無い URL を読めば失敗にする。
	rest := func(t *testing.T, bodies map[string]string, errs map[string]error) getFunc {
		t.Helper()
		return func(u string) ([]byte, error) {
			if e, ok := errs[u]; ok {
				return nil, e
			}
			b, ok := bodies[u]
			if !ok {
				t.Errorf("表に無い URL を読んだ: %s", u)
			}
			return []byte(b), nil
		}
	}
	read := func(t *testing.T, p string) string {
		t.Helper()
		raw, err := os.ReadFile(p)
		require.NoError(t, err)
		return string(raw)
	}

	t.Run("デフォルトブランチへの push なら、同じブランチで最後に成功した run の head を書く", func(t *testing.T) {
		t.Parallel()

		out := filepath.Join(t.TempDir(), "base.txt")
		var msg strings.Builder
		require.NoError(t, pick(envOf(pushEnv), rest(t, map[string]string{repoURL: repoBody, runsURL: `{"workflow_runs":[{"head_sha":"` + sha + `"}]}`}, nil), out, &msg))
		assert.Equal(t, sha, read(t, out))
		assert.NotContains(t, msg.String(), "::warning::")
	})

	for name, c := range map[string]struct {
		env    map[string]string
		bodies map[string]string
	}{
		"手動の起動":        {map[string]string{"GITHUB_EVENT_NAME": "workflow_dispatch"}, nil},
		"成功した run が無い": {pushEnv, map[string]string{repoURL: repoBody, runsURL: `{"workflow_runs":[]}`}},
	} {
		t.Run(name+"なら、警告なしに空のファイルを書く", func(t *testing.T) {
			t.Parallel()

			out := filepath.Join(t.TempDir(), "base.txt")
			var msg strings.Builder
			require.NoError(t, pick(envOf(c.env), rest(t, c.bodies, nil), out, &msg))
			assert.Empty(t, read(t, out))
			assert.NotContains(t, msg.String(), "::warning::")
		})
	}

	for name, c := range map[string]struct {
		bodies map[string]string
		errs   map[string]error
	}{
		"リポジトリを読めない":     {nil, map[string]error{repoURL: errAPI}},
		"リポジトリの形でない":     {map[string]string{repoURL: `{}`}, nil},
		"run の一覧を読めない":   {map[string]string{repoURL: repoBody}, map[string]error{runsURL: errAPI}},
		"一覧の形でない":        {map[string]string{repoURL: repoBody, runsURL: `{}`}, nil},
		"head_sha の形でない": {map[string]string{repoURL: repoBody, runsURL: `{"workflow_runs":[{"head_sha":"HEAD"}]}`}, nil},
	} {
		t.Run(name+"なら、警告を出して空のファイルを書く（判定を読めなければ全件）", func(t *testing.T) {
			t.Parallel()

			out := filepath.Join(t.TempDir(), "base.txt")
			var msg strings.Builder
			require.NoError(t, pick(envOf(pushEnv), rest(t, c.bodies, c.errs), out, &msg))
			assert.Empty(t, read(t, out))
			assert.Contains(t, msg.String(), "::warning::replica-scope pick: ")
			assert.Contains(t, msg.String(), "比べる相手を読めない（すべての use case）")
		})
	}

	for name, c := range map[string]struct {
		env    map[string]string
		bodies map[string]string
		want   error
	}{
		"起動の名前が無い":          {map[string]string{}, nil, errEnv},
		"リポジトリの形でない環境変数":    {map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REPOSITORY": "x", "GITHUB_REF_NAME": "r"}, nil, errEnv},
		"デフォルトブランチでない push": {pushEnv, map[string]string{repoURL: `{"default_branch":"hotfix/v0.2.1"}`}, errOffDefault},
	} {
		t.Run(name+"なら、何も書かずに落とす", func(t *testing.T) {
			t.Parallel()

			out := filepath.Join(t.TempDir(), "base.txt")
			require.ErrorIs(t, pick(envOf(c.env), rest(t, c.bodies, nil), out, io.Discard), c.want)
			assert.NoFileExists(t, out)
		})
	}

	t.Run("書けなければ errInput", func(t *testing.T) {
		t.Parallel()
		out := filepath.Join(t.TempDir(), "none", "base.txt")
		require.ErrorIs(t, pick(envOf(map[string]string{"GITHUB_EVENT_NAME": "workflow_dispatch"}), rest(t, nil, nil), out, io.Discard), errInput)
	})
}

func Test_lastSuccess(t *testing.T) {
	t.Parallel()

	t.Run("デフォルトブランチを先に確かめてから、run の一覧を読む", func(t *testing.T) {
		t.Parallel()

		var asked []string
		get := func(u string) ([]byte, error) {
			asked = append(asked, u)
			if strings.HasSuffix(u, "/repos/o/r") {
				return []byte(`{"default_branch":"hotfix/v1.0.1"}`), nil
			}
			return []byte(`{"workflow_runs":[]}`), nil
		}
		got, err := lastSuccess(get, "o/r", "hotfix/v1.0.1")
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Equal(t, []string{apiRoot + "/repos/o/r", apiRoot + "/repos/o/r/actions/workflows/terraform-test-sandbox.yaml/runs?status=success&branch=hotfix%2Fv1.0.1&per_page=1"}, asked)
	})

	t.Run("デフォルトブランチでなければ、run の一覧を読まずに errOffDefault", func(t *testing.T) {
		t.Parallel()

		n := 0
		get := func(string) ([]byte, error) { n++; return []byte(`{"default_branch":"release/v0.3.0"}`), nil }
		_, err := lastSuccess(get, "o/r", "release/v0.2.0")
		require.ErrorIs(t, err, errOffDefault)
		assert.Equal(t, 1, n)
	})
}

func Test_publish(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T, body string) (string, string) {
		t.Helper()

		dir := t.TempDir()
		in, gh := filepath.Join(dir, "t.json"), filepath.Join(dir, "out")
		require.NoError(t, os.WriteFile(in, []byte(body), 0o600))
		require.NoError(t, os.WriteFile(gh, []byte("x=1\n"), 0o600))

		return in, gh
	}

	t.Run("配列を GITHUB_OUTPUT の targets に足す", func(t *testing.T) {
		t.Parallel()

		in, gh := setup(t, "[\"a\", \"b\"]\n")
		require.NoError(t, publish(envOf(map[string]string{"GITHUB_OUTPUT": gh}), in, io.Discard))
		raw, _ := os.ReadFile(gh)
		assert.Equal(t, "x=1\ntargets=[\"a\",\"b\"]\n", string(raw))
	})

	for name, body := range map[string]string{"配列でない": `{}`, "null": `null`, "名前の形でない": `["A B"]`} {
		t.Run(name+"なら errInput", func(t *testing.T) {
			t.Parallel()

			in, gh := setup(t, body)
			require.ErrorIs(t, publish(envOf(map[string]string{"GITHUB_OUTPUT": gh}), in, io.Discard), errInput)
			raw, _ := os.ReadFile(gh)
			assert.Equal(t, "x=1\n", string(raw))
		})
	}

	t.Run("選びが0件でも、run publish が targets=[] を足す", func(t *testing.T) {
		t.Parallel()

		in, gh := setup(t, "[]\n")
		require.NoError(t, run([]string{"publish", "-in", in}, []string{"GITHUB_OUTPUT=" + gh}, nil, io.Discard))
		raw, _ := os.ReadFile(gh)
		assert.Equal(t, "x=1\ntargets=[]\n", string(raw))
	})

	t.Run("選びのファイルが無ければ、GITHUB_OUTPUT を変えずに errInput", func(t *testing.T) {
		t.Parallel()

		_, gh := setup(t, "[]")
		require.ErrorIs(t, publish(envOf(map[string]string{"GITHUB_OUTPUT": gh}), filepath.Join(t.TempDir(), "none"), io.Discard), errInput)
		raw, _ := os.ReadFile(gh)
		assert.Equal(t, "x=1\n", string(raw))
	})

	t.Run("GITHUB_OUTPUT が無いか開けなければ errEnv", func(t *testing.T) {
		t.Parallel()

		in, _ := setup(t, `["a"]`)
		require.ErrorIs(t, publish(envOf(nil), in, io.Discard), errEnv)
		require.ErrorIs(t, publish(envOf(map[string]string{"GITHUB_OUTPUT": filepath.Join(t.TempDir(), "none")}), in, io.Discard), errEnv)
	})
}

func Test_httpGet(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)

	t.Run("token を付けて読み、200 でなければ errAPI", func(t *testing.T) {
		t.Parallel()

		body, err := httpGet("tok")(srv.URL)
		require.NoError(t, err)
		assert.Equal(t, "ok", string(body))

		_, err = httpGet("bad")(srv.URL)
		require.ErrorIs(t, err, errAPI)

		_, err = httpGet("tok")("http://127.0.0.1:1/x")
		require.ErrorIs(t, err, errAPI)
	})
}
