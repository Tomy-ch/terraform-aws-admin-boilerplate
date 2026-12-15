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
		require.Error(t, base(os.Environ(), (&fakeGit{present: true, archive: tarOf(t, nil)}).run, sha, t.TempDir(), io.Discard))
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
			base: []map[string]any{blockJSON("usecases/a/main.tf", "module", []string{"m"}, map[string]string{"source": `"./x"`})},
			head: []map[string]any{blockJSON("usecases/a/main.tf", "module", []string{"m"}, map[string]string{"source": `"./y"`})},
			want: []string{"a"},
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
}

func Test_readDoc(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	for name, body := range map[string]string{"JSON でない": "x", "files が無い": `{"blocks":[]}`, "blocks が無い": `{"files":[{"path":"a"}]}`, "files が0件": `{"files":[],"blocks":[]}`} {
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
}

func Test_signature(t *testing.T) {
	t.Parallel()

	t.Run("最上位の count・for_each・source・depends_on だけを字面にする", func(t *testing.T) {
		t.Parallel()

		var b block
		require.NoError(t, json.Unmarshal([]byte(`{"attributes":[
{"path":"count","parent":-1,"expr":{}},{"path":"source","parent":-1,"expr":"./m"},
{"path":"depends_on","parent":-1,"expr":{},"refs":[{"root":"aws_x","steps":[{"name":"y"}]}]},
{"path":"for_each","parent":0,"expr":{}},{"path":"bucket","parent":-1,"expr":"b"}]}`), &b))
		assert.Equal(t, `count depends_on=aws_x.y source="./m"`, signature(b))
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

	t.Run("push なら、同じブランチで最後に成功した run の head を書く", func(t *testing.T) {
		t.Parallel()

		var asked string
		get := func(u string) ([]byte, error) {
			asked = u
			return []byte(`{"workflow_runs":[{"head_sha":"` + sha + `"}]}`), nil
		}
		out := filepath.Join(t.TempDir(), "base.txt")
		require.NoError(t, pick(envOf(pushEnv), get, out, io.Discard))
		raw, _ := os.ReadFile(out)
		assert.Equal(t, sha, string(raw))
		assert.Equal(t, apiRoot+"/repos/o/r/actions/workflows/terraform-test-sandbox.yaml/runs?status=success&branch=release%2Fv0.2.0&per_page=1", asked)
	})

	for name, c := range map[string]struct {
		env  map[string]string
		body string
	}{
		"手動の起動":        {map[string]string{"GITHUB_EVENT_NAME": "workflow_dispatch"}, ""},
		"成功した run が無い": {pushEnv, `{"workflow_runs":[]}`},
	} {
		t.Run(name+"なら、空のファイルを書く", func(t *testing.T) {
			t.Parallel()

			get := func(string) ([]byte, error) {
				if c.body == "" {
					t.Error("REST を読んだ")
				}
				return []byte(c.body), nil
			}
			out := filepath.Join(t.TempDir(), "base.txt")
			require.NoError(t, pick(envOf(c.env), get, out, io.Discard))
			raw, err := os.ReadFile(out)
			require.NoError(t, err)
			assert.Empty(t, raw)
		})
	}

	for name, c := range map[string]struct {
		env  map[string]string
		body string
		err  error
		want error
	}{
		"起動の名前が無い":       {map[string]string{}, "", nil, errEnv},
		"リポジトリの形でない":     {map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REPOSITORY": "x", "GITHUB_REF_NAME": "r"}, "", nil, errEnv},
		"REST の失敗":       {pushEnv, "", errAPI, errAPI},
		"一覧の形でない":        {pushEnv, `{}`, nil, errAPI},
		"head_sha の形でない": {pushEnv, `{"workflow_runs":[{"head_sha":"HEAD"}]}`, nil, errAPI},
	} {
		t.Run(name+"なら、何も書かずに落とす", func(t *testing.T) {
			t.Parallel()

			get := func(string) ([]byte, error) { return []byte(c.body), c.err }
			out := filepath.Join(t.TempDir(), "base.txt")
			require.ErrorIs(t, pick(envOf(c.env), get, out, io.Discard), c.want)
			assert.NoFileExists(t, out)
		})
	}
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
		})
	}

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
