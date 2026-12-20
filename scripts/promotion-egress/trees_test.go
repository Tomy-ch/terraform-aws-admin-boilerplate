package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/egressdecl"
	"terraform-aws-boilerplate/scripts/lib/gittree"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

func Test_realGit(t *testing.T) {
	t.Parallel()

	t.Run("dir で git を起動して標準出力を返す", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		sha := r.commit("", s1(env))
		out, err := realGit(r.dir, "rev-parse", "HEAD")
		require.NoError(t, err)
		assert.Equal(t, sha, strings.TrimSpace(string(out)))
	})

	t.Run("失敗は終了コードを保って返す", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		_, err := realGit(r.dir, "cat-file", "-e", missing+"^{commit}")
		var code exitCoder
		require.True(t, xerrors.As(err, &code))
		assert.NotZero(t, code.ExitCode())
	})
}

func Test_checkMerge(t *testing.T) {
	t.Parallel()

	t.Run("head が先頭の子なら、merge の木が head の木と一致する", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		tip := r.commit("", s1(env))
		head := r.commit(tip, dropC(s1(env)))
		require.NoError(t, checkMerge(realGit, r.dir, tip, head))
	})

	t.Run("先頭が head に無い変更を持てば、merge の木が一致せず拒む", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		e := r.commit("", s1(env))
		withX := s1(env)
		withX["usecases/x/main.tf"] = "locals {}\n"
		tip := r.commit(e, withX)
		head := r.commit(e, dropC(s1(env)))
		require.ErrorIs(t, checkMerge(realGit, r.dir, tip, head), errMergeTree)
	})

	t.Run("merge が衝突すれば拒む", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		e := r.commit("", s1(env))
		a := s1(env)
		a["usecases/u/main.tf"] = "locals { a = 1 }\n"
		b := s1(env)
		b["usecases/u/main.tf"] = "locals { b = 2 }\n"
		tip := r.commit(e, a)
		head := r.commit(e, b)
		require.ErrorIs(t, checkMerge(realGit, r.dir, tip, head), errMergeTree)
	})

	t.Run("先頭の object が手元に無ければ、merge を問わずに落とす", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		head := r.commit("", s1(env))
		var calls []string
		git := func(dir string, args ...string) ([]byte, error) {
			calls = append(calls, args[0])
			return realGit(dir, args...)
		}
		require.ErrorIs(t, checkMerge(git, r.dir, missing, head), errTree)
		assert.Equal(t, []string{"cat-file"}, calls)
	})

	t.Run("merge-tree が衝突以外で失敗すれば、読めない誤り", func(t *testing.T) {
		t.Parallel()
		git := func(_ string, args ...string) ([]byte, error) {
			if args[0] == "merge-tree" {
				return nil, xerrors.Wrap(fakeExit(128), "merge-tree")
			}
			return nil, nil
		}
		err := checkMerge(git, t.TempDir(), tipSHA, otherTip)
		require.ErrorIs(t, err, errGit)
		assert.False(t, xerrors.Is(err, errMergeTree))
	})

	t.Run("木の SHA を読めなければ、一致とも不一致とも読まない", func(t *testing.T) {
		t.Parallel()
		git := func(_ string, args ...string) ([]byte, error) {
			if args[0] == "merge-tree" {
				return []byte("not-a-tree\n"), nil
			}
			return []byte(tipSHA + "\n"), nil
		}
		require.ErrorIs(t, checkMerge(git, t.TempDir(), tipSHA, otherTip), errGit)
	})
}

type fakeExit int

func (e fakeExit) Error() string { return "exit" }
func (e fakeExit) ExitCode() int { return int(e) }

func Test_extract(t *testing.T) {
	t.Parallel()

	t.Run("決まった path だけを取り出す", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		tr := s1(env)
		tr["README.md"] = "x\n"
		sha := r.commit("", tr)
		out := filepath.Join(t.TempDir(), "x")
		require.NoError(t, extract(realGit, r.dir, sha, out))
		assert.FileExists(t, filepath.Join(out, egressdecl.File))
		assert.FileExists(t, filepath.Join(out, "env", "dev", "main.tf"))
		assert.NoFileExists(t, filepath.Join(out, "README.md"))
	})

	t.Run("木に無い path があれば落とす", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		tr := s1(env)
		delete(tr, "usecases/u/main.tf")
		sha := r.commit("", tr)
		require.ErrorIs(t, extract(realGit, r.dir, sha, filepath.Join(t.TempDir(), "x")), errTree)
	})

	t.Run("symlink を持つ木は落とす", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.commit("", s1(env))
		require.NoError(t, os.Symlink("main.tf", filepath.Join(r.dir, "env", "dev", "link.tf")))
		gitT(t, r.dir, "add", "-A")
		gitT(t, r.dir, "commit", "-q", "-m", "link")
		sha := gitT(t, r.dir, "rev-parse", "HEAD")
		err := extract(realGit, r.dir, sha, filepath.Join(t.TempDir(), "x"))
		require.ErrorIs(t, err, errTree)
		require.ErrorIs(t, err, gittree.ErrTree)
	})

	for name, attr := range map[string]string{
		"export-ignore で .tf を archive から外す木は落とす": "env/dev/main.tf export-ignore\n",
		"export-subst で .tf の中身を書き換える木は落とす":       "env/dev/main.tf export-subst\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			tr := s0(env)
			tr[".gitattributes"] = attr
			tr["env/dev/main.tf"] += "# $Format:%H$\n"
			sha := r.commit("", tr)
			require.ErrorIs(t, extract(realGit, r.dir, sha, filepath.Join(t.TempDir(), "x")), errTree)
		})
	}
}

func Test_verifyTree(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (string, string, string) {
		t.Helper()
		r := newRepo(t)
		sha := r.commit("", s1(env))
		out := filepath.Join(t.TempDir(), "x")
		require.NoError(t, extract(realGit, r.dir, sha, out))
		return r.dir, sha, out
	}
	t.Run("取り出した木が commit の木と一致すれば通す", func(t *testing.T) {
		t.Parallel()
		dir, sha, out := setup(t)
		require.NoError(t, verifyTree(realGit, dir, sha, out))
	})

	for name, mutate := range map[string]func(t *testing.T, out string){
		"中身が違う": func(t *testing.T, out string) {
			require.NoError(t, os.WriteFile(filepath.Join(out, "env", "dev", "main.tf"), []byte("locals {}\n"), 0o600))
		},
		"ファイルが欠ける": func(t *testing.T, out string) {
			require.NoError(t, os.Remove(filepath.Join(out, "env", "dev", "main.tf")))
		},
		"木に無いファイルが在る": func(t *testing.T, out string) {
			require.NoError(t, os.WriteFile(filepath.Join(out, "env", "dev", "extra.tf"), []byte("locals {}\n"), 0o600))
		},
		"mode が違う": func(t *testing.T, out string) {
			require.NoError(t, os.Chmod(filepath.Join(out, "env", "dev", "main.tf"), 0o700))
		},
	} {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()
			dir, sha, out := setup(t)
			mutate(t, out)
			require.ErrorIs(t, verifyTree(realGit, dir, sha, out), errTree)
		})
	}

	t.Run("blob でない項目（submodule）を持つ木は落とす", func(t *testing.T) {
		t.Parallel()
		git := func(string, ...string) ([]byte, error) {
			return []byte("160000 commit " + tipSHA + "\tenv/dev/sub\x00"), nil
		}
		out := t.TempDir()
		tree{"env/dev/sub": ""}.writeTo(t, out)
		err := verifyTree(git, t.TempDir(), tipSHA, out)
		require.ErrorIs(t, err, errTree)
		assert.Contains(t, err.Error(), "data として読めません", "項目の種類で落ちる")
	})
}

func Test_blobHash(t *testing.T) {
	t.Parallel()

	// `printf 'x\n' | git hash-object --stdin` と、同じ内容の SHA-256 の object の名前。
	assert.Equal(t, "587be6b4c3f93f93c489c0111bba5596147a26cb", blobHash([]byte("x\n"), 40))
	assert.Equal(t, "14f5162e2fe3d240d0d37aaab0f90e4af9a7cfa79639f3bab005b5bfb4174d9f", blobHash([]byte("x\n"), 64))
}

func Test_readTree(t *testing.T) {
	t.Parallel()

	t.Run("基準の木から、root ごとの job・apply の job・要る宛先・配線を読む", func(t *testing.T) {
		t.Parallel()
		f := factsOf(t, s0(env), env, true)
		n := namesOf(env)
		assert.Equal(t, rootFacts{dir: "env/dev", runners: []string{n.planWL, n.applyWL}, apply: applyJob{workflow: n.applyWF, id: "apply-dev-workload", name: "apply-dev-workload"},
			required: []string{"kms.example.com", "m.example.com"}}, f.roots[cientry.RootWorkload])
		assert.Equal(t, allowance{hosts: []string{"github.com", "kms.example.com", "m.example.com"}}, f.allowed[n.applyWL])
		assert.True(t, f.wired)
	})

	t.Run("候補の木では要る宛先と配線を読まない", func(t *testing.T) {
		t.Parallel()
		f := factsOf(t, s0(env), env, false)
		assert.Nil(t, f.roots[cientry.RootWorkload].required)
		assert.False(t, f.wired)
	})

	t.Run("admin の apply の workflow の名前も宣言から解く", func(t *testing.T) {
		t.Parallel()
		f := factsOf(t, s0("admin"), "admin", true)
		assert.Equal(t, applyJob{workflow: "terraform-apply.yaml", id: "apply-admin-identity", name: "apply-admin-identity"}, f.roots[cientry.RootIdentity].apply)
	})

	t.Run("入口の名前を run: でない行に持つだけの job は apply の証拠にしない", func(t *testing.T) {
		t.Parallel()
		f := factsOf(t, withNoteJob(s1(env)), env, true)
		assert.Equal(t, "apply-dev-workload", f.roots[cientry.RootWorkload].apply.id)
	})

	type tc struct {
		tree func() tree
		base bool
		want error
	}
	n := namesOf(env)
	cases := map[string]tc{
		"宣言に env の root が無ければ拒む": {base: true, want: errNoRoot, tree: func() tree {
			tr := s1(env)
			tr[".github/workflows/"+n.planWF] = workflowFile(wfJob("dev-identity", runStep("make ci-plan-dev-identity RUNNER_MODE=host")))
			tr[".github/workflows/"+n.applyWF] = workflowFile(wfJob("apply-dev-identity", runStep("make ci-apply-dev-identity RUNNER_MODE=host")))
			return tr.section(rootHeader("env/dev"), "").section(jobHeader(n.planWL), "").section(jobHeader(n.applyWL), "")
		}},
		"root の型が0件なら拒む": {base: true, want: egressdecl.ErrNoTypes, tree: func() tree {
			tr := s1(env)
			tr["env/dev/main.tf"] = "locals {}\n"
			return tr
		}},
		"型は在るが、完全な型名の hosts = [] だけで宛先が0件なら拒む": {base: true, want: errNoHosts, tree: func() tree {
			tr := s1(env)
			tr["env/dev/main.tf"] = "data \"aws_none\" \"n\" {}\n"
			return tr.section("type.aws_none", "hosts = []")
		}},
		"候補で root の Terraform を実行する job が0件なら拒む": {base: false, want: errNoRunner, tree: func() tree {
			tr := s1(env)
			tr[cientry.Makefile] = defaultCIMake(env, [3]string{cientry.Unlock, env, "workload"})
			tr[".github/workflows/"+n.planWF] = workflowFile(wfJob("dev-identity", runStep("make ci-plan-dev-identity RUNNER_MODE=host")))
			tr[".github/workflows/"+n.applyWF] = workflowFile(wfJob("apply-dev-identity", runStep("make ci-apply-dev-identity RUNNER_MODE=host")))
			tr[".github/workflows/terraform-unlock-dev.yaml"] = workflowFile(wfJob("unlock-dev-workload", runStep("make ci-unlock-dev-workload RUNNER_MODE=host")))
			return tr.section(jobHeader(n.planWL), "").section(jobHeader(n.applyWL), "").
				section(jobHeader("terraform-unlock-dev.yaml:unlock-dev-workload"), "classes = []").
				section(rootHeader("env/dev"), jobsLine("terraform-unlock-dev.yaml:unlock-dev-workload"))
		}},
		"基準で apply の job が0件なら拒む":        {base: true, want: errApplyJob, tree: func() tree { return withoutApplyWL(s1(env)) }},
		"基準で apply の入口を2つの job が実行すれば拒む": {base: true, want: errApplyJob, tree: func() tree { return withTwoApplyWL(s1(env)) }},
		"候補で apply の job を消せば拒む":         {base: false, want: errApplyJob, tree: func() tree { return withoutApplyWL(s1(env)) }},
		"候補で apply の入口を2つの job が実行すれば拒む": {base: false, want: errApplyJob, tree: func() tree { return withTwoApplyWL(s1(env)) }},
		"apply の job が無く、入口の名前を run: でない行に持つ job だけなら拒む": {base: true, want: errApplyJob, tree: func() tree {
			return withNoteJob(withoutApplyWL(s1(env)))
		}},
		"2つの root の apply の job の workflow が違えば拒む": {base: true, want: errApplyJob, tree: func() tree {
			tr := s1(env)
			tr[".github/workflows/"+n.applyWF] = workflowFile(wfJob("apply-dev-workload", runStep("make ci-apply-dev-workload RUNNER_MODE=host")))
			tr[".github/workflows/terraform-apply-dev-identity.yaml"] = workflowFile(wfJob("apply-dev-identity", runStep("make ci-apply-dev-identity RUNNER_MODE=host")))
			moved := "terraform-apply-dev-identity.yaml:apply-dev-identity"
			return tr.section(jobHeader(n.applyID), "").section(jobHeader(moved), "classes = [\"idn\"]").section(rootHeader("env/dev/identity"), jobsLine(n.planID, moved))
		}},
		"apply の job の名前が式なら拒む": {base: true, want: errApplyJob, tree: func() tree {
			tr := s1(env)
			tr[".github/workflows/"+n.applyWF] = workflowFile(
				wfJob("apply-dev-identity", runStep("make ci-apply-dev-identity RUNNER_MODE=host")),
				strings.Replace(wfJob("apply-dev-workload", runStep("make ci-apply-dev-workload RUNNER_MODE=host")), "    runs-on:", "    name: apply (${{ github.ref }})\n    runs-on:", 1))
			return tr
		}},
		"同じ workflow のほかの job の名前が apply の job の名前と重なれば拒む": {base: true, want: errApplyJob, tree: func() tree {
			tr := s1(env)
			tr[".github/workflows/"+n.applyWF] += strings.Replace(wfJob("notify", runStep("echo")), "    runs-on:", "    name: apply-dev-workload\n    runs-on:", 1)
			return tr
		}},
		"apply の job の name: のキーが引用符付きなら拒む": {base: true, want: errApplyJob, tree: func() tree {
			tr := s1(env)
			tr[".github/workflows/"+n.applyWF] = workflowFile(
				wfJob("apply-dev-identity", runStep("make ci-apply-dev-identity RUNNER_MODE=host")),
				strings.Replace(wfJob("apply-dev-workload", runStep("make ci-apply-dev-workload RUNNER_MODE=host")), "    runs-on:", "    \"name\": apply-dev-identity\n    runs-on:", 1))
			return tr
		}},
		"apply の job が matrix を持てば拒む": {base: true, want: errApplyJob, tree: func() tree {
			tr := s1(env)
			tr[".github/workflows/"+n.applyWF] = workflowFile(
				wfJob("apply-dev-identity", runStep("make ci-apply-dev-identity RUNNER_MODE=host")),
				strings.Replace(wfJob("apply-dev-workload", runStep("make ci-apply-dev-workload RUNNER_MODE=host")), "    runs-on:", "    strategy:\n      matrix:\n        x: [1]\n    runs-on:", 1))
			return tr
		}},
		"候補の宣言を解釈できなければ拒む": {base: false, want: egressdecl.ErrSSOTSyntax, tree: func() tree {
			tr := s1(env)
			tr[egressdecl.File] += "\nnot toml\n"
			return tr
		}},
		"候補の workflow が ci.mk に無い入口を呼べば拒む": {base: false, want: errRead, tree: func() tree {
			tr := s1(env)
			tr[cientry.Makefile] = ciMake([3]string{cientry.Plan, env, "workload"}, [3]string{cientry.Apply, env, "identity"}, [3]string{cientry.Apply, env, "workload"})
			return tr
		}},
		"基準の provider の region が0個なら拒む": {base: true, want: egressdecl.ErrRegionUnknown, tree: func() tree {
			tr := providerTree("ap-northeast-1", "[\"kms.ap-northeast-1.amazonaws.com\"]")
			tr["env/dev/main.tf"] = "resource \"aws_kms_key\" \"k\" {}\n"
			return tr
		}},
		"基準の provider の region が2個なら拒む": {base: true, want: egressdecl.ErrRegionNotOne, tree: func() tree {
			tr := providerTree("ap-northeast-1", "[\"kms.ap-northeast-1.amazonaws.com\"]")
			tr["env/dev/main.tf"] = "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nprovider \"aws\" {\n  alias  = \"u\"\n  region = \"us-east-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n"
			return tr
		}},
		"基準の deploy-gate の YAML を読めなければ拒む": {base: true, want: errRead, tree: func() tree {
			tr := s1(env)
			tr[".github/workflows/deploy-gate-dev.yaml"] = "jobs: [\n"
			return tr
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := readTree(c.tree().write(t), env, c.base)
			require.ErrorIs(t, err, c.want)
		})
	}
}

func withoutApplyWL(tr tree) tree {
	n := namesOf(env)
	tr[".github/workflows/"+n.applyWF] = workflowFile(wfJob("apply-dev-identity", runStep("make ci-apply-dev-identity RUNNER_MODE=host")))
	return tr.section(jobHeader(n.applyWL), "").section(rootHeader("env/dev"), jobsLine(n.planWL))
}

func withTwoApplyWL(tr tree) tree {
	n := namesOf(env)
	tr[".github/workflows/"+n.applyWF] = workflowFile(
		wfJob("apply-dev-identity", runStep("make ci-apply-dev-identity RUNNER_MODE=host")),
		wfJob("apply-dev-workload", runStep("make ci-apply-dev-workload RUNNER_MODE=host")),
		wfJob("apply-dev-workload2", runStep("make ci-apply-dev-workload RUNNER_MODE=host")))
	second := n.applyWF + ":apply-dev-workload2"
	return tr.section(jobHeader(second), "classes = [\"wl\", \"c\"]").section(rootHeader("env/dev"), jobsLine(n.planWL, n.applyWL, second))
}

// withNoteJob は、apply の入口の名前を env の行に持ち、plan の入口を run: で実行する job を足した木。
func withNoteJob(tr tree) tree {
	n := namesOf(env)
	note := "      - name: Note\n        env:\n          ENTRY: ci-apply-dev-workload\n        run: make ci-plan-dev-workload RUNNER_MODE=host\n"
	tr[".github/workflows/terraform-note-dev.yaml"] = workflowFile(wfJob("note", note))
	key := "terraform-note-dev.yaml:note"
	jobs := []string{n.planWL, key}
	if strings.Contains(tr[".github/workflows/"+n.applyWF], "apply-dev-workload:") {
		jobs = append(jobs, n.applyWL)
	}
	return tr.section(jobHeader(key), "classes = [\"wl\", \"c\"]").section(rootHeader("env/dev"), jobsLine(jobs...))
}

func Test_applyJobOf(t *testing.T) {
	t.Parallel()

	apply := func(root string, run bool) egressdecl.EntryUse {
		return egressdecl.EntryUse{Target: "x", Root: root, Kind: cientry.Apply, Run: run}
	}
	t.Run("run: で apply の入口を1行だけ実行する job を返す", func(t *testing.T) {
		t.Parallel()
		got, err := applyJobOf(map[string]egressdecl.CIJob{
			"a.yaml:one": {Name: "One", Entries: []egressdecl.EntryUse{apply("env/t", true)}},
			"a.yaml:two": {Name: "two", Entries: []egressdecl.EntryUse{apply("env/t", false), {Root: "env/t", Kind: cientry.Plan, Run: true}}},
		}, "env/t")
		require.NoError(t, err)
		assert.Equal(t, applyJob{workflow: "a.yaml", id: "one", name: "One"}, got)
	})

	for name, jobs := range map[string]map[string]egressdecl.CIJob{
		"0件":             {"a.yaml:one": {Name: "one", Entries: []egressdecl.EntryUse{apply("env/u", true)}}},
		"2つの job":        {"a.yaml:one": {Name: "one", Entries: []egressdecl.EntryUse{apply("env/t", true)}}, "a.yaml:two": {Name: "two", Entries: []egressdecl.EntryUse{apply("env/t", true)}}},
		"1つの job が2行で実行": {"a.yaml:one": {Name: "one", Entries: []egressdecl.EntryUse{apply("env/t", true), apply("env/t", true)}}},
		"名前を決められない":      {"a.yaml:one": {Name: "", Entries: []egressdecl.EntryUse{apply("env/t", true)}}},
	} {
		t.Run(name+"なら解けない", func(t *testing.T) {
			t.Parallel()
			_, err := applyJobOf(jobs, "env/t")
			require.ErrorIs(t, err, errApplyJob)
		})
	}
}

func Test_requiredHosts(t *testing.T) {
	t.Parallel()

	t.Run("型ごとの宛先の和を、重複を除いて整列して返す", func(t *testing.T) {
		t.Parallel()
		tr := s0(env).section("type.aws_m_", "hosts = [\"m.example.com\", \"kms.example.com\"]")
		dir := tr.write(t)
		d, err := egressdecl.Read(dir)
		require.NoError(t, err)
		got, err := requiredHosts(d, dir, "env/dev")
		require.NoError(t, err)
		assert.Equal(t, []string{"kms.example.com", "m.example.com"}, got)
	})

	t.Run("型に当たらない宣言なら読めない誤り", func(t *testing.T) {
		t.Parallel()
		dir := s0(env).section("type.aws_m_", "").write(t)
		d, err := egressdecl.Read(dir)
		require.NoError(t, err)
		_, err = requiredHosts(d, dir, "env/dev")
		require.ErrorIs(t, err, errRead)
		require.ErrorIs(t, err, egressdecl.ErrTypeUnmapped)
	})
}

func Test_wiredGate(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		file string // 空なら workflow を置かない
		want bool
	}{
		"出所の検査の後に受付の step が1つ": {file: gateFile(env), want: true},
		"workflow が無い":         {file: "", want: false},
		"受付の step が無い":         {file: gateFile(env, sourceStep), want: false},
		"受付の step が出所の検査より前":   {file: gateFile(env, egressStep, sourceStep), want: false},
		"受付の step が2つ":         {file: gateFile(env, sourceStep, egressStep, egressStep), want: false},
		"受付の step が別の job":     {file: workflowFile(wfJob(gateJobPrefix+env, sourceStep), wfJob("other", egressStep)), want: false},
		"job が if: を持つ":        {file: strings.Replace(gateFile(env), "    runs-on:", "    if: false\n    runs-on:", 1), want: false},
		"job が needs: を持つ（依存の skip で job ごと skip される）": {file: strings.Replace(gateFile(env), "    runs-on:", "    needs: [other]\n    runs-on:", 1), want: false},
		"job が continue-on-error": {file: strings.Replace(gateFile(env), "    runs-on:", "    continue-on-error: true\n    runs-on:", 1), want: false},
		"受付の step が if: を持つ":      {file: gateFile(env, sourceStep, strings.Replace(egressStep, "        run:", "        if: false\n        run:", 1)), want: false},
		"受付の step の env の値が違う":    {file: gateFile(env, sourceStep, strings.Replace(egressStep, "${{ github.base_ref }}", "develop", 1)), want: false},
		"別の env の job 名":          {file: workflowFile(wfJob(gateJobPrefix+"stg", sourceStep, egressStep)), want: false},
		"受付の入口に引数を足した run":        {file: gateFile(env, sourceStep, strings.Replace(egressStep, "RUNNER_MODE=host", "RUNNER_MODE=host X=1", 1)), want: false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if c.file != "" {
				tree{".github/workflows/deploy-gate-dev.yaml": c.file}.writeTo(t, dir)
			}
			got, err := wiredGate(dir, env)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	t.Run("YAML を読めなければ失敗", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		tree{".github/workflows/deploy-gate-dev.yaml": "jobs: [\n"}.writeTo(t, dir)
		_, err := wiredGate(dir, env)
		require.ErrorIs(t, err, errRead)
	})
}

func Test_gateStepShape(t *testing.T) {
	t.Parallel()

	step := func(t *testing.T, text string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(text), &doc))
		return doc.Content[0].Content[0]
	}
	base := strings.ReplaceAll(egressStep, "      ", "")
	assert.True(t, gateStepShape(step(t, base)))
	assert.False(t, gateStepShape(step(t, strings.Replace(base, "  run:", "  shell: bash\n  run:", 1))), "決まっていないキー")
	assert.False(t, gateStepShape(step(t, strings.Replace(base, "  env:\n", "  env:\n    MAKEFLAGS: x\n", 1))), "余分な env")
	assert.False(t, gateStepShape(step(t, strings.Replace(base, "    PR_NUMBER: ${{ github.event.pull_request.number }}\n", "", 1))), "欠けた env")
	assert.False(t, gateStepShape(step(t, "- name: x\n  run: make promotion-egress-gate RUNNER_MODE=host\n")), "env が無い")
}

func Test_lookup(t *testing.T) {
	t.Parallel()

	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a:\n  b: c\nl: [1]\n"), &doc))
	m := doc.Content[0]
	assert.Equal(t, "c", lookup(lookup(m, "a"), "b").Value)
	assert.Nil(t, lookup(m, "x"))
	assert.Nil(t, lookup(lookup(m, "l"), "b"), "mapping でなければ nil")
	assert.Nil(t, lookup(nil, "a"))
}
