package egressdecl

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ TOML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const testSSOT = `# comment
[class.base]
hosts = ["b1.test", "b2.test"]
ips = ["127.0.0.100"]

[class.mise]
hosts = [
  "m1.test",
  "m2.test",
]

[class.image]
includes = ["mise"]
hosts = ["i1.test"]

[job."a.yaml:one"]
classes = ["image"]
extra = ["x1.test"]

[job."b.yaml:two"]
classes = []

[job."b.yaml:audited"]
egress_policy = "audit"

[root."env/t/identity"]
jobs = ["a.yaml:one"]

[type.aws_x_]
hosts = ["i1.test"]

[type.aws_none]
hosts = []
`

// editorconfig-checker-enable

func writeFile(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(t, os.WriteFile(p, []byte(body), 0o644))
}

func newSSOT() *Decl {
	return &Decl{
		classes: map[string]*class{}, jobs: map[string]*jobSpec{},
		roots: map[string]*rootSpec{}, types: map[string]*typeSpec{}, regionSets: map[string]*regionSetSpec{},
	}
}

func mustParse(t *testing.T, body string) *Decl {
	t.Helper()
	s, err := Parse(body)
	require.NoError(t, err)
	return s
}

func TestParse(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("クラスとジョブを宣言順で読む", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT)
			assert.Len(t, s.classes, 3)
			assert.Equal(t, []string{"a.yaml:one", "b.yaml:two", "b.yaml:audited"}, s.jobOrder)
			assert.Equal(t, []string{"b1.test", "b2.test"}, s.baseHosts)
			assert.Equal(t, []string{"127.0.0.100"}, s.baseIPs)
			assert.Equal(t, []string{"mise"}, s.classes["image"].includes)
			assert.Equal(t, policyAudit, s.jobs["b.yaml:audited"].policy)
			assert.Equal(t, []string{"env/t/identity"}, s.rootOrder)
			assert.Equal(t, []string{"a.yaml:one"}, s.roots["env/t/identity"].jobs)
			assert.Equal(t, []string{"aws_x_", "aws_none"}, s.typeOrder)
			assert.Equal(t, []string{"i1.test"}, s.types["aws_x_"].hosts)
			assert.Empty(t, s.types["aws_none"].hosts)
		})

		t.Run("region_set の集合で、宛先の {<set>} を展開する", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT+"\n[region_set.d]\nregions = [\"us-east-1\", \"eu-west-1\"]\n\n[type.aws_r_]\nhosts = [\"r.{d}.amazonaws.com\"]\n")
			assert.Equal(t, []string{"r.us-east-1.amazonaws.com", "r.eu-west-1.amazonaws.com"}, s.types["aws_r_"].hosts)
		})

		t.Run("egress_policy 未指定は block とみなす", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT)
			assert.Equal(t, policyBlock, s.jobs["a.yaml:one"].policy)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("region_set の regions の無い集合を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse(testSSOT + "\n[region_set.d]\n\n[type.aws_r_]\nhosts = [\"r.{d}.amazonaws.com\"]\n")
			require.ErrorIs(t, err, errSSOTRegionSet)
		})

		t.Run("region_set の展開の失敗を伝播する", func(t *testing.T) {
			t.Parallel()
			_, err := Parse(testSSOT + "\n[region_set.d]\nregions = [\"us-east-1\"]\n")
			require.ErrorIs(t, err, errSSOTRegionSet)
		})

		t.Run("セクションの外の値を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse(`hosts = ["x.test"]`)
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})

		t.Run("解釈できない行を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[class.base]\nhosts\n")
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})

		t.Run("同一セクション内のキー重複を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[class.base]\nhosts = [\"a.test\"]\nhosts = [\"b.test\"]\n")
			require.ErrorIs(t, err, errSSOTDuplicate)
		})
	})
}

func Test_stripComment(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("行末コメントを落とす", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, `hosts = ["a.test"] `, stripComment(`hosts = ["a.test"] # note`))
		})

		t.Run("コメントが無い行はそのまま返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "[class.base]", stripComment("[class.base]"))
		})
	})
}

func Test_parseAssignment(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("スカラーを読む", func(t *testing.T) {
			t.Parallel()
			key, values, next, err := parseAssignment([]string{`egress_policy = "audit"`}, 0)
			require.NoError(t, err)
			assert.Equal(t, "egress_policy", key)
			assert.Equal(t, []string{"audit"}, values)
			assert.Equal(t, 0, next)
		})

		t.Run("1 行の配列を読む", func(t *testing.T) {
			t.Parallel()
			key, values, next, err := parseAssignment([]string{`hosts = ["a.test", "b.test"]`}, 0)
			require.NoError(t, err)
			assert.Equal(t, "hosts", key)
			assert.Equal(t, []string{"a.test", "b.test"}, values)
			assert.Equal(t, 0, next)
		})

		t.Run("複数行の配列は閉じ括弧まで取り込む", func(t *testing.T) {
			t.Parallel()
			lines := []string{"hosts = [", `  "a.test",`, `  "b.test", # note`, "]"}
			key, values, next, err := parseAssignment(lines, 0)
			require.NoError(t, err)
			assert.Equal(t, "hosts", key)
			assert.Equal(t, []string{"a.test", "b.test"}, values)
			assert.Equal(t, 3, next)
		})

		t.Run("空配列を読む", func(t *testing.T) {
			t.Parallel()
			key, values, _, err := parseAssignment([]string{"classes = []"}, 0)
			require.NoError(t, err)
			assert.Equal(t, "classes", key)
			assert.Empty(t, values)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("代入として読めない行を弾く", func(t *testing.T) {
			t.Parallel()
			_, _, _, err := parseAssignment([]string{"hosts:"}, 0)
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})

		t.Run("単一引用符の要素を弾く", func(t *testing.T) {
			t.Parallel()
			_, _, _, err := parseAssignment([]string{`hosts = ['a.test', "b.test"]`}, 0)
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})

		t.Run("引用符の無い要素を弾く", func(t *testing.T) {
			t.Parallel()
			_, _, _, err := parseAssignment([]string{"hosts = [", "  a.test,", "]"}, 0)
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})

		for name, lines := range map[string][]string{
			"閉じ括弧の後ろに別の配列が続く": {`hosts = ["a.test"] ["b.test"]`},
			"閉じ括弧の後ろに要素が続く":   {`hosts = ["a.test"] "b.test"`},
			"要素の間のカンマが無い":     {`hosts = ["a.test" "b.test"]`},
			"カンマが続く":          {`hosts = ["a.test",, "b.test"]`},
			"引用符の無い Q を含む":    {`hosts = [Q]`},
			"複数行で要素の間のカンマが無い": {"hosts = [", `  "a.test"`, `  "b.test",`, "]"},
		} {
			t.Run(name+"配列を弾く", func(t *testing.T) {
				t.Parallel()
				_, _, _, err := parseAssignment(lines, 0)
				require.ErrorIs(t, err, ErrSSOTSyntax)
			})
		}

		t.Run("配列のキーへのスカラーを弾く", func(t *testing.T) {
			t.Parallel()
			_, _, _, err := parseAssignment([]string{`hosts = "a.test"`}, 0)
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})

		t.Run("スカラーのキーへの配列を弾く", func(t *testing.T) {
			t.Parallel()
			_, _, _, err := parseAssignment([]string{`egress_policy = ["audit"]`}, 0)
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})

		t.Run("閉じ括弧の後ろの余りを弾く", func(t *testing.T) {
			t.Parallel()
			_, _, _, err := parseAssignment([]string{`hosts = ["a.test"] x`}, 0)
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})

		t.Run("閉じられていない配列を弾く", func(t *testing.T) {
			t.Parallel()
			_, _, _, err := parseAssignment([]string{"hosts = [", `  "a.test",`}, 0)
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})
	})
}

func Test_assign(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("クラスのキーを載せる", func(t *testing.T) {
			t.Parallel()
			c := &class{}
			require.NoError(t, assign(section{class: c}, "includes", []string{"mise"}))
			require.NoError(t, assign(section{class: c}, "hosts", []string{"a.test"}))
			require.NoError(t, assign(section{class: c}, "ips", []string{"127.0.0.100"}))
			assert.Equal(t, []string{"mise"}, c.includes)
			assert.Equal(t, []string{"a.test"}, c.hosts)
			assert.Equal(t, []string{"127.0.0.100"}, c.ips)
		})

		t.Run("ジョブのキーを載せる", func(t *testing.T) {
			t.Parallel()
			j := &jobSpec{}
			require.NoError(t, assign(section{job: j}, "classes", []string{"image"}))
			require.NoError(t, assign(section{job: j}, "extra", []string{"a.test"}))
			require.NoError(t, assign(section{job: j}, "egress_policy", []string{policyAudit}))
			assert.Equal(t, []string{"image"}, j.classes)
			assert.Equal(t, []string{"a.test"}, j.extra)
			assert.Equal(t, policyAudit, j.policy)
		})

		t.Run("root のキーを載せる", func(t *testing.T) {
			t.Parallel()
			r := &rootSpec{}
			require.NoError(t, assign(section{root: r}, "jobs", []string{"a.yaml:one"}))
			assert.Equal(t, []string{"a.yaml:one"}, r.jobs)
		})

		t.Run("type のキーを載せる", func(t *testing.T) {
			t.Parallel()
			ty := &typeSpec{}
			require.NoError(t, assign(section{typ: ty}, "hosts", []string{"a.test"}))
			assert.Equal(t, []string{"a.test"}, ty.hosts)
		})

		t.Run("region_set のキーを載せる", func(t *testing.T) {
			t.Parallel()
			rs := &regionSetSpec{}
			require.NoError(t, assign(section{regionSet: rs}, "regions", []string{"us-east-1"}))
			assert.Equal(t, []string{"us-east-1"}, rs.regions)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("未知のキーを弾く", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, assign(section{class: &class{}}, "endpoints", []string{"a.test"}), ErrSSOTSyntax)
		})

		t.Run("クラスのキーをジョブへ書けない", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, assign(section{job: &jobSpec{}}, "includes", []string{"mise"}), ErrSSOTSyntax)
		})

		t.Run("ips をジョブへ書けない", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, assign(section{job: &jobSpec{}}, "ips", []string{"127.0.0.100"}), ErrSSOTSyntax)
		})

		t.Run("root へ hosts を書けない", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, assign(section{root: &rootSpec{}}, "hosts", []string{"a.test"}), ErrSSOTSyntax)
		})

		t.Run("region_set へ hosts を書けない", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, assign(section{regionSet: &regionSetSpec{}}, "hosts", []string{"a.test"}), ErrSSOTSyntax)
		})

		t.Run("type へ jobs を書けない", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, assign(section{typ: &typeSpec{}}, "jobs", []string{"a.yaml:one"}), ErrSSOTSyntax)
		})

		t.Run("リスト内の重複を弾く", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, assign(section{class: &class{}}, "hosts", []string{"a.test", "a.test"}), errSSOTDuplicate)
		})
	})
}

func Test_requireUnique(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("重複が無ければ成功する", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, requireUnique([]string{"a", "b"}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("重複を弾く", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, requireUnique([]string{"a", "b", "a"}), errSSOTDuplicate)
		})
	})
}

func Test_Decl_openSection(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("各セクションを登録し、代入の宛先を返す", func(t *testing.T) {
			t.Parallel()
			s := newSSOT()
			c, err := s.openSection("class", "base")
			require.NoError(t, err)
			j, err := s.openSection("job", "a.yaml:one")
			require.NoError(t, err)
			r, err := s.openSection("root", "tf/root")
			require.NoError(t, err)
			ty, err := s.openSection("type", "aws_x_")
			require.NoError(t, err)
			rs, err := s.openSection("region_set", "d")
			require.NoError(t, err)
			assert.Equal(t, section{regionSet: s.regionSets["d"]}, rs)
			assert.Equal(t, section{class: s.classes["base"]}, c)
			assert.Equal(t, section{job: s.jobs["a.yaml:one"]}, j)
			assert.Equal(t, section{root: s.roots["tf/root"]}, r)
			assert.Equal(t, section{typ: s.types["aws_x_"]}, ty)
			assert.Equal(t, []string{"a.yaml:one"}, s.jobOrder)
			assert.Equal(t, []string{"tf/root"}, s.rootOrder)
			assert.Equal(t, []string{"aws_x_"}, s.typeOrder)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for kind, name := range map[string]string{
			"class": "base", "job": "a.yaml:one", "root": "tf/root", "type": "aws_x_", "region_set": "d",
		} {
			t.Run(kind+"の重複を弾く", func(t *testing.T) {
				t.Parallel()
				s := newSSOT()
				_, err := s.openSection(kind, name)
				require.NoError(t, err)
				_, err = s.openSection(kind, name)
				require.ErrorIs(t, err, errSSOTDuplicate)
			})
		}
	})
}

func Test_Decl_expandRegionSets(t *testing.T) {
	t.Parallel()

	withSets := func(sets map[string][]string) *Decl {
		s := newSSOT()
		for name, rs := range sets {
			s.regionSets[name] = &regionSetSpec{regions: rs}
		}
		return s
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("class・job の extra・type の宛先を、集合の宣言順に展開する", func(t *testing.T) {
			t.Parallel()
			s := withSets(map[string][]string{"d": {"us-east-1", "eu-west-1"}})
			s.classes["c"] = &class{hosts: []string{"a.test", "c.{d}.amazonaws.com"}}
			s.jobs["a.yaml:one"] = &jobSpec{extra: []string{"j.{d}.amazonaws.com"}}
			s.jobOrder = []string{"a.yaml:one"}
			s.types["aws_r_"] = &typeSpec{hosts: []string{"r-{d}.amazonaws.com"}}
			s.typeOrder = []string{"aws_r_"}
			require.NoError(t, s.expandRegionSets())
			assert.Equal(t, []string{"a.test", "c.us-east-1.amazonaws.com", "c.eu-west-1.amazonaws.com"}, s.classes["c"].hosts)
			assert.Equal(t, []string{"j.us-east-1.amazonaws.com", "j.eu-west-1.amazonaws.com"}, s.jobs["a.yaml:one"].extra)
			assert.Equal(t, []string{"r-us-east-1.amazonaws.com", "r-eu-west-1.amazonaws.com"}, s.types["aws_r_"].hosts)
		})

		t.Run("region_set が無ければ宛先を変えない", func(t *testing.T) {
			t.Parallel()
			s := newSSOT()
			s.classes["c"] = &class{hosts: []string{"a.test"}}
			require.NoError(t, s.expandRegionSets())
			assert.Equal(t, []string{"a.test"}, s.classes["c"].hosts)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			sets  map[string][]string
			hosts []string
		}{
			"未知の集合":           {map[string][]string{"d": {"us-east-1"}}, []string{"a.{d}.test", "b.{x}.test"}},
			"使われない集合":         {map[string][]string{"d": {"us-east-1"}, "u": {"us-east-1"}}, []string{"a.{d}.test"}},
			"空の集合":            {map[string][]string{"d": {}}, []string{"a.{d}.test"}},
			"region の形でない要素":  {map[string][]string{"d": {"global"}}, []string{"a.{d}.test"}},
			"名前の無い {}":        {map[string][]string{"d": {"us-east-1"}}, []string{"a.{d}.test", "b.{}.test"}},
			"1 つの宛先に 2 つの {}": {map[string][]string{"d": {"us-east-1"}}, []string{"{d}.{d}.test"}},
		} {
			t.Run(name+"を弾く", func(t *testing.T) {
				t.Parallel()
				s := withSets(tc.sets)
				s.types["aws_r_"] = &typeSpec{hosts: tc.hosts}
				s.typeOrder = []string{"aws_r_"}
				require.ErrorIs(t, s.expandRegionSets(), errSSOTRegionSet)
			})
		}

		t.Run("展開した宛先と、同じリストのリテラルの宛先の重複を弾く", func(t *testing.T) {
			t.Parallel()
			s := withSets(map[string][]string{"d": {"us-east-1"}})
			s.types["aws_r_"] = &typeSpec{hosts: []string{"a.{d}.test", "a.us-east-1.test"}}
			s.typeOrder = []string{"aws_r_"}
			require.ErrorIs(t, s.expandRegionSets(), errSSOTDuplicate)
		})

		t.Run("job の extra の未知の集合を弾く", func(t *testing.T) {
			t.Parallel()
			s := newSSOT()
			s.jobs["a.yaml:one"] = &jobSpec{extra: []string{"j.{d}.test"}}
			s.jobOrder = []string{"a.yaml:one"}
			require.ErrorIs(t, s.expandRegionSets(), errSSOTRegionSet)
		})

		t.Run("class の未知の集合を弾く", func(t *testing.T) {
			t.Parallel()
			s := newSSOT()
			s.classes["c"] = &class{hosts: []string{"c.{d}.test"}}
			require.ErrorIs(t, s.expandRegionSets(), errSSOTRegionSet)
		})
	})
}

func Test_Decl_validate(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("base クラスの hosts を暗黙適用分として取り出す", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT)
			assert.Equal(t, []string{"b1.test", "b2.test"}, s.baseHosts)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("未定義クラスの includes を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[class.image]\nincludes = [\"nope\"]\n")
			require.ErrorIs(t, err, errSSOTUnknownClass)
		})

		t.Run("base 以外のクラスの ips を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[class.mise]\nips = [\"127.0.0.100\"]\n")
			require.ErrorIs(t, err, errSSOTIPScope)
		})

		t.Run("IPv4 でない ips を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[class.base]\nips = [\"127.0.0.100:53\"]\n")
			require.ErrorIs(t, err, errSSOTIP)
		})

		t.Run("クラスの port 付きの宛先を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[class.base]\nhosts = [\"github.com:443\"]\n")
			require.ErrorIs(t, err, errSSOTDomain)
		})

		t.Run("クラスの循環継承を弾く", func(t *testing.T) {
			t.Parallel()
			body := "[class.a]\nincludes = [\"b\"]\n\n[class.b]\nincludes = [\"a\"]\n\n" +
				"[job.\"w.yaml:j\"]\nclasses = [\"a\"]\n"
			_, err := Parse(body)
			require.ErrorIs(t, err, errSSOTClassCycle)
		})

		for name, body := range map[string]string{
			"大文字を含む":   "[type.AWS_x_]\nhosts = []\n",
			"_ が続く":    "[type.aws__x]\nhosts = []\n",
			"_ で始まる":   "[type._aws]\nhosts = []\n",
			"ハイフンを含む":  "[type.aws-x]\nhosts = []\n",
			"1 要素の接頭辞": "[type.aws_]\nhosts = [\"x.test\"]\n",
		} {
			t.Run("type の名前が"+name+"なら弾く", func(t *testing.T) {
				t.Parallel()
				_, err := Parse(body)
				require.ErrorIs(t, err, errSSOTTypeName)
			})
		}

		t.Run("宛先の無い接頭辞の type を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[type.aws_x_]\nhosts = []\n")
			require.ErrorIs(t, err, errSSOTTypeHosts)
		})

		t.Run("宛先の無い型名の type は受ける", func(t *testing.T) {
			t.Parallel()
			s, err := Parse("[type.aws_x]\nhosts = []\n")
			require.NoError(t, err)
			assert.Empty(t, s.types["aws_x"].hosts)
		})

		t.Run("1 要素の型名の type は受ける", func(t *testing.T) {
			t.Parallel()
			s, err := Parse("[type.http]\nhosts = [\"example.test\"]\n")
			require.NoError(t, err)
			assert.Equal(t, []string{"example.test"}, s.types["http"].hosts)
		})

		t.Run("type の port 付きの宛先を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[type.aws_x_]\nhosts = [\"kms.test:443\"]\n")
			require.ErrorIs(t, err, errSSOTDomain)
		})

		t.Run("root の不正を validateRoot から伝播する", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[root.\"tf/root\"]\njobs = [\"w.yaml:nope\"]\n")
			require.ErrorIs(t, err, errSSOTUnknownJob)
		})
	})
}

func Test_Decl_validateRoot(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言済みのジョブを持つ相対パスを受ける", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT)
			assert.NoError(t, s.validateRoot("env/admin/identity", &rootSpec{jobs: []string{"a.yaml:one"}}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, root := range map[string]string{
			"絶対パス":        "/env/admin",
			"親を指す":        "../env",
			"途中で親へ戻る":     "env/../../x",
			"正規化されていない":   "env//admin",
			"末尾にスラッシュがある": "env/admin/",
			"現在のディレクトリ":   ".",
			"バックスラッシュを含む": `env\admin`,
		} {
			t.Run(name+"の root を弾く", func(t *testing.T) {
				t.Parallel()
				s := mustParse(t, testSSOT)
				require.ErrorIs(t, s.validateRoot(root, &rootSpec{}), errSSOTRootPath)
			})
		}

		t.Run("未定義のジョブを弾く", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT)
			require.ErrorIs(t, s.validateRoot("tf/root", &rootSpec{jobs: []string{"w.yaml:nope"}}), errSSOTUnknownJob)
		})
	})
}

func Test_Decl_validateJob(t *testing.T) {
	t.Parallel()

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("未知の egress_policy を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[job.\"w.yaml:j\"]\negress_policy = \"warn\"\n")
			require.ErrorIs(t, err, errSSOTPolicy)
		})

		t.Run("audit ジョブがクラスを持つことを弾く", func(t *testing.T) {
			t.Parallel()
			body := "[class.x]\nhosts = [\"x.test\"]\n\n[job.\"w.yaml:j\"]\negress_policy = \"audit\"\nclasses = [\"x\"]\n"
			_, err := Parse(body)
			require.ErrorIs(t, err, errSSOTPolicy)
		})

		t.Run("audit ジョブが許可リストを持つことを弾く", func(t *testing.T) {
			t.Parallel()
			body := "[job.\"w.yaml:j\"]\negress_policy = \"audit\"\nextra = [\"a.test\"]\n"
			_, err := Parse(body)
			require.ErrorIs(t, err, errSSOTPolicy)
		})

		t.Run("base の明示宣言を弾く", func(t *testing.T) {
			t.Parallel()
			body := "[class.base]\nhosts = [\"b.test\"]\n\n[job.\"w.yaml:j\"]\nclasses = [\"base\"]\n"
			_, err := Parse(body)
			require.ErrorIs(t, err, errSSOTBaseClass)
		})

		t.Run("未定義クラスの宣言を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[job.\"w.yaml:j\"]\nclasses = [\"nope\"]\n")
			require.ErrorIs(t, err, errSSOTUnknownClass)
		})

		t.Run("extra の port 付きの宛先を弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Parse("[job.\"w.yaml:j\"]\nextra = [\"hooks.slack.com:443\"]\n")
			require.ErrorIs(t, err, errSSOTDomain)
		})
	})
}

func Test_Decl_hostsFor(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("base → クラス（継承込み）→ extra の順で並べる", func(t *testing.T) {
			t.Parallel()
			hosts, err := mustParse(t, testSSOT).hostsFor("a.yaml:one")
			require.NoError(t, err)
			assert.Equal(t, []string{"b1.test", "b2.test", "m1.test", "m2.test", "i1.test", "x1.test"}, hosts)
		})

		t.Run("クラス宣言が無いジョブは base だけを持つ", func(t *testing.T) {
			t.Parallel()
			hosts, err := mustParse(t, testSSOT).hostsFor("b.yaml:two")
			require.NoError(t, err)
			assert.Equal(t, []string{"b1.test", "b2.test"}, hosts)
		})

		t.Run("audit ジョブは許可リストを持たない", func(t *testing.T) {
			t.Parallel()
			hosts, err := mustParse(t, testSSOT).hostsFor("b.yaml:audited")
			require.NoError(t, err)
			assert.Empty(t, hosts)
		})

		// 循環の検出が訪問済みを消し忘れると、正しい菱形の継承を循環と取り違える。
		t.Run("共通の継承元を 2 経路で持つクラスは循環と見なさない", func(t *testing.T) {
			t.Parallel()
			body := "[class.a]\nhosts = [\"a.test\"]\n\n[class.b]\nincludes = [\"a\"]\n\n[class.c]\nincludes = [\"a\"]\n\n" +
				"[job.\"w.yaml:j\"]\nclasses = [\"b\", \"c\"]\n"
			hosts, err := mustParse(t, body).hostsFor("w.yaml:j")
			require.NoError(t, err)
			assert.Equal(t, []string{"a.test"}, hosts)
		})

		t.Run("クラス間で重複するホストは初出だけを残す", func(t *testing.T) {
			t.Parallel()
			body := "[class.base]\nhosts = [\"b.test\"]\n\n[class.x]\nhosts = [\"b.test\", \"x.test\"]\n\n" +
				"[job.\"w.yaml:j\"]\nclasses = [\"x\"]\nextra = [\"x.test\"]\n"
			hosts, err := mustParse(t, body).hostsFor("w.yaml:j")
			require.NoError(t, err)
			assert.Equal(t, []string{"b.test", "x.test"}, hosts)
		})
	})
}

func Test_Decl_expandClass(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("継承元を先に展開する", func(t *testing.T) {
			t.Parallel()
			out := &orderedHosts{seen: map[string]bool{}}
			require.NoError(t, mustParse(t, testSSOT).expandClass("image", out, map[string]bool{}))
			assert.Equal(t, []string{"m1.test", "m2.test", "i1.test"}, out.list)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("未定義クラスを弾く", func(t *testing.T) {
			t.Parallel()
			out := &orderedHosts{seen: map[string]bool{}}
			err := mustParse(t, testSSOT).expandClass("nope", out, map[string]bool{})
			require.ErrorIs(t, err, errSSOTUnknownClass)
		})

		t.Run("循環を弾く", func(t *testing.T) {
			t.Parallel()
			s := &Decl{classes: map[string]*class{"a": {includes: []string{"a"}}}, jobs: map[string]*jobSpec{}}
			out := &orderedHosts{seen: map[string]bool{}}
			require.ErrorIs(t, s.expandClass("a", out, map[string]bool{}), errSSOTClassCycle)
		})
	})
}

func Test_orderedHosts_add(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("初出順を保ったまま重複を落とす", func(t *testing.T) {
			t.Parallel()
			o := &orderedHosts{seen: map[string]bool{}}
			o.add([]string{"a", "b"})
			o.add([]string{"b", "c"})
			assert.Equal(t, []string{"a", "b", "c"}, o.list)
		})
	})
}

func Test_validateDomain(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		for name, d := range map[string]string{
			"ドメイン名":      "github.com",
			"先頭のワイルドカード": "*.blob.core.windows.net",
			"ハイフンを含むラベル": "mise-versions.jdx.dev",
		} {
			t.Run(name+"を通す", func(t *testing.T) {
				t.Parallel()
				assert.NoError(t, validateDomain(d))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for name, d := range map[string]string{
			"port 付き":       "github.com:443",
			"単独のワイルドカード":    "*",
			"途中のワイルドカード":    "a.*.b",
			"ラベルの無いワイルドカード": "*.",
			"空文字":      "",
			"先頭のハイフン":  "-a.com",
			"末尾のハイフン":  "a-.com",
			"空のラベル":    "a..com",
			"空白":       "a .com",
			"ドットの無い名前": "localhost",
			"アンダースコア":  "_srv.example.com",
		} {
			t.Run(name+"を弾く", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, validateDomain(d), errSSOTDomain)
			})
		}
	})
}

func Test_validateIP(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		for name, v := range map[string]string{
			"loopback のアドレス":    "127.0.0.100",
			"loopback の下端":      "127.0.0.0",
			"loopback の上端":      "127.255.255.255",
			"loopback 全体の CIDR": "127.0.0.0/8",
			"単一アドレスの CIDR":      "127.0.0.100/32",
		} {
			t.Run(name+"を通す", func(t *testing.T) {
				t.Parallel()
				assert.NoError(t, validateIP(v))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for name, v := range map[string]string{
			"全 IPv4 の CIDR":      "0.0.0.0/0",
			"loopback より広い CIDR": "127.0.0.0/7",
			"loopback の直下の外":     "126.255.255.255",
			"loopback の直上の外":     "128.0.0.0",
			"loopback の外の CIDR":  "128.0.0.0/8",
			"private の CIDR":     "10.0.0.0/8",
			"外部のアドレス":            "8.8.8.8",
			"IPv6":               "::1",
			"IPv6 の CIDR":        "::1/128",
			"IPv4 射影の IPv6":      "::ffff:127.0.0.1",
			"欠けたアドレス":            "1.2.3",
			"port 付き":            "127.0.0.100:53",
			"範囲外の prefix 長":      "127.0.0.0/33",
			"空文字":                "",
		} {
			t.Run(name+"を弾く", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, validateIP(v), errSSOTIP)
			})
		}
	})
}

func TestRead(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("リポジトリの宣言のファイルを読んで解析する", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, ".github/egress.toml", testSSOT)
			d, err := Read(repo)
			require.NoError(t, err)
			assert.Equal(t, []string{"a.yaml:one", "b.yaml:two", "b.yaml:audited"}, d.Jobs())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言のファイルが無ければ、読んだパスを名指して弾く", func(t *testing.T) {
			t.Parallel()
			_, err := Read(t.TempDir())
			require.ErrorIs(t, err, os.ErrNotExist)
			assert.Contains(t, err.Error(), "read "+File)
		})

		t.Run("宣言を解釈できなければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, File, "hosts = [\"x.test\"]\n")
			_, err := Read(repo)
			require.ErrorIs(t, err, ErrSSOTSyntax)
		})
	})
}

func Test_Decl_Allowed(t *testing.T) {
	t.Parallel()

	s := mustParse(t, testSSOT)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("block のジョブは base → クラス → extra の許可リストを返し、audit ではない", func(t *testing.T) {
			t.Parallel()
			hosts, audit, err := s.Allowed("a.yaml:one")
			require.NoError(t, err)
			assert.False(t, audit)
			assert.Equal(t, []string{"b1.test", "b2.test", "m1.test", "m2.test", "i1.test", "x1.test"}, hosts)
		})

		t.Run("audit のジョブは空の許可リストと audit を返す", func(t *testing.T) {
			t.Parallel()
			hosts, audit, err := s.Allowed("b.yaml:audited")
			require.NoError(t, err)
			assert.True(t, audit)
			assert.Empty(t, hosts)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言に無いジョブは、その鍵を名指して弾く", func(t *testing.T) {
			t.Parallel()
			_, _, err := s.Allowed("c.yaml:none")
			require.ErrorIs(t, err, errJobUndeclared)
			assert.Contains(t, err.Error(), "c.yaml:none")
		})
	})
}

func Test_Decl_Jobs(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ジョブの鍵を宣言の順で返し、返した値を変えても宣言は変わらない", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT)
			got := s.Jobs()
			assert.Equal(t, []string{"a.yaml:one", "b.yaml:two", "b.yaml:audited"}, got)
			got[0] = "x"
			assert.Equal(t, "a.yaml:one", s.Jobs()[0])
		})
	})
}

func Test_Decl_BaseIPs(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("base クラスの ips を返し、返した値を変えても宣言は変わらない", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT)
			got := s.BaseIPs()
			assert.Equal(t, []string{"127.0.0.100"}, got)
			got[0] = "x"
			assert.Equal(t, []string{"127.0.0.100"}, s.BaseIPs())
		})

		t.Run("base クラスが無ければ空を返す", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, mustParse(t, "[job.\"a.yaml:one\"]\nclasses = []\n").BaseIPs())
		})
	})
}

func Test_Decl_Roots(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root のパスを宣言の順で返し、返した値を変えても宣言は変わらない", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT+"\n[root.\"env/t\"]\njobs = [\"b.yaml:two\"]\n")
			got := s.Roots()
			assert.Equal(t, []string{"env/t/identity", "env/t"}, got)
			got[0] = "x"
			assert.Equal(t, []string{"env/t/identity", "env/t"}, s.Roots())
		})
	})
}

func Test_Decl_RootJobs(t *testing.T) {
	t.Parallel()

	s := mustParse(t, testSSOT)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root が名指すジョブを宣言の順で返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{"a.yaml:one"}, s.RootJobs("env/t/identity"))
		})

		t.Run("複数のジョブを、辞書順でなく宣言の順のまま全件返し、返した値を変えても宣言は変わらない", func(t *testing.T) {
			t.Parallel()
			m := mustParse(t, testSSOT+"\n[root.\"env/t\"]\njobs = [\"b.yaml:two\", \"a.yaml:one\"]\n")
			got := m.RootJobs("env/t")
			assert.Equal(t, []string{"b.yaml:two", "a.yaml:one"}, got)
			got[0] = "x"
			assert.Equal(t, []string{"b.yaml:two", "a.yaml:one"}, m.RootJobs("env/t"))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言に無い root は空を返す", func(t *testing.T) {
			t.Parallel()
			assert.Nil(t, s.RootJobs("env/t"))
		})
	})
}

func Test_Decl_Types(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("type を宣言の順で返し、返した値を変えても宣言は変わらない", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT)
			got := s.Types()
			assert.Equal(t, []string{"aws_x_", "aws_none"}, got)
			got[0] = "x"
			assert.Equal(t, []string{"aws_x_", "aws_none"}, s.Types())
		})
	})
}

func Test_Decl_TypeHosts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("type の宛先を返し、返した値を変えても宣言は変わらない", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, testSSOT)
			got := s.TypeHosts("aws_x_")
			assert.Equal(t, []string{"i1.test"}, got)
			got[0] = "x"
			assert.Equal(t, []string{"i1.test"}, s.TypeHosts("aws_x_"))
		})

		t.Run("region_set を展開した宛先を返す", func(t *testing.T) {
			t.Parallel()
			s := mustParse(t, "[region_set.used]\nregions = [\"ap-northeast-1\", \"us-east-1\"]\n[type.aws_kms_]\nhosts = [\"kms.{used}.amazonaws.com\"]\n")
			assert.Equal(t, []string{"kms.ap-northeast-1.amazonaws.com", "kms.us-east-1.amazonaws.com"}, s.TypeHosts("aws_kms_"))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言に無い type は空を返す", func(t *testing.T) {
			t.Parallel()
			assert.Nil(t, mustParse(t, testSSOT).TypeHosts("aws_y_"))
		})
	})
}

func Test_Decl_HasJob(t *testing.T) {
	t.Parallel()

	s := mustParse(t, testSSOT)
	for _, key := range s.Jobs() {
		assert.True(t, s.HasJob(key), key)
	}
	assert.False(t, s.HasJob("missing.yaml:none"))
	assert.False(t, s.HasJob(""))
}

func Test_Decl_validateRegionSets(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		regions []string
		wantErr bool
	}{
		"region の形の要素だけなら通る": {[]string{"us-east-1", "ap-northeast-1"}, false},
		"空の集合は拒む":            {nil, true},
		"region の形でない要素は拒む":  {[]string{"us-east"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSSOT()
			s.regionSets["r"] = &regionSetSpec{regions: c.regions}
			err := s.validateRegionSets()
			if !c.wantErr {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, errSSOTRegionSet)
		})
	}
}

func Test_Decl_expandHosts(t *testing.T) {
	t.Parallel()

	ssot := func() *Decl {
		s := newSSOT()
		s.regionSets["r"] = &regionSetSpec{regions: []string{"us-east-1", "us-west-2"}}
		return s
	}

	t.Run("{<name>} を集合の各 region に展開し、使った集合を記す", func(t *testing.T) {
		t.Parallel()
		used := map[string]bool{}
		got, err := ssot().expandHosts("class a", []string{"a.test", "kms.{r}.amazonaws.com"}, used)
		require.NoError(t, err)
		assert.Equal(t, []string{"a.test", "kms.us-east-1.amazonaws.com", "kms.us-west-2.amazonaws.com"}, got)
		assert.Equal(t, map[string]bool{"r": true}, used)
	})

	for name, c := range map[string]struct {
		hosts []string
		want  error
	}{
		"{} が2つ": {[]string{"{r}.{r}.test"}, errSSOTRegionSet},
		"未知の集合":  {[]string{"{x}.test"}, errSSOTRegionSet},
		"展開した宛先とリテラルの宛先の重複": {[]string{"kms.us-east-1.test", "kms.{r}.test"}, errSSOTDuplicate},
	} {
		t.Run(name+"なら拒む", func(t *testing.T) {
			t.Parallel()
			_, err := ssot().expandHosts("class a", c.hosts, map[string]bool{})
			require.ErrorIs(t, err, c.want)
		})
	}
}

func Test_Decl_validateClass(t *testing.T) {
	t.Parallel()

	t.Run("base の ips と、ドメイン名の宛先と、定義されたクラスの includes は通る", func(t *testing.T) {
		t.Parallel()
		s := newSSOT()
		s.classes["aws"] = &class{}
		require.NoError(t, s.validateClass("base", &class{ips: []string{"127.0.0.1"}, hosts: []string{"a.test"}, includes: []string{"aws"}}))
	})

	for name, c := range map[string]struct {
		name string
		c    *class
		want error
	}{
		"base でないクラスの ips":  {"aws", &class{ips: []string{"127.0.0.1"}}, errSSOTIPScope},
		"loopback の外の ips":  {"base", &class{ips: []string{"10.0.0.1"}}, errSSOTIP},
		"ドメイン名でない宛先":        {"aws", &class{hosts: []string{"a.test:443"}}, errSSOTDomain},
		"未定義のクラスの includes": {"aws", &class{includes: []string{"nope"}}, errSSOTUnknownClass},
	} {
		t.Run(name+"は拒む", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, newSSOT().validateClass(c.name, c.c), c.want)
		})
	}
}

func Test_Decl_validateType(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		name  string
		hosts []string
		want  error
	}{
		"宛先を持つ接頭辞":   {"aws_x_", []string{"x.test"}, nil},
		"宛先を持たない型名":  {"aws_none", nil, nil},
		"型の形でない名前":   {"AWS", nil, errSSOTTypeName},
		"宛先を持たない接頭辞": {"aws_x_", nil, errSSOTTypeHosts},
		"ドメイン名でない宛先": {"aws_x", []string{"*x.test"}, errSSOTDomain},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSSOT()
			s.types[c.name] = &typeSpec{hosts: c.hosts}
			err := s.validateType(c.name)
			if c.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.want)
		})
	}
}
