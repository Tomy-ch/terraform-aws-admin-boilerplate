package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/testenv"
)

var closeVPCAllRegions = []string{
	"ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2",
	"ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1",
	"us-east-1", "us-east-2", "us-west-1", "us-west-2",
}

// closeVPCOutputs は、modules/default-regions の outputs.tf と同じ形で、aws の集合を items にした本文を返す。
func closeVPCOutputs(items string) string {
	return "output \"by_partition\" {\n  description = \"d\"\n  value = {\n    aws = " + items + "\n  }\n}\n\n" +
		"output \"used_by_partition\" {\n  value = {\n    aws = toset([var.home_region, \"us-east-1\"])\n  }\n}\n"
}

func closeVPCSet(regions []string) string {
	return "toset([\"" + strings.Join(regions, "\", \"") + "\"])"
}

// closeVPCState は、立ち上げを閉じる順序の段まで終えたメンバーの identity root の plan の入口の state と、集合のファイルを
// 書き、state の path・集合のファイルの path・偽の道具の deps・偽の道具の置き場を返す。
func closeVPCState(t *testing.T, outputs string, knobs map[string]string, mutate func(*ciState)) (string, string, deps, string) {
	t.Helper()
	dir := t.TempDir()
	s := ciState{Mode: ciModePlan, Root: "dev-identity", Dir: dir, Out: filepath.Join(dir, "out.txt"), Profile: "tabp-dev-ci-plan", Region: "ap-northeast-1", Close: true, CloseTargets: new(1),
		Done: []string{stagePrepare, stageInit, stagePlan, stagePolicy, stageClose}}
	if mutate != nil {
		mutate(&s)
	}
	statePath := filepath.Join(dir, "state.json")
	require.NoError(t, s.save(statePath))
	regionsFile := filepath.Join(dir, "outputs.tf")
	require.NoError(t, os.WriteFile(regionsFile, []byte(outputs), 0o600))
	defaults := map[string]string{stepCICloseVPC + ".out": "0\n"}
	for name, body := range knobs {
		defaults[name] = body
	}
	tool, k := fakeFlow(t, defaults)
	return statePath, regionsFile, deps{readFile: os.ReadFile, tool: tool, stderr: &bytes.Buffer{}}, k
}

// closeVPCCalls は、偽の道具が既定の VPC の段で受けた AWS_REGION を、起動の順に返す。
func closeVPCCalls(t *testing.T, k string) []string {
	t.Helper()
	var regions []string
	for line := range strings.SplitSeq(readKnob(t, k, "calls.log"), "\n") {
		if !strings.HasPrefix(line, stepCICloseVPC+" ") {
			continue
		}
		m := regexp.MustCompile(` region=(\S*)`).FindStringSubmatch(line)
		require.Len(t, m, 2)
		regions = append(regions, m[1])
	}
	return regions
}

func Test_ciBootstrapCloseVPCStep(t *testing.T) {
	t.Parallel()

	all := closeVPCOutputs(closeVPCSet(closeVPCAllRegions))

	t.Run("集合のすべてのリージョンで0件なら、plan の role で読んで段を終わりに残す", func(t *testing.T) {
		t.Parallel()
		statePath, regionsFile, d, k := closeVPCState(t, all, nil, nil)
		var out bytes.Buffer
		got, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &out)
		require.NoError(t, err)
		assert.Equal(t, "✅ 17 のリージョンに既定の VPC はありません", got)
		assert.Equal(t, closeVPCAllRegions, closeVPCCalls(t, k))
		assert.Contains(t, readKnob(t, k, "calls.log"), stepCICloseVPC+" tf-local-close-vpc-")
		assert.Contains(t, readKnob(t, k, "calls.log"), "profile=tabp-dev-ci-plan")
		var want strings.Builder
		for _, r := range closeVPCAllRegions {
			want.WriteString(r + ": 既定の VPC 0 件\n")
		}
		assert.Equal(t, want.String(), out.String())
		s, lerr := loadCIState(statePath)
		require.NoError(t, lerr)
		assert.Contains(t, s.Done, stageCloseVPC)
		assert.Empty(t, s.Stage)
	})

	t.Run("1つのリージョンで1件でも、すべてのリージョンを読んでから判定として段の失敗を残し、終了コードは 1", func(t *testing.T) {
		t.Parallel()
		statePath, regionsFile, d, k := closeVPCState(t, all, map[string]string{stepCICloseVPC + ".10.out": "1\n"}, nil)
		var out bytes.Buffer
		_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &out)
		require.ErrorIs(t, err, errCloseVPCFound)
		assert.Equal(t, 1, exitCode(err))
		assert.Len(t, closeVPCCalls(t, k), 17)
		assert.Contains(t, out.String(), "eu-west-1: 既定の VPC 1 件\n")
		s, lerr := loadCIState(statePath)
		require.NoError(t, lerr)
		assert.Equal(t, stageCloseVPC, s.Stage)
		assert.True(t, s.Established)
		assert.NotContains(t, s.Done, stageCloseVPC)
	})

	t.Run("読めないリージョンがあれば、判定に届いていないとして段の失敗を残し、終了コードは 2。ログにアカウントの ID を出さない", func(t *testing.T) {
		t.Parallel()
		statePath, regionsFile, d, k := closeVPCState(t, all, map[string]string{
			stepCICloseVPC + ".3.rc":   "254",
			stepCICloseVPC + ".stderr": "\nAn error occurred (UnauthorizedOperation) when calling the DescribeVpcs operation: arn:aws:sts::123456789012:assumed-role/x/y is not authorized\n",
		}, nil)
		var out bytes.Buffer
		stderr := &bytes.Buffer{}
		d.stderr = stderr
		_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &out)
		require.ErrorIs(t, err, errCloseVPCUnread)
		assert.Equal(t, 2, exitCode(err))
		assert.Len(t, closeVPCCalls(t, k), 17)
		assert.Contains(t, out.String(), "ap-northeast-3: 読めません\n")
		assert.NotRegexp(t, `\d{12}`, out.String()+stderr.String())
		s, lerr := loadCIState(statePath)
		require.NoError(t, lerr)
		assert.Equal(t, stageCloseVPC, s.Stage)
		assert.False(t, s.Established)
	})

	for name, body := range map[string]string{
		"数でない":  "None\n",
		"負の数":   "-1\n",
		"空":     "",
		"2つの数":  "0\n0\n",
		"2以上の数": "2\n",
		"12桁の数": "123456789012\n",
	} {
		t.Run("応答が"+name+"なら読めないとして失敗する", func(t *testing.T) {
			t.Parallel()
			statePath, regionsFile, d, _ := closeVPCState(t, all, map[string]string{stepCICloseVPC + ".2.out": body}, nil)
			var out bytes.Buffer
			_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &out)
			require.ErrorIs(t, err, errCloseVPCUnread)
			assert.Contains(t, out.String(), "ap-northeast-2: 応答が件数ではありません\n")
			assert.NotContains(t, out.String(), "ap-northeast-2: 既定の VPC")
			assert.NotRegexp(t, `\d{12}`, out.String())
		})
	}

	t.Run("既定の VPC が在り、読めないリージョンもあれば、在ることを判定として返す", func(t *testing.T) {
		t.Parallel()
		statePath, regionsFile, d, _ := closeVPCState(t, all, map[string]string{stepCICloseVPC + ".1.rc": "254", stepCICloseVPC + ".2.out": "1\n"}, nil)
		_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &bytes.Buffer{})
		require.ErrorIs(t, err, errCloseVPCFound)
		assert.Equal(t, 1, exitCode(err))
	})

	for name, mutate := range map[string]func(*ciState){
		"立ち上げを閉じる順序の段が終わっていない": func(s *ciState) { s.Done = []string{stagePrepare, stageInit, stagePlan, stagePolicy} },
		"前の段が失敗している":           func(s *ciState) { s.Stage = stageClose },
	} {
		t.Run(name+"なら aws を起動せず、段の失敗も残さない", func(t *testing.T) {
			t.Parallel()
			statePath, regionsFile, d, k := closeVPCState(t, all, nil, mutate)
			before, err := loadCIState(statePath)
			require.NoError(t, err)
			var out bytes.Buffer
			got, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &out)
			require.NoError(t, err)
			assert.Equal(t, "前の段が終わっていないので既定の VPC を読みません", got)
			assert.Empty(t, closeVPCCalls(t, k))
			assert.Empty(t, out.String())
			s, err := loadCIState(statePath)
			require.NoError(t, err)
			assert.Equal(t, before, s)
		})
	}

	t.Run("その env を手放す removed block が無ければ、aws を起動せず段も残さない", func(t *testing.T) {
		t.Parallel()
		statePath, regionsFile, d, k := closeVPCState(t, all, nil, func(s *ciState) { s.CloseTargets = new(0) })
		got, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, "この env を手放す removed block が無いので既定の VPC を読みません", got)
		assert.Empty(t, closeVPCCalls(t, k))
		s, lerr := loadCIState(statePath)
		require.NoError(t, lerr)
		assert.NotContains(t, s.Done, stageCloseVPC)
	})

	for name, v := range map[string]*int{"無い": nil, "負": new(-1)} {
		t.Run("順序の段を終えた state の手放す removed block の数が"+name+"なら、aws を起動せず壊れた state として拒む", func(t *testing.T) {
			t.Parallel()
			statePath, regionsFile, d, k := closeVPCState(t, all, nil, func(s *ciState) { s.CloseTargets = v })
			_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &bytes.Buffer{})
			require.ErrorIs(t, err, errCIState)
			assert.Empty(t, closeVPCCalls(t, k))
			s, lerr := loadCIState(statePath)
			require.NoError(t, lerr)
			assert.Equal(t, stageCloseVPC, s.Stage)
			assert.False(t, s.Established)
		})
	}

	t.Run("state に手放す removed block の数の key が無ければ、aws を起動せず壊れた state として段の失敗に残す", func(t *testing.T) {
		t.Parallel()
		statePath, regionsFile, d, k := closeVPCState(t, all, nil, nil)
		raw, err := os.ReadFile(statePath)
		require.NoError(t, err)
		var m map[string]any
		require.NoError(t, json.Unmarshal(raw, &m))
		require.Contains(t, m, "close_targets")
		delete(m, "close_targets")
		raw, err = json.Marshal(m)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(statePath, raw, 0o600))
		_, err = ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &bytes.Buffer{})
		require.ErrorIs(t, err, errCIState)
		assert.Empty(t, closeVPCCalls(t, k))
		s, lerr := loadCIState(statePath)
		require.NoError(t, lerr)
		assert.Equal(t, stageCloseVPC, s.Stage)
	})

	t.Run("壊れた state の段の失敗を残せなければ、壊れた state に保存の失敗を足して返す", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "書けないディレクトリを作る")
		statePath, regionsFile, d, k := closeVPCState(t, all, nil, func(s *ciState) { s.CloseTargets = new(-1) })
		dir := filepath.Dir(statePath)
		require.NoError(t, os.Chmod(dir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &bytes.Buffer{})
		require.ErrorIs(t, err, errCIState)
		require.ErrorIs(t, err, fs.ErrPermission)
		assert.Empty(t, closeVPCCalls(t, k))
	})

	t.Run("全リージョンが0件でも、段の終わりを state に残せなければ成功しない", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "書けないディレクトリを作る")
		statePath, regionsFile, d, _ := closeVPCState(t, all, nil, nil)
		dir := filepath.Dir(statePath)
		require.NoError(t, os.Chmod(dir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &bytes.Buffer{})
		require.ErrorIs(t, err, fs.ErrPermission)
		s, lerr := loadCIState(statePath)
		require.NoError(t, lerr)
		assert.NotContains(t, s.Done, stageCloseVPC)
	})

	t.Run("集合を読めなければ aws を起動せず、判定に届いていないとして段の失敗を残す", func(t *testing.T) {
		t.Parallel()
		statePath, regionsFile, d, k := closeVPCState(t, closeVPCOutputs(closeVPCSet(closeVPCAllRegions[1:])), nil, nil)
		_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &bytes.Buffer{})
		require.ErrorIs(t, err, errCloseVPCRegions)
		assert.Equal(t, 2, exitCode(err))
		assert.Empty(t, closeVPCCalls(t, k))
		s, lerr := loadCIState(statePath)
		require.NoError(t, lerr)
		assert.Equal(t, stageCloseVPC, s.Stage)
		assert.False(t, s.Established)
	})

	t.Run("判定の失敗を state に残せなければ、判定の失敗に保存の失敗を足して返す", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "書けないディレクトリを作る")
		statePath, regionsFile, d, _ := closeVPCState(t, all, map[string]string{stepCICloseVPC + ".1.out": "1\n"}, nil)
		dir := filepath.Dir(statePath)
		require.NoError(t, os.Chmod(dir, 0o500))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &bytes.Buffer{})
		require.ErrorIs(t, err, errCloseVPCFound)
		require.ErrorIs(t, err, fs.ErrPermission)
	})

	t.Run("state を読めなければ読まない", func(t *testing.T) {
		t.Parallel()
		_, err := ciBootstrapCloseVPCStep([]string{"-state", filepath.Join(t.TempDir(), "absent.json"), "-regions-file", "x"}, deps{stderr: &bytes.Buffer{}}, &bytes.Buffer{})
		require.ErrorIs(t, err, errCIState)
	})

	for name, mutate := range map[string]func(*ciState){
		"apply の入口":   func(s *ciState) { s.Mode = ciModeApply },
		"順序の段を要らない入口": func(s *ciState) { s.Close = false },
	} {
		t.Run(name+"の state なら errUsage", func(t *testing.T) {
			t.Parallel()
			statePath, regionsFile, d, k := closeVPCState(t, all, nil, mutate)
			_, err := ciBootstrapCloseVPCStep([]string{"-state", statePath, "-regions-file", regionsFile}, d, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
			assert.Empty(t, closeVPCCalls(t, k))
		})
	}

	for name, args := range map[string][]string{
		"-state が無い":        {"-regions-file", "f"},
		"-regions-file が無い": {"-state", "s"},
		"余分な引数がある":          {"-state", "s", "-regions-file", "f", "x"},
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()
			_, err := ciBootstrapCloseVPCStep(args, deps{stderr: &bytes.Buffer{}}, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_closeVPCRegions(t *testing.T) {
	t.Parallel()

	read := func(body string) func(string) ([]byte, error) {
		return func(string) ([]byte, error) { return []byte(body), nil }
	}

	t.Run("by_partition の aws の集合を、宣言の順に読む", func(t *testing.T) {
		t.Parallel()
		got, err := closeVPCRegions(read(closeVPCOutputs(closeVPCSet(closeVPCAllRegions))), "outputs.tf")
		require.NoError(t, err)
		assert.Equal(t, closeVPCAllRegions, got)
	})

	dup := append(append([]string{}, closeVPCAllRegions[1:]...), closeVPCAllRegions[1])
	for name, body := range map[string]string{
		"集合が0件":   closeVPCOutputs("toset([])"),
		"集合が16件":  closeVPCOutputs(closeVPCSet(closeVPCAllRegions[1:])),
		"集合が18件":  closeVPCOutputs(closeVPCSet(append(append([]string{}, closeVPCAllRegions...), "me-south-1"))),
		"重なりで17件": closeVPCOutputs(closeVPCSet(dup)),
		"リージョンの名前でない要素":           closeVPCOutputs(closeVPCSet(append(append([]string{}, closeVPCAllRegions[1:]...), "global"))),
		"文字列の literal でない要素":      closeVPCOutputs("toset([var.region])"),
		"toset でない":               closeVPCOutputs("[\"us-east-1\"]"),
		"一覧でない":                   closeVPCOutputs("toset(var.regions)"),
		"aws の key が無い":           "output \"by_partition\" {\n  value = {\n    aws-cn = toset([\"cn-north-1\"])\n  }\n}\n",
		"value が object でない":      "output \"by_partition\" {\n  value = var.x\n}\n",
		"value が無い":               "output \"by_partition\" {\n  description = \"d\"\n}\n",
		"output by_partition が無い": "output \"used_by_partition\" {\n  value = {}\n}\n",
		"HCL として読めない":             "output \"by_partition\" {\n",
		"17件でも条件式の要素":             closeVPCOutputs("toset([\"" + strings.Join(closeVPCAllRegions[1:], "\", \"") + "\", true ? \"ap-northeast-1\" : \"x\"])"),
		"17件でも補間の要素":              closeVPCOutputs("toset([\"" + strings.Join(closeVPCAllRegions[1:], "\", \"") + "\", \"ap-northeast-${1}\"])"),
		"aws の key が2つ":           "output \"by_partition\" {\n  value = {\n    aws = " + closeVPCSet(closeVPCAllRegions) + "\n    aws = " + closeVPCSet(closeVPCAllRegions) + "\n  }\n}\n",
	} {
		t.Run(name+"なら errCloseVPCRegions", func(t *testing.T) {
			t.Parallel()
			_, err := closeVPCRegions(read(body), "outputs.tf")
			require.ErrorIs(t, err, errCloseVPCRegions)
		})
	}

	t.Run("ファイルを読めなければ errCloseVPCRegions", func(t *testing.T) {
		t.Parallel()
		_, err := closeVPCRegions(os.ReadFile, filepath.Join(t.TempDir(), "absent.tf"))
		require.ErrorIs(t, err, errCloseVPCRegions)
	})
}

func Test_ciRunCloseVPC(t *testing.T) {
	t.Parallel()

	t.Run("結果の行を書けなければ、残りのリージョンを読まずに失敗を返す", func(t *testing.T) {
		t.Parallel()
		statePath, regionsFile, d, k := closeVPCState(t, closeVPCOutputs(closeVPCSet(closeVPCAllRegions)), nil, nil)
		s, err := loadCIState(statePath)
		require.NoError(t, err)
		err = ciRunCloseVPC(s, d, regionsFile, failingWriter{})
		require.ErrorIs(t, err, errWrite)
		assert.Len(t, closeVPCCalls(t, k), 1)
	})

	t.Run("集合を読めなければ aws を起動しない", func(t *testing.T) {
		t.Parallel()
		statePath, regionsFile, d, k := closeVPCState(t, closeVPCOutputs("toset([])"), nil, nil)
		s, err := loadCIState(statePath)
		require.NoError(t, err)
		err = ciRunCloseVPC(s, d, regionsFile, &bytes.Buffer{})
		require.ErrorIs(t, err, errCloseVPCRegions)
		assert.Empty(t, closeVPCCalls(t, k))
	})
}

func Test_regionLiteral(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want string
		ok   bool
	}{
		"リージョンの名前の literal":   {`"us-east-1"`, "us-east-1", true},
		"リージョンの名前でない literal": {`"global"`, "", false},
		"補間":  {`"us-east-${1}"`, "", false},
		"条件式": {`true ? "us-east-1" : "x"`, "", false},
		"数":   {`1`, "", false},
		"変数":  {`var.region`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expr, diags := hclsyntax.ParseExpression([]byte(c.src), "x.tf", hcl.InitialPos)
			require.False(t, diags.HasErrors())
			got, ok := regionLiteral(expr)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_closeVPCPartition(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, src string) hclsyntax.Expression {
		t.Helper()
		expr, diags := hclsyntax.ParseExpression([]byte(src), "x.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors())
		return expr
	}

	t.Run("ほかの partition の key を飛ばして aws の集合を読む", func(t *testing.T) {
		t.Parallel()
		got, err := closeVPCPartition(parse(t, "{\n  aws-cn = toset([\"cn-north-1\"])\n  aws = toset([\"us-east-1\", \"us-west-2\"])\n}"))
		require.NoError(t, err)
		assert.Equal(t, []string{"us-east-1", "us-west-2"}, got)
	})

	for name, src := range map[string]string{
		"object でない":     "toset([\"us-east-1\"])",
		"aws の key が無い":  "{\n  aws-cn = toset([\"cn-north-1\"])\n}",
		"toset の引数が2つ":   "{\n  aws = toset([\"us-east-1\"], [])\n}",
		"重なり":            "{\n  aws = toset([\"us-east-1\", \"us-east-1\"])\n}",
		"リージョンの名前でない文字列": "{\n  aws = toset([\"US-EAST-1\"])\n}",
	} {
		t.Run(name+"なら errCloseVPCRegions", func(t *testing.T) {
			t.Parallel()
			_, err := closeVPCPartition(parse(t, src))
			require.ErrorIs(t, err, errCloseVPCRegions)
		})
	}

	t.Run("空の集合は、数の検査の前にそのまま返す", func(t *testing.T) {
		t.Parallel()
		got, err := closeVPCPartition(parse(t, "{\n  aws = toset([])\n}"))
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}
