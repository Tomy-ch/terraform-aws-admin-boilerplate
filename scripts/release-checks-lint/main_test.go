package main

import (
	"bytes"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/policyresult"
	"terraform-aws-boilerplate/scripts/lib/releasecheckdecl"
)

const checksJSON = `{"checks": [
	{"name": "terraform-gates", "workflow": "terraform-gates.yaml", "paths": [], "scope": "tree", "required": true},
	{"name": "go-lint", "workflow": "go-lint.yaml", "paths": [], "scope": "tree", "required": true},
	{"name": "sonarcloud", "workflow": "sonarcloud.yaml", "paths": [], "scope": "tree", "required": false},
	{"name": "commitlint", "workflow": "commitlint.yaml", "paths": [], "scope": "change", "required": true},
	{"name": "terraform-plan-dev", "workflow": "terraform-plan-dev.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "dev", "contexts": ["plan-dev-identity"]}
]}`

const declJSON = `{
	"common_checks": ["terraform-gates"],
	"other_checks": {"go-lint": "運用機構の Go"},
	"common_packages": ["plan.input"],
	"usecases": {"state-backend": {"packages": ["plan.state_backend"]}},
	"excluded_usecases": {"dns-zone": "サービス側へ移す"},
	"excluded_packages": {"plan.dns_zone": "対象外の usecase の package"}
}`

// tree は、宣言と木が合う最小のリポジトリを root に建て、over のファイルで上書き（空文字は削除）します。
func tree(t *testing.T, over map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		".github/settings/release-checks.json": declJSON,
		".github/settings/checks.json":         checksJSON,
		"usecases/state-backend/main.tf":       "",
		"usecases/dns-zone/main.tf":            "",
		"conftest/plan/input.rego":             "package plan.input\n\ndeny contains msg if {\n\tmsg := \"x\"\n}\n",
		"conftest/plan/state_backend.rego":     "package plan.state_backend\n\ndeny contains msg if {\n\tmsg := \"x\"\n}\n",
		"conftest/plan/dns_zone.rego":          "package plan.dns_zone\n\ndeny contains msg if {\n\tmsg := \"x\"\n}\n",
		"conftest/plan/lib/plan.rego":          "package plan.lib\n\nx := 1\n",
		"env/dev/identity/main.tf":             "module \"s\" {\n  source = \"../../../usecases/state-backend\"\n}\n",
	}
	for k, v := range over {
		files[k] = v
	}
	for name, body := range files {
		if body == "" && over != nil {
			if _, ok := over[name]; ok {
				continue
			}
		}
		p := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}

	return root
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("宣言と木が合えば、件数を出して成功する", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, run(nil, &out, tree(t, nil)))
		assert.Contains(t, out.String(), "usecase 2 件（対象 1・対象外 1）、検査 2 件、package 3 件")
	})

	violations := []struct {
		name string
		over map[string]string
		want string
	}{
		{"宣言に無い usecase のディレクトリがある", map[string]string{"usecases/finops/main.tf": "x"}, "usecase finops が usecases にも excluded_usecases にもありません"},
		{"宣言した usecase のディレクトリが無い", map[string]string{"usecases/dns-zone/main.tf": ""}, "usecase dns-zone のディレクトリ usecases/dns-zone がありません"},
		{"対象の usecase を呼ぶ env の root が無い", map[string]string{
			"env/dev/identity/main.tf": "module \"s\" {\n  source = \"../../../usecases/dns-zone\"\n}\n",
		}, "対象の usecase state-backend を module の source に名指す env の root がありません"},
		{"線の検証の検査が宣言のどちらにも無い", map[string]string{".github/settings/checks.json": `{"checks": [
	{"name": "terraform-gates", "workflow": "terraform-gates.yaml", "paths": [], "scope": "tree", "required": true},
	{"name": "go-lint", "workflow": "go-lint.yaml", "paths": [], "scope": "tree", "required": true},
	{"name": "md-lint", "workflow": "md-lint.yaml", "paths": [], "scope": "tree", "required": true}
]}`}, "検査 md-lint（線の検証が走らせる検査）が common_checks にも other_checks にもありません"},
		{"宣言の検査が線の検証の検査でない（plan・required でない・change）", map[string]string{".github/settings/release-checks.json": `{
	"common_checks": ["terraform-gates", "terraform-plan-dev", "sonarcloud"],
	"other_checks": {"go-lint": "運用機構の Go", "commitlint": "変更の検査"},
	"common_packages": ["plan.input"],
	"usecases": {"state-backend": {"packages": ["plan.state_backend"]}},
	"excluded_usecases": {"dns-zone": "サービス側へ移す"},
	"excluded_packages": {"plan.dns_zone": "対象外の usecase の package"}
}`}, "検査 terraform-plan-dev は"},
		{"規則を持つ package が宣言のどちらにも無い", map[string]string{
			"conftest/plan/finops.rego": "package plan.finops\n\ndeny contains msg if {\n\tmsg := \"x\"\n}\n",
		}, "package plan.finops が common_packages にも usecases にも excluded_packages にもありません"},
		{"宣言した package が Policy の木に無い", map[string]string{"conftest/plan/dns_zone.rego": ""}, "package plan.dns_zone が conftest/plan の規則を持つ package にありません"},
	}
	for _, c := range violations {
		t.Run(c.name+"なら違反を出して落ちる", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := run(nil, &out, tree(t, c.over))
			require.ErrorIs(t, err, errViolations)
			assert.Contains(t, out.String(), c.want)
		})
	}

	t.Run("宣言の required でない検査と change の検査も、線の検証の検査でないと落とす", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		err := run(nil, &out, tree(t, map[string]string{".github/settings/release-checks.json": `{
	"common_checks": ["terraform-gates", "sonarcloud"],
	"other_checks": {"go-lint": "運用機構の Go", "commitlint": "変更の検査"},
	"common_packages": ["plan.input"],
	"usecases": {"state-backend": {"packages": ["plan.state_backend"]}},
	"excluded_usecases": {"dns-zone": "サービス側へ移す"},
	"excluded_packages": {"plan.dns_zone": "対象外の usecase の package"}
}`}))
		require.ErrorIs(t, err, errViolations)
		assert.Contains(t, out.String(), "検査 sonarcloud は")
		assert.Contains(t, out.String(), "検査 commitlint は")
	})

	empties := []struct {
		name string
		over map[string]string
	}{
		{"usecases の下にディレクトリが無い", map[string]string{"usecases/state-backend/main.tf": "", "usecases/dns-zone/main.tf": "", "usecases/README.md": "x"}},
		{"env に usecase の呼び出しが無い", map[string]string{"env/dev/identity/main.tf": "module \"m\" {\n  source = \"../../../modules/s3\"\n}\n"}},
	}
	for _, c := range empties {
		t.Run(c.name+"なら、違反でなく対象が無いとして落ちる", func(t *testing.T) {
			t.Parallel()
			err := run(nil, &bytes.Buffer{}, tree(t, c.over))
			require.ErrorIs(t, err, errEmpty)
		})
	}

	missing := []struct {
		name string
		over map[string]string
		want string
	}{
		{"対象の usecase のディレクトリが無い", map[string]string{"usecases/state-backend/main.tf": "", "env/dev/identity/main.tf": "module \"d\" {\n  source = \"../../../usecases/dns-zone\"\n}\n"},
			"usecase state-backend のディレクトリ usecases/state-backend がありません"},
		{"共通の package が Policy の木に無い", map[string]string{"conftest/plan/input.rego": ""}, "package plan.input が conftest/plan の規則を持つ package にありません"},
		{"usecase の package が Policy の木に無い", map[string]string{"conftest/plan/state_backend.rego": ""}, "package plan.state_backend が conftest/plan の規則を持つ package にありません"},
		{"線の検証が走らせる検査が1つも無い", map[string]string{".github/settings/checks.json": `{"checks": [
	{"name": "commitlint", "workflow": "commitlint.yaml", "paths": [], "scope": "change", "required": true}
]}`}, "検査 terraform-gates は .github/settings/checks.json の、線の検証が走らせる検査"},
	}
	for _, c := range missing {
		t.Run(c.name+"なら違反を出して落ちる", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := run(nil, &out, tree(t, c.over))
			require.ErrorIs(t, err, errViolations)
			assert.Contains(t, out.String(), c.want)
		})
	}

	unreadable := []struct {
		name string
		over map[string]string
		want error
	}{
		{"宣言が無い", map[string]string{".github/settings/release-checks.json": ""}, fs.ErrNotExist},
		{"宣言の形が違う", map[string]string{".github/settings/release-checks.json": `{"common_checks": []}`}, releasecheckdecl.ErrShape},
		{"checks.json が無い", map[string]string{".github/settings/checks.json": ""}, fs.ErrNotExist},
		{"checks.json の形が違う", map[string]string{".github/settings/checks.json": `{"checks": [{"name": "x"}]}`}, checksdecl.ErrDecl},
		{"checks.json が検査を持たない", map[string]string{".github/settings/checks.json": `{"checks": []}`}, checksdecl.ErrNoChecks},
		{"usecases が無い", map[string]string{"usecases/state-backend/main.tf": "", "usecases/dns-zone/main.tf": ""}, fs.ErrNotExist},
		{"規則を持つ package が1つも無い", map[string]string{"conftest/plan/input.rego": "", "conftest/plan/state_backend.rego": "", "conftest/plan/dns_zone.rego": ""}, policyresult.ErrRules},
		{"package の行を読めない rego がある", map[string]string{"conftest/plan/broken.rego": "deny contains msg if {\n\tmsg := \"x\"\n}\n"}, policyresult.ErrRules},
		{"env の .tf を HCL として読めない", map[string]string{"env/dev/broken.tf": "module \"x\" {\n"}, releasecheckdecl.ErrModuleSource},
	}
	for _, c := range unreadable {
		t.Run(c.name+"なら、成功せずにその理由で落ちる", func(t *testing.T) {
			t.Parallel()
			err := run(nil, &bytes.Buffer{}, tree(t, c.over))
			require.ErrorIs(t, err, c.want)
		})
	}

	t.Run("引数を受けない", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"extra"}, &bytes.Buffer{}, tree(t, nil)), errUsage)
	})

	t.Run("-help はフラグの解析の結果を返す", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"-help"}, &bytes.Buffer{}, tree(t, nil)), flag.ErrHelp)
	})
}

func Test_usecaseDirs(t *testing.T) {
	t.Parallel()

	t.Run("直下のディレクトリだけを返す", func(t *testing.T) {
		t.Parallel()
		got, err := usecaseDirs(os.DirFS(tree(t, map[string]string{"usecases/README.md": "x"})))
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"state-backend", "dns-zone"}, got)
	})

	t.Run("ディレクトリが無ければ errEmpty を返す", func(t *testing.T) {
		t.Parallel()
		root := tree(t, map[string]string{"usecases/state-backend/main.tf": "", "usecases/dns-zone/main.tf": "", "usecases/README.md": "x"})
		_, err := usecaseDirs(os.DirFS(root))
		require.ErrorIs(t, err, errEmpty)
	})
}

func Test_rulePackages(t *testing.T) {
	t.Parallel()

	t.Run("規則を持つ package だけを辞書順で返し、lib の package を数えない", func(t *testing.T) {
		t.Parallel()
		got, err := rulePackages(filepath.Join(tree(t, nil), policyDir))
		require.NoError(t, err)
		assert.Equal(t, []string{"plan.dns_zone", "plan.input", "plan.state_backend"}, got)
	})

	t.Run("Policy の木が無ければ ErrRules を返す", func(t *testing.T) {
		t.Parallel()
		_, err := rulePackages(filepath.Join(t.TempDir(), policyDir))
		require.ErrorIs(t, err, policyresult.ErrRules)
	})
}

func Test_finding(t *testing.T) {
	t.Parallel()

	t.Run("宣言のファイルの1行目を指す", func(t *testing.T) {
		t.Parallel()
		f := finding("x %s", "y")
		assert.Equal(t, ".github/settings/release-checks.json", f.File)
		assert.Equal(t, 1, f.Line)
		assert.Equal(t, "x y", f.Message)
	})
}

func decl(t *testing.T) releasecheckdecl.Decl {
	t.Helper()
	d, err := releasecheckdecl.Parse([]byte(declJSON))
	require.NoError(t, err)

	return d
}

func messages(fs []lintreport.Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.Message)
	}

	return out
}

func Test_checkUsecases(t *testing.T) {
	t.Parallel()

	t.Run("ディレクトリと宣言が合い、対象が呼ばれていれば違反を返さない", func(t *testing.T) {
		t.Parallel()
		got := checkUsecases(decl(t), []string{"dns-zone", "state-backend"}, map[string][]string{"state-backend": {"env/dev/identity"}})
		assert.Empty(t, got)
	})

	t.Run("振られていないディレクトリ、無いディレクトリ、呼ばれない対象をそれぞれ返す", func(t *testing.T) {
		t.Parallel()
		got := messages(checkUsecases(decl(t), []string{"state-backend", "finops"}, map[string][]string{"dns-zone": {"env/dev"}}))
		assert.ElementsMatch(t, []string{
			"usecase finops が usecases にも excluded_usecases にもありません",
			"usecase dns-zone のディレクトリ usecases/dns-zone がありません",
			"対象の usecase state-backend を module の source に名指す env の root がありません",
		}, got)
	})
}

func Test_checkChecks(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, raw string) checksdecl.Decl {
		t.Helper()
		d, err := checksdecl.Parse([]byte(raw))
		require.NoError(t, err)

		return d
	}

	t.Run("線の検証の検査がちょうど宣言にあれば違反を返さない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkChecks(decl(t), parse(t, checksJSON)))
	})

	t.Run("振られていない検査と、線の検証の検査でない宣言をそれぞれ返す", func(t *testing.T) {
		t.Parallel()
		got := messages(checkChecks(decl(t), parse(t, `{"checks": [
	{"name": "terraform-gates", "workflow": "terraform-gates.yaml", "paths": [], "scope": "tree", "required": true},
	{"name": "md-lint", "workflow": "md-lint.yaml", "paths": [], "scope": "tree", "required": true}
]}`)))
		assert.ElementsMatch(t, []string{
			"検査 md-lint（線の検証が走らせる検査）が common_checks にも other_checks にもありません",
			"検査 go-lint は .github/settings/checks.json の、線の検証が走らせる検査（scope が tree で required、plan_env を持たない）にありません",
		}, got)
	})
}

func Test_checkPackages(t *testing.T) {
	t.Parallel()

	t.Run("規則を持つ package がちょうど宣言にあれば違反を返さない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkPackages(decl(t), []string{"plan.dns_zone", "plan.input", "plan.state_backend"}))
	})

	t.Run("振られていない package と、木に無い宣言の package をそれぞれ返す", func(t *testing.T) {
		t.Parallel()
		got := messages(checkPackages(decl(t), []string{"plan.input", "plan.state_backend", "plan.finops"}))
		assert.ElementsMatch(t, []string{
			"package plan.finops が common_packages にも usecases にも excluded_packages にもありません",
			"package plan.dns_zone が conftest/plan の規則を持つ package にありません",
		}, got)
	})
}
