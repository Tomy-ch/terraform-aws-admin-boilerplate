package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/cientry"
	"scripts/lib/xerrors"
)

const env = "dev"

func judged(t *testing.T, base, cand tree, ev evidence) ([]rootVerdict, error) {
	t.Helper()
	return judge(factsOf(t, base, env, true), factsOf(t, cand, env, false), ev)
}

// reasonsOf は、root の判定の理由を1つの文字列にします。
func reasonsOf(vs []rootVerdict) string {
	var sb strings.Builder
	for _, v := range vs {
		for _, r := range v.reasons {
			sb.WriteString(v.dir + ": " + r + "\n")
		}
	}
	return sb.String()
}

// assertNoReasons は、どの root の判定も理由を持たないことを確かめます。
func assertNoReasons(t *testing.T, vs []rootVerdict) {
	t.Helper()
	for _, v := range vs {
		assert.Empty(t, v.reasons, v.dir)
	}
}

// assertReasonsOnlyIn は、ディレクトリ dir の root の判定だけが理由を持つことを確かめます。
func assertReasonsOnlyIn(t *testing.T, vs []rootVerdict, dir string) {
	t.Helper()
	for _, v := range vs {
		if v.dir == dir {
			assert.NotEmpty(t, v.reasons, v.dir)
		} else {
			assert.Empty(t, v.reasons, v.dir)
		}
	}
}

func dropC(tr tree) tree { return tr.workloadJobs(env, "classes = [\"wl\"]") }

// regionTree は、workload root が module scan に2 region の集合を渡し、子が for_each = var.regions・region = each.key で
// ECR の scanning configuration と GuardDuty の型を置く木。宛先は region_set used-regions で展開する。
func regionTree(regions ...string) tree {
	quoted := "[\"" + strings.Join(regions, "\", \"") + "\"]"
	tr := s1(env)
	tr["env/dev/main.tf"] = "resource \"aws_kms_key\" \"k\" {}\nmodule \"scan\" {\n  source  = \"../../modules/scan\"\n  regions = " + quoted + "\n}\n"
	tr["modules/scan/main.tf"] = "variable \"regions\" {}\n" +
		"resource \"aws_ecr_registry_scanning_configuration\" \"s\" {\n  for_each = toset(var.regions)\n  region   = each.key\n}\n" +
		"resource \"aws_guardduty_detector\" \"d\" {\n  for_each = toset(var.regions)\n  region   = each.key\n}\n"
	return tr.section("region_set.used-regions", "regions = "+quoted).
		section("class.scan", "hosts = [\"api.ecr.{used-regions}.amazonaws.com\", \"guardduty.{used-regions}.amazonaws.com\"]").
		section("type.aws_ecr_registry_scanning_configuration", "hosts = [\"api.ecr.{used-regions}.amazonaws.com\"]").
		section("type.aws_guardduty_", "hosts = [\"guardduty.{used-regions}.amazonaws.com\"]").
		workloadJobs(env, "classes = [\"wl\", \"c\", \"scan\"]")
}

// providerTree は、ブロックの region を省いた型 aws_kms_ を、provider の region が region の workload root に置く木。
func providerTree(region, wlHosts string) tree {
	tr := s1(env)
	tr["env/dev/main.tf"] = "provider \"aws\" {\n  region = \"" + region + "\"\n}\nresource \"aws_kms_key\" \"k\" {}\n"
	return tr.section("type.aws_kms_", "hosts = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]").
		section("class.wl", "hosts = "+wlHosts)
}

// renamePlanWL は、workload の plan の job を dev-workload2 へ改名し、その job の節を body にします。
func renamePlanWL(tr tree, body string) tree {
	n := namesOf(env)
	renamed := n.planWF + ":dev-workload2"
	tr[".github/workflows/"+n.planWF] = workflowFile(
		wfJob("dev-identity", runStep("make ci-plan-dev-identity RUNNER_MODE=host")),
		wfJob("dev-workload2", runStep("make ci-plan-dev-workload RUNNER_MODE=host")))
	return tr.section(jobHeader(n.planWL), "").section(jobHeader(renamed), body).
		section(rootHeader("env/dev"), jobsLine(renamed, n.applyWL))
}

func Test_judge(t *testing.T) {
	t.Parallel()

	success, failure := stateSuccess, stateNotSuccess
	type tc struct {
		base, cand func() tree
		ev         evidence
		want       error // nil なら受け付ける
		reason     string
		// onlyIn が空でなければ、理由がその root にだけ在ることも見る。
		onlyIn string
	}
	cases := map[string]tc{
		"module と許可を同じ変更で外す候補は、条件A で root・job・宛先を名指して拒む": {
			base: func() tree { return s0(env) }, cand: func() tree { return dropC(s0(env).dropM()) },
			ev: evOf(success, success), want: errAllowA, reason: "env/dev: terraform-plan-dev.yaml:dev-workload が m.example.com を通しません",
		},
		"第一段（module と型だけ外し、許可を残す）は受け付ける": {
			base: func() tree { return s0(env) }, cand: func() tree { return s1(env) }, ev: evOf(success, success),
		},
		"第一段の成功の後の第二段（許可を外す）は受け付ける": {
			base: func() tree { return s1(env) }, cand: func() tree { return dropC(s1(env)) }, ev: evOf(success, success),
		},
		"第一段の apply が失敗した後の第二段は、条件B で拒む": {
			base: func() tree { return s1(env) }, cand: func() tree { return dropC(s1(env)) }, ev: evOf(success, failure),
			want: errAllowB, reason: "m.example.com を通しません（条件B",
		},
		"失敗の後に、許可を残して HCL だけ直す候補は受け付ける": {
			base: func() tree { return s1(env) },
			cand: func() tree {
				tr := s1(env)
				tr["env/dev/main.tf"] += "resource \"aws_kms_alias\" \"a\" {}\n"
				return tr
			},
			ev: evOf(success, failure),
		},
		"失敗の後の revert（module・型・許可を戻す）は受け付ける": {
			base: func() tree { return s1(env) }, cand: func() tree { return s0(env) }, ev: evOf(success, failure),
		},
		"identity が失敗し workload が skip のとき、workload の許可を外す候補を拒む": {
			base: func() tree { return s1(env) }, cand: func() tree { return dropC(s1(env)) }, ev: evOf(failure, failure), want: errAllowB,
		},
		"identity だけ成功のとき、identity の job の許可だけ外す候補は受け付ける": {
			base: func() tree { return withIdentityC(s1(env)) }, cand: func() tree { return s1(env) }, ev: evOf(success, failure),
		},
		"identity だけ成功のとき、workload の job の許可を外す候補を拒む": {
			base: func() tree { return withIdentityC(s1(env)) }, cand: func() tree { return dropC(withIdentityC(s1(env))) }, ev: evOf(success, failure), want: errAllowB,
		},
		"identity の job だけが要る宛先を通さなければ、条件A で identity だけを名指して拒む": {
			base: func() tree { return s1(env) },
			cand: func() tree {
				n := namesOf(env)
				return s1(env).section(jobHeader(n.planID), "classes = []").section(jobHeader(n.applyID), "classes = []")
			},
			ev: evOf(success, success), want: errAllowA, onlyIn: "env/dev/identity",
			reason: "env/dev/identity: terraform-plan-dev.yaml:dev-identity が iam.example.com を通しません（条件A",
		},
		"identity だけ失敗のとき、identity の job の許可を減らす候補を、条件B で identity だけを名指して拒む": {
			base: func() tree { return withIdentityC(s1(env)) }, cand: func() tree { return s1(env) },
			ev: evOf(failure, success), want: errAllowB, onlyIn: "env/dev/identity",
			reason: "env/dev/identity: terraform-plan-dev.yaml:dev-identity が m.example.com を通しません（条件B",
		},
		"identity の apply の job だけが無くても拒む": {
			base: func() tree { return s1(env) }, cand: func() tree { return s1(env) }, ev: evOf(stateAbsent, success), want: errJobAbsent, onlyIn: "env/dev/identity",
		},
		"完了した attempt に apply の job が無ければ、許可を外す候補を拒む": {
			base: func() tree { return s1(env) }, cand: func() tree { return dropC(s1(env)) }, ev: evOf(success, stateAbsent), want: errJobAbsent,
		},
		"完了した attempt に apply の job が無ければ、許可を残す候補も拒む": {
			base: func() tree { return s1(env) }, cand: func() tree { return s1(env) }, ev: evOf(stateAbsent, stateAbsent), want: errJobAbsent,
		},
		"未完了の attempt では、許可を外す候補を条件B で拒む": {
			base: func() tree { return s1(env) }, cand: func() tree { return dropC(s1(env)) }, ev: evOf(stateRunning, stateRunning), want: errAllowB,
		},
		"未完了の attempt でも、許可を残す候補は受け付ける": {
			base: func() tree { return s1(env) }, cand: func() tree { return s1(env) }, ev: evOf(stateRunning, stateRunning),
		},
		"region を module と region_set の両方から外す候補は、外した region の ECR の宛先を名指して拒む": {
			base: func() tree { return regionTree("ap-northeast-1", "us-east-1") }, cand: func() tree { return regionTree("ap-northeast-1") },
			ev: evOf(success, success), want: errAllowA, reason: "が api.ecr.us-east-1.amazonaws.com を通しません（条件A",
		},
		"region の第一段（HCL と型だけ外し、extra で旧 region の宛先を残す）は受け付ける": {
			base: func() tree { return regionTree("ap-northeast-1", "us-east-1") }, cand: regionFirstStage, ev: evOf(success, success),
		},
		"region の第二段は、その root の成功の後なら受け付ける": {
			base: regionFirstStage, cand: func() tree { return regionTree("ap-northeast-1") }, ev: evOf(success, success),
		},
		"region の第二段は、その root の失敗の後なら拒む": {
			base: regionFirstStage, cand: func() tree { return regionTree("ap-northeast-1") }, ev: evOf(success, failure), want: errAllowB,
		},
		"provider の region を変えて東京の宛先も外す候補は、東京の宛先を名指して拒む": {
			base: func() tree {
				return providerTree("ap-northeast-1", "[\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]")
			},
			cand:   func() tree { return providerTree("us-east-1", "[\"kms.us-east-1.amazonaws.com\"]") },
			ev:     evOf(success, success),
			want:   errAllowA,
			reason: "が kms.ap-northeast-1.amazonaws.com を通しません",
		},
		"us-east-1 の宛先だけを許す候補は、基準の provider が us-east-1 なら受け付ける": {
			base: func() tree {
				return providerTree("us-east-1", "[\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]")
			},
			cand: func() tree { return providerTree("us-east-1", "[\"kms.us-east-1.amazonaws.com\"]") },
			ev:   evOf(success, success),
		},
		"provider の region を変えても東京の宛先を保つ候補は受け付ける": {
			base: func() tree {
				return providerTree("ap-northeast-1", "[\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]")
			},
			cand: func() tree {
				return providerTree("us-east-1", "[\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]")
			},
			ev: evOf(success, success),
		},
		"class を外して同じ宛先を extra に置く候補は、成功の後に受け付ける": {
			base: func() tree { return s1(env) }, cand: func() tree { return moveCToExtra(s1(env)) }, ev: evOf(success, success),
		},
		"class を外して同じ宛先を extra に置く候補は、失敗の後も受け付ける（実効の許可で比べる）": {
			base: func() tree { return s1(env) }, cand: func() tree { return moveCToExtra(s1(env)) }, ev: evOf(success, failure),
		},
		"includes から外しても、extra が同じ宛先を保てば受け付ける": {
			base: includesTree,
			cand: func() tree {
				return includesTree().section("class.wl", "hosts = [\"kms.example.com\"]").workloadJobs(env, "classes = [\"wl\"]\nextra = [\"m.example.com\"]")
			},
			ev: evOf(success, failure),
		},
		"includes から外して同じ宛先を保たなければ拒む": {
			base: includesTree,
			cand: func() tree { return includesTree().section("class.wl", "hosts = [\"kms.example.com\"]") },
			ev:   evOf(success, failure), want: errAllowB,
		},
		"module と class を同時に外しても、extra が要る宛先を保てば受け付ける": {
			base: func() tree { return s0(env) }, cand: func() tree { return moveCToExtra(s0(env).dropM()) }, ev: evOf(success, success),
		},
		"ワイルドカードを具体名へ縮める候補を拒む": {
			base: func() tree { return withExtra("*.example.net") }, cand: func() tree { return withExtra("a.example.net") }, ev: evOf(success, failure), want: errAllowB,
		},
		"ワイルドカードを深いワイルドカードへ縮める候補を拒む": {
			base: func() tree { return withExtra("*.example.net") }, cand: func() tree { return withExtra("*.svc.example.net") }, ev: evOf(success, failure), want: errAllowB,
		},
		"ワイルドカードを広げる候補は受け付ける": {
			base: func() tree { return withExtra("*.svc.example.net") }, cand: func() tree { return withExtra("*.example.net") }, ev: evOf(success, failure),
		},
		"同じ字面のワイルドカードは受け付ける": {
			base: func() tree { return withExtra("*.example.net") }, cand: func() tree { return withExtra("*.example.net") }, ev: evOf(success, failure),
		},
		"具体名をワイルドカードで保つ候補は受け付ける": {
			base: func() tree { return withExtra("a.example.net") }, cand: func() tree { return withExtra("*.example.net") }, ev: evOf(success, failure),
		},
		"apex をワイルドカードだけにする候補を拒む（*. は apex を含まない）": {
			base: func() tree { return withExtra("example.net") }, cand: func() tree { return withExtra("*.example.net") }, ev: evOf(success, failure), want: errAllowB,
		},
		"base の ips だけを外す候補は受け付ける（比べるのはドメインだけ）": {
			base: func() tree { return s1(env) }, cand: func() tree { return s1(env).section("class.base", "hosts = [\"github.com\"]") }, ev: evOf(success, failure),
		},
		"基準の audit の job を block にする候補を拒む": {
			base: func() tree { return s1(env).section(jobHeader(namesOf(env).planWL), "egress_policy = \"audit\"") },
			cand: func() tree { return s1(env) },
			ev:   evOf(success, failure), want: errAuditB,
		},
		"job を改名して許可を1つ減らす候補を拒む": {
			base: func() tree { return s1(env) }, cand: func() tree { return renamePlanWL(s1(env), "classes = [\"wl\"]") }, ev: evOf(success, failure), want: errAllowB,
		},
		"job を改名しても許可を保つ候補は受け付ける": {
			base: func() tree { return s1(env) }, cand: func() tree { return renamePlanWL(s1(env), "classes = [\"wl\", \"c\"]") }, ev: evOf(success, failure),
		},
		"identity だけを実行していた job が workload も実行し始め、workload の job の和に足りなければ拒む": {
			base: func() tree { return s1(env) }, cand: func() tree { return identityJobRunsWorkload("classes = [\"idn\", \"wl\"]") }, ev: evOf(success, failure), want: errAllowB,
		},
		"identity だけを実行していた job が workload も実行し始め、workload の job の和まで広げれば受け付ける": {
			base: func() tree { return s1(env) }, cand: func() tree { return identityJobRunsWorkload("classes = [\"idn\", \"wl\", \"c\"]") }, ev: evOf(success, failure),
		},
		"新しい job が、許可の違う2つの job の片方の許可だけなら拒む": {
			base: twoRunnersTree, cand: func() tree { return renamePlanWL(twoRunnersTree(), "classes = [\"wl\", \"c\"]") }, ev: evOf(success, failure), want: errAllowB,
		},
		"新しい job が、許可の違う2つの job の和を持てば受け付ける": {
			base: twoRunnersTree, cand: func() tree { return renamePlanWL(twoRunnersTree(), "classes = [\"wl\", \"c\", \"d\"]") }, ev: evOf(success, failure),
		},
		"和を取る job に audit があれば、新しい block の job を拒む": {
			base: func() tree {
				return twoRunnersTree().section(jobHeader(namesOf(env).planWL), "egress_policy = \"audit\"")
			},
			cand: func() tree { return renamePlanWL(twoRunnersTree(), "classes = [\"wl\", \"c\", \"d\"]") },
			ev:   evOf(success, failure), want: errAuditB,
		},
		"受付を起動しない基準の木でも、両 root の成功なら条件A だけで受け付ける": {
			base: unwiredTree, cand: func() tree { return s1(env) }, ev: evOf(success, success),
		},
		"受付を起動しない基準の木で両 root が成功でも、要る宛先を通さない候補は条件A で拒む": {
			base: unwiredTree, cand: func() tree { return s1(env).workloadJobs(env, "classes = [\"c\"]") }, ev: evOf(success, success),
			want: errAllowA, onlyIn: "env/dev", reason: "env/dev: terraform-plan-dev.yaml:dev-workload が kms.example.com を通しません（条件A",
		},
		"受付を起動しない基準の木で workload が失敗なら、許可を変えない候補も拒む": {
			base: unwiredTree, cand: func() tree { return s1(env) }, ev: evOf(success, failure), want: errNotWired,
		},
		"受付を起動しない基準の木で attempt が未完了なら、許可を変えない候補も拒む": {
			base: unwiredTree, cand: func() tree { return s1(env) }, ev: evOf(stateRunning, stateRunning), want: errNotWired,
		},
	}
	for _, step := range []string{"if: ${{ always() }}", "continue-on-error: true"} {
		cases["受付の step に "+step+" を持つ基準の木は受付を起動する形と読まない"] = tc{
			base: func() tree {
				tr := s1(env)
				tr[".github/workflows/deploy-gate-dev.yaml"] = gateFile(env, sourceStep, strings.Replace(egressStep, "        run: make promotion", "        "+step+"\n        run: make promotion", 1))
				return tr
			},
			cand: func() tree { return s1(env) }, ev: evOf(success, failure), want: errNotWired,
		}
	}
	cases["受付の step が別の job に在る基準の木は受付を起動する形と読まない"] = tc{
		base: func() tree {
			tr := s1(env)
			tr[".github/workflows/deploy-gate-dev.yaml"] = gateFile(env, sourceStep) + wfJob("other", egressStep)
			return tr
		},
		cand: func() tree { return s1(env) }, ev: evOf(success, failure), want: errNotWired,
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			vs, err := judged(t, c.base(), c.cand(), c.ev)
			if c.want == nil {
				require.NoError(t, err, reasonsOf(vs))
				assertNoReasons(t, vs)
				return
			}
			require.ErrorIs(t, err, c.want)
			assert.True(t, isReject(err) || xerrors.Is(err, errJobAbsent))
			assert.Contains(t, reasonsOf(vs), c.reason)
			if c.onlyIn != "" {
				assertReasonsOnlyIn(t, vs, c.onlyIn)
			}
		})
	}

	t.Run("片方の root の apply の job が無ければ、もう片方は照らさずに unjudged と記録する", func(t *testing.T) {
		t.Parallel()
		vs, err := judged(t, s1(env), dropC(s1(env)), evOf(success, stateAbsent))
		require.ErrorIs(t, err, errJobAbsent)
		require.Len(t, vs, 2)
		assert.Equal(t, ruleNone, vs[0].rule)
		assert.Empty(t, vs[0].reasons)
		got := report(testPR, otherTip, outcome{tip: tipSHA, ev: evOf(success, stateAbsent), treesRead: true, roots: vs})
		assert.Contains(t, got, "promotion-egress: env/dev/identity success - unjudged\n")
		assert.Contains(t, got, "promotion-egress: env/dev absent - reject\n")
	})

	t.Run("片方だけ成功のとき、成功の root は条件A、不成功の root は条件A+B を記録する", func(t *testing.T) {
		t.Parallel()
		vs, err := judged(t, s1(env), s1(env), evOf(success, failure))
		require.NoError(t, err)
		require.Len(t, vs, 2)
		assert.Equal(t, rootVerdict{kind: cientry.RootIdentity, dir: "env/dev/identity", state: success, rule: ruleA, jobs: 2, hosts: 1}, vs[0])
		assert.Equal(t, rootVerdict{kind: cientry.RootWorkload, dir: "env/dev", state: failure, rule: ruleAB, jobs: 2, hosts: 1}, vs[1])
	})

	t.Run("受付を起動しない基準の木の不成功は success-required を記録する", func(t *testing.T) {
		t.Parallel()
		vs, err := judged(t, unwiredTree(), s1(env), evOf(success, failure))
		require.ErrorIs(t, err, errNotWired)
		assert.Equal(t, ruleA, vs[0].rule)
		assert.Equal(t, ruleSuccess, vs[1].rule)
	})

	t.Run("成功した起点から、第一段の失敗、許可を保つ修正の失敗、第二段の拒否、成功の後の第二段の受付まで", func(t *testing.T) {
		t.Parallel()
		sZero := s0(env)
		sOne := s0(env).dropM()
		sTwo := s0(env).dropM()
		sTwo["env/dev/main.tf"] += "resource \"aws_kms_alias\" \"a\" {}\n"
		second := dropC(sTwo.clone())

		_, err := judged(t, sZero, sOne, evOf(success, success))
		require.NoError(t, err, "S0 の成功の後の第一段")
		_, err = judged(t, sOne, sTwo, evOf(success, failure))
		require.NoError(t, err, "第一段の失敗の後の、許可を保つ修正")
		_, err = judged(t, sTwo, second, evOf(success, failure))
		require.ErrorIs(t, err, errAllowB, "修正も失敗した後の第二段")
		_, err = judged(t, sTwo, second, evOf(success, success))
		require.NoError(t, err, "S2 の成功の後の第二段")
	})
}

func withIdentityC(tr tree) tree {
	n := namesOf(env)
	return tr.section(jobHeader(n.planID), "classes = [\"idn\", \"c\"]").section(jobHeader(n.applyID), "classes = [\"idn\", \"c\"]")
}

func regionFirstStage() tree {
	return regionTree("ap-northeast-1").workloadJobs(env, "classes = [\"wl\", \"c\", \"scan\"]\nextra = [\"api.ecr.us-east-1.amazonaws.com\", \"guardduty.us-east-1.amazonaws.com\"]")
}

func moveCToExtra(tr tree) tree {
	return tr.workloadJobs(env, "classes = [\"wl\"]\nextra = [\"m.example.com\"]")
}

// includesTree は、workload の job が class wl だけを持ち、wl が includes で c（m.example.com）を持つ木。
func includesTree() tree {
	return s1(env).section("class.wl", "includes = [\"c\"]\nhosts = [\"kms.example.com\"]").workloadJobs(env, "classes = [\"wl\"]")
}

func withExtra(host string) tree {
	return s1(env).workloadJobs(env, "classes = [\"wl\", \"c\"]\nextra = [\""+host+"\"]")
}

// identityJobRunsWorkload は、identity の plan の job が workload の plan も実行し、その job の節を body にした木。
func identityJobRunsWorkload(body string) tree {
	n := namesOf(env)
	tr := s1(env)
	tr[".github/workflows/"+n.planWF] = workflowFile(
		wfJob("dev-identity", runStep("make ci-plan-dev-identity RUNNER_MODE=host"), runStep("make ci-plan-dev-workload RUNNER_MODE=host")),
		wfJob("dev-workload", runStep("make ci-plan-dev-workload RUNNER_MODE=host")))
	return tr.section(jobHeader(n.planID), body).section(rootHeader("env/dev"), jobsLine(n.planWL, n.applyWL, n.planID))
}

// twoRunnersTree は、workload を2つの job が違う許可で実行する木（plan は wl・c、apply は wl・d）。
func twoRunnersTree() tree {
	n := namesOf(env)
	return s1(env).section("class.d", "hosts = [\"n.example.com\"]").section(jobHeader(n.applyWL), "classes = [\"wl\", \"d\"]")
}

// unwiredTree は、deploy-gate の workflow に受付の step が無い基準の木。
func unwiredTree() tree {
	tr := s1(env)
	tr[".github/workflows/deploy-gate-dev.yaml"] = gateFile(env, sourceStep)
	return tr
}

func Test_conditionA(t *testing.T) {
	t.Parallel()

	t.Run("候補の audit の job は照らさない", func(t *testing.T) {
		t.Parallel()
		base := factsOf(t, s0(env), env, true)
		cand := factsOf(t, dropC(s0(env).dropM()).section(jobHeader(namesOf(env).planWL), "egress_policy = \"audit\""), env, false)
		reasons, err := conditionA(base, cand, cientry.RootWorkload)
		require.ErrorIs(t, err, errAllowA)
		assert.Equal(t, []string{"terraform-apply-dev.yaml:apply-dev-workload が m.example.com を通しません（条件A: 基準の木がこの root に要る宛先）"}, reasons)
	})

	t.Run("要る宛先をすべての job が通せば理由も誤りも無い", func(t *testing.T) {
		t.Parallel()
		reasons, err := conditionA(factsOf(t, s0(env), env, true), factsOf(t, s1(env), env, false), cientry.RootWorkload)
		require.NoError(t, err)
		assert.Empty(t, reasons)
	})
}

func Test_conditionB(t *testing.T) {
	t.Parallel()

	t.Run("基準でも同じ root を実行する job は、基準のその job の許可とだけ比べる", func(t *testing.T) {
		t.Parallel()
		base := factsOf(t, twoRunnersTree(), env, true)
		cand := factsOf(t, twoRunnersTree(), env, false)
		reasons, err := conditionB(base, cand, cientry.RootWorkload)
		require.NoError(t, err)
		assert.Empty(t, reasons)
	})

	t.Run("候補の audit の job は照らさない", func(t *testing.T) {
		t.Parallel()
		base := factsOf(t, s1(env), env, true)
		cand := factsOf(t, s1(env).workloadJobs(env, "egress_policy = \"audit\""), env, false)
		reasons, err := conditionB(base, cand, cientry.RootWorkload)
		require.NoError(t, err)
		assert.Empty(t, reasons)
	})

	t.Run("減らした job と宛先を名指す", func(t *testing.T) {
		t.Parallel()
		reasons, err := conditionB(factsOf(t, s1(env), env, true), factsOf(t, dropC(s1(env)), env, false), cientry.RootWorkload)
		require.ErrorIs(t, err, errAllowB)
		assert.Len(t, reasons, 2)
		assert.Contains(t, reasons[0], "terraform-plan-dev.yaml:dev-workload が m.example.com を通しません")
	})
}

func Test_isReject(t *testing.T) {
	t.Parallel()

	assert.False(t, isReject(nil))
	assert.True(t, isReject(xerrors.Wrap(errAllowA, "x")))
	assert.True(t, isReject(xerrors.Join(xerrors.Wrap(errAllowB, "x"), xerrors.Wrap(errAuditB, "y"))))
	assert.False(t, isReject(xerrors.Join(xerrors.Wrap(errAllowB, "x"), xerrors.Wrap(errRead, "y"))), "読めない誤りを含めば reject でない")
	assert.False(t, isReject(xerrors.Wrap(xerrors.Join(errAllowA, errStatus), "w")), "包んだ結合も中身で決める")
	assert.False(t, isReject(errJobAbsent))
	assert.False(t, isReject(errUsage))
}
