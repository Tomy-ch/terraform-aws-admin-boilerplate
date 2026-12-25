package checkcallers

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"scripts/lib/checksdecl"
)

var yes = true

func decl() checksdecl.Decl {
	no := false
	return checksdecl.Decl{Checks: []checksdecl.Check{
		{Name: "a", Workflow: "a.yaml", Scope: "tree", Required: &yes},
		{Name: "p", Workflow: "p.yaml", Scope: "tree", Required: &yes, PlanEnv: "dev"},
		{Name: "c", Workflow: "c.yaml", Scope: "change", Required: &yes},
		{Name: "n", Workflow: "n.yaml", Scope: "tree", Required: &no},
	}}
}

var files = map[string]string{
	"a.yaml": "on:\n  workflow_call:\njobs:\n  a:\n    permissions:\n      pull-requests: write\n      contents: read\n",
	"p.yaml": "on:\n  workflow_call:\n    secrets:\n      AWS_ACCOUNT_ID:\n        required: true\njobs:\n" +
		"  one:\n    permissions:\n      contents: read\n      id-token: write\n  two:\n    permissions:\n      contents: write\n      actions: read\n",
	"c.yaml": "permissions:\n  contents: read\non:\n  workflow_call:\njobs:\n  c:\n    runs-on: x\n",
	"n.yaml": "on:\n  workflow_call:\njobs:\n  n:\n    permissions:\n      contents: read\n      issues: none\n",
}

func read(name string) ([]byte, error) {
	s, ok := files[name]
	if !ok {
		return nil, errNotFound
	}
	return []byte(s), nil
}

var errNotFound = errors.New("無い")

func target(t *testing.T, file string) Target {
	t.Helper()
	for _, tg := range Targets() {
		if tg.File == file {
			return tg
		}
	}
	t.Fatalf("%s が Targets に無い", file)
	return Target{}
}

func TestTargets(t *testing.T) {
	t.Parallel()

	t.Run("検査を呼ぶ workflow を、待つ job・入力と合わせて持つ", func(t *testing.T) {
		t.Parallel()
		got := map[string]string{}
		for _, tg := range Targets() {
			got[tg.File] = strings.Join(tg.Needs, ",") + "|" + fmt.Sprint(tg.Inputs) + "|" + strconv.FormatBool(tg.NoSecrets)
		}
		// サンプルの行は字下げの揃えに加わらないよう、literal の外で足す。
		want := map[string]string{
			"scheduled-verify.yaml": "|[]|false",
		}
		want["removed-tree-verify.yaml"] = "prepare-removal|[{remove_samples true}]|true" // remover:line
		assert.Equal(t, want, got)
	})
}

func TestTarget_Applies(t *testing.T) {
	t.Parallel()

	t.Run("when の無い workflow は、どの宣言でも対象にする", func(t *testing.T) {
		t.Parallel()
		assert.True(t, target(t, "scheduled-verify.yaml").Applies(checksdecl.Decl{}))
		assert.True(t, Target{}.Applies(decl()))
	})
	t.Run("when を持つ workflow は、その判定に従う", func(t *testing.T) {
		t.Parallel()
		tg := Target{when: func(d checksdecl.Decl) bool { return len(d.Checks) > 0 }}
		assert.True(t, tg.Applies(decl()))
		assert.False(t, tg.Applies(checksdecl.Decl{}))
	})
	// remover:begin
	t.Run("取り除いた後の木の workflow は、宣言がその検査を持つときだけ対象にする", func(t *testing.T) {
		t.Parallel()
		tg := target(t, "removed-tree-verify.yaml")
		assert.False(t, tg.Applies(decl()))
		with := decl()
		with.Checks = append(with.Checks, checksdecl.Check{Name: "removed-tree-verify", Workflow: "removed-tree-verify.yaml", Scope: "tree", Required: &yes})
		assert.True(t, tg.Applies(with))
	})
	// remover:end
}

// remover:begin
func Test_hasRemovedCheck(t *testing.T) {
	t.Parallel()
	assert.False(t, hasRemovedCheck(decl()))
	with := decl()
	with.Checks = append(with.Checks, checksdecl.Check{Name: "removed-tree-verify", Workflow: "removed-tree-verify.yaml", Scope: "tree", Required: &yes})
	assert.True(t, hasRemovedCheck(with))
}

// remover:end

func TestTarget_Checks(t *testing.T) {
	t.Parallel()

	names := func(t *testing.T, tg Target) []string {
		t.Helper()
		cs, err := tg.Checks(decl())
		require.NoError(t, err)
		out := make([]string, 0, len(cs))
		for _, c := range cs {
			out = append(out, c.Name)
		}
		return out
	}
	t.Run("手動の検証は、required で plan_env を持たない tree の検査だけを呼ぶ", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a"}, names(t, target(t, "scheduled-verify.yaml")))
	})
}

func Test_treeChecks(t *testing.T) {
	t.Parallel()

	t.Run("TreeChecks の名前の検査を、宣言の値ごと宣言の順に返す", func(t *testing.T) {
		t.Parallel()
		got, err := treeChecks(decl())
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "a.yaml", got[0].Workflow)
	})
}

func TestRender(t *testing.T) {
	t.Parallel()

	t.Run("入力の無い workflow でも、待つ job を needs に書く", func(t *testing.T) {
		t.Parallel()
		got, err := Render(Target{File: "r.yaml", Needs: []string{"prep"}, checks: treeChecks}, decl(), read)
		require.NoError(t, err)
		assert.Equal(t, "  call-a:\n    needs: [prep]\n    uses: ./.github/workflows/a.yaml\n    permissions:\n      contents: read\n      pull-requests: write\n", got)
	})

	t.Run("secret を渡さない対象で、呼ばれる側が secret を宣言すれば、required でなくとも誤り", func(t *testing.T) {
		t.Parallel()
		optional := func(string) ([]byte, error) {
			return []byte("on:\n  workflow_call:\n    secrets:\n      OPT:\n        required: false\njobs:\n  x:\n    permissions:\n      contents: read\n"), nil
		}
		tg := Target{File: "r.yaml", NoSecrets: true, checks: treeChecks}
		_, err := Render(tg, decl(), optional)
		require.ErrorIs(t, err, ErrCalled)
		assert.Contains(t, err.Error(), "OPT")
	})

	t.Run("secret を渡さない対象でも、呼ばれる側が secret を宣言しなければ、secrets の無い job を作る", func(t *testing.T) {
		t.Parallel()
		tg := Target{File: "r.yaml", NoSecrets: true, checks: treeChecks}
		r, err := Render(tg, decl(), read)
		require.NoError(t, err)
		assert.Equal(t, "  call-a:\n    uses: ./.github/workflows/a.yaml\n    permissions:\n      contents: read\n      pull-requests: write\n", r)
	})

	t.Run("検査を選べなければ、その誤りを返す", func(t *testing.T) {
		t.Parallel()
		tg := Target{File: "r.yaml", checks: func(checksdecl.Decl) ([]checksdecl.Check, error) { return nil, errNotFound }}
		_, err := Render(tg, decl(), read)
		require.ErrorIs(t, err, errNotFound)
	})

	t.Run("検査を宣言の順に並べ、宣言された secret を渡す", func(t *testing.T) {
		t.Parallel()
		tg := Target{File: "r.yaml", checks: func(d checksdecl.Decl) ([]checksdecl.Check, error) { return d.Checks[1:3], nil }}
		r, err := Render(tg, decl(), read)
		require.NoError(t, err)
		assert.Equal(t, "  call-p:\n"+
			"    uses: ./.github/workflows/p.yaml\n"+
			"    permissions:\n"+
			"      contents: write\n"+
			"      actions: read\n"+
			"      id-token: write\n"+
			"    secrets:\n"+
			"      AWS_ACCOUNT_ID: ${{ secrets.AWS_ACCOUNT_ID }}\n"+
			"\n"+
			"  call-c:\n"+
			"    uses: ./.github/workflows/c.yaml\n"+
			"    permissions:\n"+
			"      contents: read\n", r)
	})

	t.Run("手動の検証は needs も if も持たない job を作る", func(t *testing.T) {
		t.Parallel()
		r, err := Render(target(t, "scheduled-verify.yaml"), decl(), read)
		require.NoError(t, err)
		assert.Equal(t, "  call-a:\n    uses: ./.github/workflows/a.yaml\n    permissions:\n      contents: read\n      pull-requests: write\n", r)
	})

	t.Run("呼ぶ検査が0件なら誤り", func(t *testing.T) {
		t.Parallel()
		_, err := Render(target(t, "scheduled-verify.yaml"), checksdecl.Decl{Checks: decl().Checks[1:]}, read)
		require.ErrorIs(t, err, ErrEmpty)
	})

	t.Run("呼ばれる側の workflow を読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "x", Workflow: "missing.yaml", Scope: "tree", Required: &yes}}}
		_, err := Render(target(t, "scheduled-verify.yaml"), d, read)
		require.ErrorIs(t, err, errNotFound)
	})

	t.Run("呼ばれる側の permissions を導けなければ誤り", func(t *testing.T) {
		t.Parallel()
		d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "x", Workflow: "x.yaml", Scope: "tree", Required: &yes}}}
		bad := func(string) ([]byte, error) {
			return []byte("on:\n  workflow_call:\njobs:\n  x:\n    runs-on: x\n"), nil
		}
		_, err := Render(target(t, "scheduled-verify.yaml"), d, bad)
		require.ErrorIs(t, err, ErrCalled)
	})
}

func Test_readCalled(t *testing.T) {
	t.Parallel()

	ok := map[string]struct {
		src     string
		perms   map[string]string
		secrets []string
	}{
		"job ごとの permissions の和を、強い方で取る": {
			src: files["p.yaml"], perms: map[string]string{"contents": "write", "id-token": "write", "actions": "read"}, secrets: []string{"AWS_ACCOUNT_ID"},
		},
		"job が permissions を持たなければ workflow の permissions を使う": {src: files["c.yaml"], perms: map[string]string{"contents": "read"}},
		"none だけの権限は和に入れない":                                    {src: files["n.yaml"], perms: map[string]string{"contents": "read"}},
		"secrets が空なら渡さない": {
			src:   "on:\n  workflow_call:\n    secrets:\njobs:\n  x:\n    permissions:\n      contents: read\n",
			perms: map[string]string{"contents": "read"},
		},
		"null の tag を付けた mapping の secrets も名前を拾う": {
			src:   "on:\n  workflow_call:\n    secrets: !!null {OPT: {required: false}}\njobs:\n  x:\n    permissions:\n      contents: read\n",
			perms: map[string]string{"contents": "read"}, secrets: []string{"OPT"},
		},
		"secrets は宣言の順に並べる": {
			src:   "on:\n  workflow_call:\n    secrets:\n      B:\n      A:\njobs:\n  x:\n    permissions:\n      contents: read\n",
			perms: map[string]string{"contents": "read"}, secrets: []string{"B", "A"},
		},
	}
	for name, c := range ok {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := readCalled([]byte(c.src))
			require.NoError(t, err)
			assert.Equal(t, c.perms, got.perms)
			assert.Equal(t, c.secrets, got.secrets)
		})
	}

	bad := map[string]string{
		"workflow_call.secrets が mapping でない": "on:\n  workflow_call:\n    secrets: [A]\njobs:\n  x:\n    permissions:\n      contents: read\n",
		"workflow_call.secrets が別名":           "x: &s\n  A:\non:\n  workflow_call:\n    secrets: *s\njobs:\n  x:\n    permissions:\n      contents: read\n",
		"workflow_call.secrets が null を指す別名":  "x: &s\non:\n  workflow_call:\n    secrets: *s\njobs:\n  x:\n    permissions:\n      contents: read\n",
		"YAML として読めない":                        "on: [\n",
		"空の文書":                                "",
		"jobs が無い":                            "on:\n  workflow_call:\n",
		"jobs が空":                             "on:\n  workflow_call:\njobs: {}\n",
		"job にも workflow にも permissions が無い":  "on:\n  workflow_call:\njobs:\n  x:\n    runs-on: x\n",
		"permissions が mapping でない":           "on:\n  workflow_call:\njobs:\n  x:\n    permissions: read-all\n",
		"知らない値":                               "on:\n  workflow_call:\njobs:\n  x:\n    permissions:\n      contents: admin\n",
	}
	for name, src := range bad {
		t.Run(name+"なら誤り", func(t *testing.T) {
			t.Parallel()
			_, err := readCalled([]byte(src))
			require.ErrorIs(t, err, ErrCalled)
		})
	}
}

func TestGrants(t *testing.T) {
	t.Parallel()
	perms, secrets, err := Grants([]byte("on:\n  workflow_call:\n    secrets:\n      TOKEN:\n        required: true\njobs:\n  a:\n    permissions:\n      contents: read\n  b:\n    permissions:\n      id-token: write\n"))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"contents": "read", "id-token": "write"}, perms)
	assert.Equal(t, []string{"TOKEN"}, secrets)

	_, _, err = Grants([]byte("on:\n  workflow_call:\njobs: {}\n"))
	require.ErrorIs(t, err, ErrCalled)
}

func Test_jobPerms(t *testing.T) {
	t.Parallel()

	node := func(t *testing.T, src string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
		return doc.Content[0]
	}
	t.Run("名前ごとに強い方を取って重ねる", func(t *testing.T) {
		t.Parallel()
		perms := map[string]string{"contents": "write", "actions": "read"}
		require.NoError(t, jobPerms(perms, "j", node(t, "contents: read\nactions: write\nissues: none\n")))
		assert.Equal(t, map[string]string{"contents": "write", "actions": "write", "issues": "none"}, perms)
	})
	t.Run("mapping でない・無い permissions は誤り", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, jobPerms(map[string]string{}, "j", node(t, "read-all\n")), ErrCalled)
		require.ErrorIs(t, jobPerms(map[string]string{}, "j", nil), ErrCalled)
	})
	t.Run("知らない値は誤り", func(t *testing.T) {
		t.Parallel()
		err := jobPerms(map[string]string{}, "j", node(t, "contents: admin\n"))
		require.ErrorIs(t, err, ErrCalled)
		assert.Contains(t, err.Error(), `contents の値 "admin" を知りません`)
	})
}

func Test_readSecrets(t *testing.T) {
	t.Parallel()

	root := func(t *testing.T, src string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
		return doc.Content[0]
	}
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"workflow_call が無い": {"on: push\n", nil},
		"secrets が無い":       {"on:\n  workflow_call:\n", nil},
		"secrets が null":    {"on:\n  workflow_call:\n    secrets:\n", nil},
		"secrets を宣言の順に返す":  {"on:\n  workflow_call:\n    secrets:\n      B:\n      A:\n", []string{"B", "A"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := readSecrets(root(t, c.src))
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
	t.Run("secrets が mapping でなければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := readSecrets(root(t, "on:\n  workflow_call:\n    secrets: [A]\n"))
		require.ErrorIs(t, err, ErrCalled)
	})
}

func Test_writeHead(t *testing.T) {
	t.Parallel()

	t.Run("待つ job も入力も無ければ uses だけを書く", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writeHead(&b, Target{}, checksdecl.Check{Name: "a", Workflow: "a.yaml"})
		assert.Equal(t, "  call-a:\n    uses: ./.github/workflows/a.yaml\n", b.String())
	})
}

func Test_writePerms(t *testing.T) {
	t.Parallel()

	t.Run("contents を先に、残りを名前の順に書く", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writePerms(&b, map[string]string{"pull-requests": "write", "contents": "read", "actions": "read"})
		assert.Equal(t, "    permissions:\n      contents: read\n      actions: read\n      pull-requests: write\n", b.String())
	})
	t.Run("空なら空の mapping を書く", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writePerms(&b, map[string]string{})
		assert.Equal(t, "    permissions: {}\n", b.String())
	})
}

func Test_writeJob(t *testing.T) {
	t.Parallel()

	t.Run("権限の和が空なら、空の mapping を書く", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writeJob(&b, Target{}, checksdecl.Check{Name: "z", Workflow: "z.yaml"}, called{perms: map[string]string{}})
		assert.Equal(t, "  call-z:\n    uses: ./.github/workflows/z.yaml\n    permissions: {}\n", b.String())
	})

	t.Run("待つ job と入力を持つ workflow は、needs と with を書く", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		tg := Target{File: "r.yaml", Needs: []string{"prep"}, Inputs: []Input{{"x", "true"}, {"y", "'v'"}}}
		writeJob(&b, tg, checksdecl.Check{Name: "z", Workflow: "z.yaml"}, called{perms: map[string]string{"contents": "read"}})
		assert.Equal(t, "  call-z:\n    needs: [prep]\n    uses: ./.github/workflows/z.yaml\n    with:\n      x: true\n      y: 'v'\n    permissions:\n      contents: read\n", b.String())
	})

	t.Run("contents を先に、残りを名前の順に並べ、secrets が無ければ欄を書かない", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writeJob(&b, target(t, "scheduled-verify.yaml"), checksdecl.Check{Name: "z", Workflow: "z.yaml"}, called{perms: map[string]string{"security-events": "write", "actions": "read", "contents": "read"}})
		assert.Equal(t, "  call-z:\n    uses: ./.github/workflows/z.yaml\n    permissions:\n      contents: read\n      actions: read\n      security-events: write\n", b.String())
	})
}

const wf = "jobs:\n  # check-callers:begin jobs\n  call-old:\n    uses: x\n  # check-callers:end\n\n  tail:\n    runs-on: x\n"

func TestTrimLine(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "# x", TrimLine(" \t# x \r\n"))
	assert.Equal(t, "\u00a0# x", TrimLine(" \u00a0# x\n"), "YAML が字下げに認めない空白は残す")
}

func Test_findSpan(t *testing.T) {
	t.Parallel()

	const pair = "  # check-callers:begin jobs\n  # check-callers:end\n"
	for name, c := range map[string]struct{ src, want string }{
		"区間が無い":             {"jobs:\n", "区間がありません"},
		"end の無い begin":     {"  # check-callers:begin jobs\n", "区間がありません"},
		"begin の無い end":     {pair + "  # check-callers:end\n", "3 行目: 印 \"# check-callers:end\" を読めません"},
		"区間が2つ":             {pair + pair, "3 行目: 区間が2つ目です"},
		"end の無い2つ目の区間":     {pair + "  # check-callers:begin jobs\n", "3 行目: 区間が2つ目です"},
		"入れ子":               {"  # check-callers:begin jobs\n" + pair, "2 行目: 印 \"# check-callers:begin jobs\" を読めません"},
		"知らない種類":            {pair + "  # check-callers:begin needs\n", "3 行目: 印 \"# check-callers:begin needs\" を読めません"},
		"対の閉じた知らない種類":       {"  # check-callers:begin other\n  # check-callers:end\n", "1 行目: 印 \"# check-callers:begin other\" を読めません"},
		"U+00A0 で字下げした end": {"  # check-callers:begin jobs\n\u00a0 # check-callers:end\n", "区間がありません"},
		"綴りの違う印":            {pair + "  # check-callers:start jobs\n", "3 行目: 印 \"# check-callers:start jobs\" を読めません"},
		"end の後ろに語":         {"  # check-callers:begin jobs\n  # check-callers:end jobs\n", "2 行目: 印 \"# check-callers:end jobs\" を読めません"},
	} {
		t.Run(name+"なら誤り", func(t *testing.T) {
			t.Parallel()
			_, err := findSpan(strings.SplitAfter(c.src, "\n"))
			require.ErrorIs(t, err, ErrMarkers)
			assert.Contains(t, err.Error(), c.want)
		})
	}
	t.Run("印の行の位置を返す", func(t *testing.T) {
		t.Parallel()
		got, err := findSpan(strings.SplitAfter(wf, "\n"))
		require.NoError(t, err)
		assert.Equal(t, span{begin: 1, end: 4}, got)
	})
	t.Run("先頭の行から始まる空の区間も読む", func(t *testing.T) {
		t.Parallel()
		got, err := findSpan(strings.SplitAfter(pair, "\n"))
		require.NoError(t, err)
		assert.Equal(t, span{begin: 0, end: 1}, got)
	})
}

func TestExtract(t *testing.T) {
	t.Parallel()

	t.Run("印の間の本文を、印の行を含めずに返す", func(t *testing.T) {
		t.Parallel()
		got, err := Extract([]byte(wf))
		require.NoError(t, err)
		assert.Equal(t, "  call-old:\n    uses: x\n", got)
	})
	t.Run("印が読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := Extract([]byte("jobs:\n"))
		require.ErrorIs(t, err, ErrMarkers)
	})
}

func TestReplace(t *testing.T) {
	t.Parallel()

	t.Run("印の間だけを置き換え、印と外の行を残し、読み直すと同じ本文になる", func(t *testing.T) {
		t.Parallel()
		const body = "  call-a:\n    uses: a\n\n  call-b:\n    uses: b\n"
		got, err := Replace([]byte(wf), body)
		require.NoError(t, err)
		assert.Equal(t, "jobs:\n  # check-callers:begin jobs\n"+body+"  # check-callers:end\n\n  tail:\n    runs-on: x\n", string(got))
		back, err := Extract(got)
		require.NoError(t, err)
		assert.Equal(t, body, back)
	})
	t.Run("印が読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := Replace([]byte("jobs:\n"), "")
		require.ErrorIs(t, err, ErrMarkers)
	})
}

func FuzzFindSpan(f *testing.F) {
	f.Add(wf)
	f.Add("  # check-callers:begin jobs\n  # check-callers:end\n")
	f.Add("  # check-callers:begin jobs\n  # check-callers:begin jobs\n")
	f.Add("# check-callers:end\n")
	f.Fuzz(func(t *testing.T, src string) {
		lines := strings.SplitAfter(src, "\n")
		s, err := findSpan(lines)
		if err != nil {
			require.ErrorIs(t, err, ErrMarkers)
			return
		}
		require.True(t, 0 <= s.begin && s.begin < s.end && s.end < len(lines), "%+v / %d", s, len(lines))
	})
}

func Test_lookup(t *testing.T) {
	t.Parallel()

	t.Run("mapping でない・nil・鍵が無いときは nil", func(t *testing.T) {
		t.Parallel()
		k, v := lookup(nil, "x")
		assert.Nil(t, k)
		assert.Nil(t, v)
	})
}
