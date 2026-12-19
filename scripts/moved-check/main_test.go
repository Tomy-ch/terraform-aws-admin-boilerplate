package main

import (
	"archive/tar"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/gittree"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const parentSHA = "0123456789abcdef0123456789abcdef01234567"

func tarOf(t *testing.T, name, body string) []byte {
	t.Helper()

	var b bytes.Buffer
	w := tar.NewWriter(&b)
	require.NoError(t, w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Typeflag: tar.TypeReg, Size: int64(len(body))}))
	_, err := w.Write([]byte(body))
	require.NoError(t, err)
	require.NoError(t, w.Close())

	return b.Bytes()
}

type fakeGit struct {
	commit  string
	present bool
	archive []byte
	failArc bool
	calls   []string
}

func (f *fakeGit) run(_ []string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, strings.Join(args, " "))
	switch {
	case len(args) == 3 && args[0] == "cat-file" && args[1] == "-p":
		return []byte(f.commit), nil
	case len(args) == 3 && args[0] == "cat-file" && args[1] == "-e":
		if !f.present {
			return nil, xerrors.New("fatal: Not a valid object name")
		}

		return nil, nil
	case args[0] == "archive":
		if f.failArc {
			return nil, xerrors.New("fatal: not a tree object")
		}

		return f.archive, nil
	}

	return nil, xerrors.New("想定外の git: " + strings.Join(args, " "))
}

func commitWith(parents ...string) string {
	var b strings.Builder
	b.WriteString("tree 1111111111111111111111111111111111111111\n")
	for _, p := range parents {
		b.WriteString("parent " + p + "\n")
	}
	b.WriteString("author a <a@example.com> 0 +0000\ncommitter a <a@example.com> 0 +0000\n\nmsg\nparent ffff\n")

	return b.String()
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("最初の親の木を取り出し、比べる範囲だけを archive に渡す", func(t *testing.T) {
			t.Parallel()
			g := &fakeGit{commit: commitWith(parentSHA, "fedcba9876543210fedcba9876543210fedcba98"), present: true, archive: tarOf(t, "env/dev/main.tf", "x")}
			dir := t.TempDir()
			var out bytes.Buffer

			require.NoError(t, run([]string{"base", "-out", dir}, os.Environ(), g.run, &out))

			assert.FileExists(t, filepath.Join(dir, "env", "dev", "main.tf"))
			assert.Equal(t, []string{"cat-file -p HEAD", "cat-file -e " + parentSHA + "^{commit}", "archive " + parentSHA + " -- usecases modules env"}, g.calls)
			assert.Contains(t, out.String(), parentSHA)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			git  *fakeGit
			want error
		}{
			"親が手元に無い（fetch-depth が1）なら落とし、fetch しない": {git: &fakeGit{commit: commitWith(parentSHA)}, want: errParent},
			"parent の行が無い（最初の commit）なら落とす":          {git: &fakeGit{commit: commitWith(), present: true}, want: errParent},
			"parent の行が SHA の形でなければ落とす":              {git: &fakeGit{commit: commitWith("zzzz"), present: true}, want: errParent},
			"archive が失敗すれば落とす":                      {git: &fakeGit{commit: commitWith(parentSHA), present: true, failArc: true}, want: errGit},
			"archive の木が空なら落とす":                      {git: &fakeGit{commit: commitWith(parentSHA), present: true, archive: []byte{}}, want: gittree.ErrTree},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				err := run([]string{"base", "-out", t.TempDir()}, os.Environ(), tt.git.run, io.Discard)
				require.ErrorIs(t, err, tt.want)
				for _, c := range tt.git.calls {
					assert.NotContains(t, c, "fetch", "fetch に退かない")
				}
			})
		}

		t.Run("親が手元に無ければ、archive を起動せずに落とす", func(t *testing.T) {
			t.Parallel()
			g := &fakeGit{commit: commitWith(parentSHA)}
			err := run([]string{"base", "-out", t.TempDir()}, os.Environ(), g.run, io.Discard)
			require.ErrorIs(t, err, errParent)
			assert.Equal(t, []string{"cat-file -p HEAD", "cat-file -e " + parentSHA + "^{commit}"}, g.calls)
		})

		for name, args := range map[string][]string{
			"引数が無い":                nil,
			"サブコマンドが違う":            {"head", "-out", "x"},
			"-out が無い":             {"base"},
			"-out の値が空":            {"base", "-out", ""},
			"余分な引数が在る":             {"base", "-out", "x", "y"},
			"bundle の -out が無い":    {"bundle", "-doc", "a", "-counts", "b"},
			"bundle に余分な引数":        {"bundle", "-doc", "a", "-counts", "b", "-out", "c", "d"},
			"bundle の知らないフラグ":      {"bundle", "-x", "1"},
			"envs の -out が無い":      {"envs", "-branches", "a"},
			"envs の -branches が無い": {"envs", "-out", "a"},
			"envs に余分な引数":          {"envs", "-branches", "a", "-out", "b", "c"},
		} {
			t.Run(name+"なら使い方の誤り", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, run(args, os.Environ(), (&fakeGit{}).run, io.Discard), errUsage)
			})
		}
	})
}

func Test_firstParent(t *testing.T) {
	t.Parallel()

	t.Run("最初の parent の行の SHA を返し、本文の parent の語は読まない", func(t *testing.T) {
		t.Parallel()
		g := &fakeGit{commit: commitWith(parentSHA, "fedcba9876543210fedcba9876543210fedcba98")}
		sha, err := firstParent(nil, g.run)
		require.NoError(t, err)
		assert.Equal(t, parentSHA, sha)
	})

	t.Run("SHA-256 の長さの SHA も受ける", func(t *testing.T) {
		t.Parallel()
		long := parentSHA + strings.Repeat("a", 24)
		sha, err := firstParent(nil, (&fakeGit{commit: commitWith(long)}).run)
		require.NoError(t, err)
		assert.Equal(t, long, sha)
	})

	t.Run("本文にだけ parent の行が在っても、ヘッダに無ければ落とす", func(t *testing.T) {
		t.Parallel()
		_, err := firstParent(nil, (&fakeGit{commit: commitWith()}).run)
		require.ErrorIs(t, err, errParent)
	})
}

func Test_execGit(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	env := append(os.Environ(), "GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("git の stdout を返す", func(t *testing.T) {
			t.Parallel()
			out, err := execGit(os.Environ(), "--version")
			require.NoError(t, err)
			assert.Contains(t, string(out), "git version")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("git が失敗すれば、起動した引数を添えて返す", func(t *testing.T) {
			t.Parallel()
			_, err := execGit(env, "cat-file", "-e", parentSHA+"^{commit}")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "git cat-file -e")
		})
	})
}

func Test_bundle(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, dir, name, body string) string {
		t.Helper()
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))

		return p
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("doc と2つの数えを moved_base の下へまとめる", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			doc := write(t, dir, "doc.json", `{"files":[],"blocks":[]}`)
			counts := write(t, dir, "counts.json", `{"hcl_parsed_files":["a.tf"],"hcl_block_counts":{"a.tf":1}}`)
			out := filepath.Join(dir, "out.json")

			require.NoError(t, run([]string{"bundle", "-doc", doc, "-counts", counts, "-out", out}, nil, nil, io.Discard))

			raw, err := os.ReadFile(out)
			require.NoError(t, err)
			assert.JSONEq(t, `{"moved_base":{"doc":{"files":[],"blocks":[]},"hcl_parsed_files":["a.tf"],"hcl_block_counts":{"a.tf":1}}}`, string(raw))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, tt := range map[string]struct{ doc, counts string }{
			"doc が JSON でない":                {doc: `{`, counts: `{"hcl_parsed_files":[],"hcl_block_counts":{}}`},
			"counts が JSON でない":             {doc: `{}`, counts: `[`},
			"counts に hcl_parsed_files が無い": {doc: `{}`, counts: `{"hcl_block_counts":{}}`},
			"counts に hcl_block_counts が無い": {doc: `{}`, counts: `{"hcl_parsed_files":[]}`},
			"counts がオブジェクトでない":             {doc: `{}`, counts: `[]`},
		} {
			t.Run(name+"なら落とす", func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				doc := write(t, dir, "doc.json", tt.doc)
				counts := write(t, dir, "counts.json", tt.counts)
				err := run([]string{"bundle", "-doc", doc, "-counts", counts, "-out", filepath.Join(dir, "out.json")}, nil, nil, io.Discard)
				require.ErrorIs(t, err, errBundle)
				assert.NoFileExists(t, filepath.Join(dir, "out.json"))
			})
		}

		t.Run("doc のファイルが無ければ落とす", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			counts := write(t, dir, "counts.json", `{"hcl_parsed_files":[],"hcl_block_counts":{}}`)
			err := run([]string{"bundle", "-doc", filepath.Join(dir, "none.json"), "-counts", counts, "-out", filepath.Join(dir, "o.json")}, nil, nil, io.Discard)
			require.ErrorIs(t, err, errBundle)
		})
	})
}

func Test_envs(t *testing.T) {
	t.Parallel()

	const valid = `{"deploy": [{"branch": "admin", "env": "admin", "from": ["release/"]}, {"branch": "develop", "env": "dev", "from": ["release/"]}, {"branch": "qa", "env": "qa--blue", "from": ["release/"]}, {"branch": "production", "release_base": true}], "lines": {"release": "release/", "hotfix": "hotfix/"}, "line_version": "v<major>.<minor>.<patch>", "revert": "revert/"}`

	write := func(t *testing.T, body string) (string, string) {
		t.Helper()
		dir := t.TempDir()
		p := filepath.Join(dir, "branches.json")
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))

		return p, filepath.Join(dir, "out.json")
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("env を持つデプロイブランチの env だけを deploy_envs へ書く", func(t *testing.T) {
			t.Parallel()
			in, out := write(t, valid)

			require.NoError(t, run([]string{"envs", "-branches", in, "-out", out}, nil, nil, io.Discard))

			raw, err := os.ReadFile(out)
			require.NoError(t, err)
			assert.JSONEq(t, `{"deploy_envs":["admin","dev","qa--blue"]}`, string(raw))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, body := range map[string]string{
			"JSON でない": `{`,
			"空":        ``,
			"env の値が宣言の規則に合わない":  strings.Replace(valid, `"env": "dev"`, `"env": "dev "`, 1),
			"知らない鍵を持つ":           strings.Replace(valid, `"deploy":`, `"x": 1, "deploy":`, 1),
			"env を持つデプロイブランチが無い": `{"deploy": [{"branch": "production", "release_base": true}], "lines": {"release": "release/", "hotfix": "hotfix/"}, "line_version": "v<major>.<minor>.<patch>", "revert": "revert/"}`,
		} {
			t.Run(name+"なら落とし、何も書かない", func(t *testing.T) {
				t.Parallel()
				in, out := write(t, body)
				require.ErrorIs(t, run([]string{"envs", "-branches", in, "-out", out}, nil, nil, io.Discard), errEnvs)
				assert.NoFileExists(t, out)
			})
		}

		t.Run("宣言のファイルが無ければ落とす", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			err := run([]string{"envs", "-branches", filepath.Join(dir, "none.json"), "-out", filepath.Join(dir, "o.json")}, nil, nil, io.Discard)
			require.ErrorIs(t, err, errEnvs)
		})
	})
}

func Test_readJSON(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	good := filepath.Join(dir, "g.json")
	require.NoError(t, os.WriteFile(good, []byte(`{"a":1}`), 0o600))
	var v map[string]int
	require.NoError(t, readJSON(good, &v))
	assert.Equal(t, 1, v["a"])

	bad := filepath.Join(dir, "b.json")
	require.NoError(t, os.WriteFile(bad, []byte(`nope`), 0o600))
	require.ErrorIs(t, readJSON(bad, &v), errBundle)
}
