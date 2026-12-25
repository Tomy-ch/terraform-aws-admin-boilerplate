package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/xerrors"
)

const (
	hoAccount = "111111111111"
	hoKeyARN  = "arn:aws:kms:ap-northeast-1:111111111111:key/0123abcd-0123-4567-89ab-0123456789ab"
	hoBucket  = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an"
	hoParam   = "ssm get-parameter --name /tabp/deployment-identity/service-contract"
)

var hoOld = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func hoRole(r string) string { return "arn:aws:iam::111111111111:role/tabp-dev-ci-service-" + r }

// hoValue は、dev の正しい引き渡しの値。edit で1か所を変える。
func hoValue(t *testing.T, edit func(m map[string]any)) []byte {
	t.Helper()

	m := map[string]any{
		"account_id":             hoAccount,
		"role_arns":              map[string]any{"plan": hoRole("plan"), "backend": hoRole("backend"), "resource": hoRole("resource"), "unlock": hoRole("unlock")},
		"state_bucket":           hoBucket,
		"state_key_arn":          hoKeyARN,
		"contract_version":       "1",
		"oidc_provider_arn":      "arn:aws:iam::111111111111:oidc-provider/token.actions.githubusercontent.com",
		"push_role_boundary_arn": "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-boundary",
		"output_buckets":         map[string]any{"plan": "p", "apply": "a"},
		"image_registry":         map[string]any{"project": "acmesvc", "repository_prefix": "acmesvc-dev/"},
	}
	if edit != nil {
		edit(m)
	}

	b, err := json.Marshal(m)
	require.NoError(t, err)

	return b
}

func hoParsed(t *testing.T) serviceHandoff {
	t.Helper()

	h, err := parseHandoff(hoValue(t, nil), "dev")
	require.NoError(t, err)

	return h
}

// hoLeak は、偽の gh・aws が stderr に載せる印。出力とエラーに残らないことを見る。
const hoLeak = "LEAK-MARKER-arn:aws:iam::111111111111:role/x"

// handoffGH は、environment ごとの secret の更新の時刻を持つ gh。set はその secret の時刻を now へ1秒進める
// （stale が真か、staleOne の "<environment> <名前>" なら進めない）。failSet の "<environment> <名前>" への set と、
// failList の n 番目（1から）の secret list は、stderr に hoLeak と値を載せて落ちる。
type handoffGH struct {
	t        *testing.T
	mu       sync.Mutex
	now      time.Time
	secrets  map[string]map[string]time.Time
	failSet  map[string]bool
	staleOne map[string]bool
	failList map[int]bool
	stale    bool
	lists    int
	calls    []string
	stdins   []string
}

func newHandoffGH(t *testing.T) *handoffGH {
	t.Helper()

	return &handoffGH{t: t, now: testNow, secrets: map[string]map[string]time.Time{}, failSet: map[string]bool{},
		staleOne: map[string]bool{}, failList: map[int]bool{}}
}

func (g *handoffGH) filled(env string, at time.Time) *handoffGH {
	for _, ev := range handoffEnvironments {
		m := map[string]time.Time{"OTHER": at}
		for _, n := range handoffEnvNames(ev) {
			m[n] = at
		}

		g.secrets[handoffEnvironment(env, ev.name)] = m
	}

	return g
}

func (g *handoffGH) fn() ghFunc {
	return func(stdin []byte, args ...string) awsResult {
		g.mu.Lock()
		defer g.mu.Unlock()

		g.calls = append(g.calls, strings.Join(args, " "))
		g.stdins = append(g.stdins, string(stdin))

		switch {
		case len(args) == 8 && args[1] == "list" && args[3] == testRepo && args[6] == "--json":
			return g.list(args[5])
		case len(args) == 7 && args[1] == "set" && args[4] == testRepo:
			return g.set(stdin, args[6], args[2])
		}

		g.t.Errorf("想定していない gh の呼び出し: %v", args)

		return fail(g.t, "unexpected")
	}
}

// list は、environment env の secret の一覧（名前と更新日時）を返す。failList に当たる回は失敗する。g.mu を持って呼ぶ。
func (g *handoffGH) list(env string) awsResult {
	g.lists++
	if g.failList[g.lists] {
		return fail(g.t, "HTTP 500 "+hoLeak)
	}

	var out []map[string]string
	for _, n := range slices.Sorted(maps.Keys(g.secrets[env])) {
		out = append(out, map[string]string{"name": n, "updatedAt": g.secrets[env][n].Format(time.RFC3339)})
	}

	b, err := json.Marshal(out)
	require.NoError(g.t, err)

	if out == nil {
		b = []byte("[]")
	}

	return ok(string(b))
}

// set は、environment env の secret name を置き、stale でなければ更新日時を1秒進める。failSet に当たれば失敗する。g.mu を持って
// 呼ぶ。
func (g *handoffGH) set(stdin []byte, env, name string) awsResult {
	if g.failSet[env+" "+name] {
		return fail(g.t, "HTTP 403 "+hoLeak+" "+string(stdin))
	}

	if g.secrets[env] == nil {
		g.secrets[env] = map[string]time.Time{}
	}

	if !g.stale && !g.staleOne[env+" "+name] {
		g.now = g.now.Add(time.Second)
		g.secrets[env][name] = g.now
	}

	return ok("")
}

func (g *handoffGH) sets() []string {
	var out []string

	for _, c := range g.calls {
		if strings.HasPrefix(c, "secret set ") {
			out = append(out, c)
		}
	}

	return out
}

func hoOptions() options {
	o := bgOptions()
	o.repo = testRepo
	o.env = "dev"
	o.getenv = func(string) string { return "" }

	return o
}

func Test_handoffParameterName(t *testing.T) {
	t.Parallel()

	t.Run("project の deployment-identity の service-contract を名指す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "/tabp/deployment-identity/service-contract", handoffParameterName("tabp"))
	})
}

func Test_handoffEnvironment(t *testing.T) {
	t.Parallel()

	t.Run("env と役割から <env>-service-<役割> を組む", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "stg-service-unlock", handoffEnvironment("stg", "unlock"))
	})
}

func Test_parseHandoff(t *testing.T) {
	t.Parallel()

	t.Run("正しい値を読み、5つの項目を返す", func(t *testing.T) {
		t.Parallel()

		h, err := parseHandoff(hoValue(t, nil), "dev")
		require.NoError(t, err)
		assert.Equal(t, serviceHandoff{
			AccountID:       hoAccount,
			RoleARNs:        map[string]string{"plan": hoRole("plan"), "backend": hoRole("backend"), "resource": hoRole("resource"), "unlock": hoRole("unlock")},
			StateBucket:     hoBucket,
			StateKeyARN:     hoKeyARN,
			ContractVersion: "1",
		}, serviceHandoff{AccountID: h.AccountID, RoleARNs: h.RoleARNs, StateBucket: h.StateBucket, StateKeyARN: h.StateKeyARN, ContractVersion: h.ContractVersion})
	})

	t.Run("引き渡しに使わない4つの項目が無くても読む", func(t *testing.T) {
		t.Parallel()

		_, err := parseHandoff(hoValue(t, func(m map[string]any) {
			delete(m, "oidc_provider_arn")
			delete(m, "push_role_boundary_arn")
			delete(m, "output_buckets")
			delete(m, "image_registry")
		}), "dev")
		require.NoError(t, err)
	})

	roles := func(plan, backend, resource, unlock string) func(m map[string]any) {
		return func(m map[string]any) {
			m["role_arns"] = map[string]any{"plan": plan, "backend": backend, "resource": resource, "unlock": unlock}
		}
	}

	bad := map[string]func(m map[string]any){
		"account_id が11桁":   func(m map[string]any) { m["account_id"] = "11111111111" },
		"account_id が数字でない": func(m map[string]any) { m["account_id"] = "11111111111a" },
		"知らない項目がある":         func(m map[string]any) { m["extra"] = "x" },
		"role_arns に unlock が無い": func(m map[string]any) {
			m["role_arns"] = map[string]any{"plan": hoRole("plan"), "backend": hoRole("backend"), "resource": hoRole("resource")}
		},
		"role_arns に5つ目のキーがある": func(m map[string]any) {
			m["role_arns"] = map[string]any{"plan": hoRole("plan"), "backend": hoRole("backend"), "resource": hoRole("resource"), "unlock": hoRole("unlock"), "push": hoRole("push")}
		},
		"role_arns が3つの役割の形（apply を持つ）": func(m map[string]any) {
			m["role_arns"] = map[string]any{"plan": hoRole("plan"), "apply": hoRole("apply"), "unlock": hoRole("unlock")}
		},
		"role_arns の resource が無く apply がある": func(m map[string]any) {
			m["role_arns"] = map[string]any{"plan": hoRole("plan"), "backend": hoRole("backend"), "apply": hoRole("apply"), "unlock": hoRole("unlock")}
		},
		"role_arns の plan と backend が入れ替わっている":     roles(hoRole("backend"), hoRole("plan"), hoRole("resource"), hoRole("unlock")),
		"role_arns の backend と resource が入れ替わっている": roles(hoRole("plan"), hoRole("resource"), hoRole("backend"), hoRole("unlock")),
		"role_arns の unlock が plan の role":         roles(hoRole("plan"), hoRole("backend"), hoRole("resource"), hoRole("plan")),
		"role_arns の plan がほかの env の role":         roles("arn:aws:iam::111111111111:role/tabp-stg-ci-service-plan", hoRole("backend"), hoRole("resource"), hoRole("unlock")),
		"role_arns の resource がほかのアカウント":           roles(hoRole("plan"), hoRole("backend"), "arn:aws:iam::222222222222:role/tabp-dev-ci-service-resource", hoRole("unlock")),
		"role_arns の partition がそろわない":             roles("arn:aws-cn:iam::111111111111:role/tabp-dev-ci-service-plan", hoRole("backend"), hoRole("resource"), hoRole("unlock")),
		"role_arns の plan が role の ARN でない":        roles("arn:aws:iam::111111111111:user/tabp-dev-ci-service-plan", hoRole("backend"), hoRole("resource"), hoRole("unlock")),
		"state_key_arn が alias": func(m map[string]any) {
			m["state_key_arn"] = "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-svc-dev-tfstate"
		},
		"state_key_arn のアカウントが違う": func(m map[string]any) {
			m["state_key_arn"] = strings.Replace(hoKeyARN, hoAccount, "222222222222", 1)
		},
		"state_key_arn の partition が role と違う": func(m map[string]any) { m["state_key_arn"] = strings.Replace(hoKeyARN, "arn:aws:", "arn:aws-cn:", 1) },
		"state_bucket がほかの env":                func(m map[string]any) { m["state_bucket"] = strings.Replace(hoBucket, "-svc-dev-", "-svc-stg-", 1) },
		"state_bucket が tfplan の Bucket":       func(m map[string]any) { m["state_bucket"] = strings.Replace(hoBucket, "tfstate", "tfplan", 1) },
		"state_bucket の region が鍵と違う": func(m map[string]any) {
			m["state_bucket"] = strings.Replace(hoBucket, "ap-northeast-1", "us-east-1", 1)
		},
		"state_bucket のアカウントが違う": func(m map[string]any) {
			m["state_bucket"] = strings.Replace(hoBucket, hoAccount, "222222222222", 1)
		},
		"state_bucket が workload の名前": func(m map[string]any) { m["state_bucket"] = "tabp-dev-tfstate-111111111111-ap-northeast-1-an" },
		"state_bucket が 64 字": func(m map[string]any) {
			m["state_bucket"] = "tabpxxxxxxxxxxxxx-svc-dev-tfstate-111111111111-ap-northeast-1-an"
		},
		"contract_version が 0":  func(m map[string]any) { m["contract_version"] = "0" },
		"contract_version が v1": func(m map[string]any) { m["contract_version"] = "v1" },
		"contract_version が数値型": func(m map[string]any) { m["contract_version"] = 1 },
	}

	for name, edit := range bad {
		t.Run(name+" なら errHandoff", func(t *testing.T) {
			t.Parallel()

			_, err := parseHandoff(hoValue(t, edit), "dev")
			require.ErrorIs(t, err, errHandoff)
		})
	}

	t.Run("state_bucket が 63 字ちょうどなら読む", func(t *testing.T) {
		t.Parallel()

		b := "tabpxxxxxxxxxxxx-svc-dev-tfstate-111111111111-ap-northeast-1-an"
		require.Len(t, b, 63)

		_, err := parseHandoff(hoValue(t, func(m map[string]any) { m["state_bucket"] = b }), "dev")
		require.NoError(t, err)
	})

	for _, tail := range []string{` {}`, `]`, `}`} {
		t.Run("JSON の後ろに "+tail+" があれば errHandoff", func(t *testing.T) {
			t.Parallel()

			_, err := parseHandoff(append(hoValue(t, nil), []byte(tail)...), "dev")
			require.ErrorIs(t, err, errHandoff)
		})
	}

	t.Run("知らない項目があっても、その名前をエラーに出さない", func(t *testing.T) {
		t.Parallel()

		_, err := parseHandoff(hoValue(t, func(m map[string]any) { m["LEAK_FIELD"] = "x" }), "dev")
		require.ErrorIs(t, err, errHandoff)
		assert.NotContains(t, err.Error(), "LEAK_FIELD")
	})

	t.Run("JSON でなければ errHandoff", func(t *testing.T) {
		t.Parallel()

		_, err := parseHandoff([]byte("not json"), "dev")
		require.ErrorIs(t, err, errHandoff)
	})

	t.Run("空なら errHandoff", func(t *testing.T) {
		t.Parallel()

		_, err := parseHandoff(nil, "dev")
		require.ErrorIs(t, err, errHandoff)
	})

	t.Run("env が英小文字・数字・- の形でなければ errUsage", func(t *testing.T) {
		t.Parallel()

		_, err := parseHandoff(hoValue(t, nil), "Dev")
		require.ErrorIs(t, err, errUsage)
	})

	t.Run("値の env と違う env を渡せば errHandoff", func(t *testing.T) {
		t.Parallel()

		_, err := parseHandoff(hoValue(t, nil), "stg")
		require.ErrorIs(t, err, errHandoff)
	})
}

func Test_handoffEnvNames(t *testing.T) {
	t.Parallel()

	t.Run("apply だけが AWS_RESOURCE_ROLE_ARN を持ち、どれも AWS_ACCOUNT_ID から同じ順に並ぶ", func(t *testing.T) {
		t.Parallel()

		five := []string{"AWS_ACCOUNT_ID", "AWS_ROLE_ARN", "TF_STATE_BUCKET", "TF_STATE_KEY_ARN", "SERVICE_CONTRACT_VERSION"}
		got := map[string][]string{}

		for _, e := range handoffEnvironments {
			got[e.name] = handoffEnvNames(e)
		}

		assert.Equal(t, map[string][]string{
			"plan":   five,
			"apply":  {"AWS_ACCOUNT_ID", "AWS_ROLE_ARN", "AWS_RESOURCE_ROLE_ARN", "TF_STATE_BUCKET", "TF_STATE_KEY_ARN", "SERVICE_CONTRACT_VERSION"},
			"unlock": five,
		}, got)
	})
}

func Test_handoffSecrets(t *testing.T) {
	t.Parallel()

	t.Run("plan と unlock に5つ、apply に backend と resource の role を含む6つを置く", func(t *testing.T) {
		t.Parallel()

		common := func(extra map[string]string) map[string]string {
			m := map[string]string{"AWS_ACCOUNT_ID": hoAccount, "TF_STATE_BUCKET": hoBucket, "TF_STATE_KEY_ARN": hoKeyARN, "SERVICE_CONTRACT_VERSION": "1"}
			maps.Copy(m, extra)

			return m
		}

		assert.Equal(t, map[string]map[string]string{
			"dev-service-plan":   common(map[string]string{"AWS_ROLE_ARN": hoRole("plan")}),
			"dev-service-apply":  common(map[string]string{"AWS_ROLE_ARN": hoRole("backend"), "AWS_RESOURCE_ROLE_ARN": hoRole("resource")}),
			"dev-service-unlock": common(map[string]string{"AWS_ROLE_ARN": hoRole("unlock")}),
		}, handoffSecrets(hoParsed(t), "dev"))
	})
}

func Test_secretsUpdated(t *testing.T) {
	t.Parallel()

	const list = "secret list --repo " + testRepo + " --env dev-service-plan --json name,updatedAt"

	t.Run("管理する名前の時刻だけを返し、ほかの secret は返さない", func(t *testing.T) {
		t.Parallel()

		g := &fakeGH{t: t, responses: map[string]awsResult{list: ok(`[{"name":"AWS_ROLE_ARN","updatedAt":"2026-01-01T00:00:00Z"},{"name":"OTHER","updatedAt":"2026-01-02T00:00:00Z"}]`)}}

		got, err := secretsUpdated(g.fn(), testRepo, "dev-service-plan")
		require.NoError(t, err)
		assert.Equal(t, map[string]time.Time{"AWS_ROLE_ARN": hoOld}, got)
	})

	t.Run("secret が無ければ空を返す", func(t *testing.T) {
		t.Parallel()

		g := &fakeGH{t: t, responses: map[string]awsResult{list: ok(`[]`)}}

		got, err := secretsUpdated(g.fn(), testRepo, "dev-service-plan")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	bad := map[string]string{
		"配列でない":               `{}`,
		"空":                   ``,
		"name の無い secret がある": `[{"updatedAt":"2026-01-01T00:00:00Z"}]`,
		"管理する名前に updatedAt が無い": `[{"name":"TF_STATE_BUCKET"}]`,
		"壊れた JSON": `[{"name":`,
	}

	for name, stdout := range bad {
		t.Run(name+"なら errGHResponse", func(t *testing.T) {
			t.Parallel()

			g := &fakeGH{t: t, responses: map[string]awsResult{list: ok(stdout)}}

			_, err := secretsUpdated(g.fn(), testRepo, "dev-service-plan")
			require.ErrorIs(t, err, errGHResponse)
		})
	}

	t.Run("gh が落ちれば errGHFailed", func(t *testing.T) {
		t.Parallel()

		g := &fakeGH{t: t, responses: map[string]awsResult{list: fail(t, "HTTP 404")}}

		_, err := secretsUpdated(g.fn(), testRepo, "dev-service-plan")
		require.ErrorIs(t, err, errGHFailed)
	})
}

func Test_setServiceHandoff(t *testing.T) {
	t.Parallel()

	run := func(t *testing.T, o options, g *handoffGH, input string) (string, error) {
		t.Helper()

		var out bytes.Buffer

		err := setServiceHandoff(o, newTerminal(strings.NewReader(input), &out, true), g.fn(), hoParsed(t), "dev")

		return out.String(), err
	}

	t.Run("3つの environment に5つずつ（apply は6つ）、値を標準入力で置き、置くたびに更新を読み直す", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)

		out, err := run(t, hoOptions(), g, "tabp\n")
		require.NoError(t, err)

		var wantCalls, wantStdins []string

		envs := []string{"plan", "apply", "unlock"}
		for _, r := range envs {
			wantCalls = append(wantCalls, "secret list --repo "+testRepo+" --env dev-service-"+r+" --json name,updatedAt")
			wantStdins = append(wantStdins, "")
		}

		values := handoffSecrets(hoParsed(t), "dev")
		names := map[string][]string{
			"plan":   {"AWS_ACCOUNT_ID", "AWS_ROLE_ARN", "TF_STATE_BUCKET", "TF_STATE_KEY_ARN", "SERVICE_CONTRACT_VERSION"},
			"apply":  {"AWS_ACCOUNT_ID", "AWS_ROLE_ARN", "AWS_RESOURCE_ROLE_ARN", "TF_STATE_BUCKET", "TF_STATE_KEY_ARN", "SERVICE_CONTRACT_VERSION"},
			"unlock": {"AWS_ACCOUNT_ID", "AWS_ROLE_ARN", "TF_STATE_BUCKET", "TF_STATE_KEY_ARN", "SERVICE_CONTRACT_VERSION"},
		}

		for _, r := range envs {
			e := "dev-service-" + r
			for _, n := range names[r] {
				wantCalls = append(wantCalls, "secret set "+n+" --repo "+testRepo+" --env "+e, "secret list --repo "+testRepo+" --env "+e+" --json name,updatedAt")
				wantStdins = append(wantStdins, values[e][n], "")
			}
		}

		assert.Equal(t, wantCalls, g.calls)
		assert.Equal(t, wantStdins, g.stdins)
		assert.Equal(t, hoOld, g.secrets["dev-service-plan"]["OTHER"])
		assert.Contains(t, out, "確認の基準の時刻: "+testNow.Add(time.Second).Format(time.RFC3339))
		assert.Contains(t, out, "末尾 1111")
		assert.Equal(t, 16, strings.Count(out, "✅"))
		assert.NotContains(t, out, hoKeyARN)
		assert.NotContains(t, out, hoRole("resource"))
		assert.NotContains(t, out, hoRole("plan"))
		assert.NotContains(t, out, hoBucket)
		assert.NotContains(t, out, hoAccount)
	})

	t.Run("environment に secret が1つも無くても置き、在ることで確かめる", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t)

		_, err := run(t, hoOptions(), g, "tabp\n")
		require.NoError(t, err)
		assert.Len(t, g.secrets["dev-service-unlock"], 5)
	})

	t.Run("確認の入力が project と違えば、errNotConfirmed で1つも置かない", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)

		_, err := run(t, hoOptions(), g, "nope\n")
		require.ErrorIs(t, err, errNotConfirmed)
		assert.Empty(t, g.sets())
	})

	t.Run("端末でなければ errNotTerminal で1つも置かない", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t)

		err := setServiceHandoff(hoOptions(), newTerminal(strings.NewReader("tabp\n"), &bytes.Buffer{}, false), g.fn(), hoParsed(t), "dev")
		require.ErrorIs(t, err, errNotTerminal)
		assert.Empty(t, g.sets())
	})

	for _, k := range []string{"GH_REPO", "GH_HOST"} {
		t.Run(k+" が環境に在れば、gh を起動せずに errPrecondition", func(t *testing.T) {
			t.Parallel()

			o := hoOptions()
			o.getenv = func(name string) string {
				if name == k {
					return "x"
				}

				return ""
			}

			g := newHandoffGH(t)

			_, err := run(t, o, g, "tabp\n")
			require.ErrorIs(t, err, errPrecondition)
			assert.Empty(t, g.calls)
		})
	}

	t.Run("-repo が <owner>/<リポジトリ> の形でなければ、gh を起動せずに errUsage", func(t *testing.T) {
		t.Parallel()

		o := hoOptions()
		o.repo = "acme"

		g := newHandoffGH(t)

		_, err := run(t, o, g, "tabp\n")
		require.ErrorIs(t, err, errUsage)
		assert.Empty(t, g.calls)
	})

	for i, e := range []string{"dev-service-plan", "dev-service-apply", "dev-service-unlock"} {
		t.Run("書き込みの前の "+e+" の読み取りが落ちれば、1つも置かず gh の出力を出さない", func(t *testing.T) {
			t.Parallel()

			g := newHandoffGH(t)
			g.failList[i+1] = true

			out, err := run(t, hoOptions(), g, "tabp\n")
			require.ErrorIs(t, err, errGHFailed)
			assert.Contains(t, err.Error(), "gh secret list --env "+e)
			assert.NotContains(t, err.Error(), "LEAK-MARKER")
			assert.NotContains(t, out, "LEAK-MARKER")
			assert.Empty(t, g.sets())
		})
	}

	t.Run("書いた後の読み直しが落ちれば、その1件を失敗に数えて残りを置き、gh の出力を出さない", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)
		// 書き込みの前の3回の後の、最初の set の読み直しを落とす（reread は読み取りの失敗でやり直さない）。
		g.failList[4] = true

		out, err := run(t, hoOptions(), g, "tabp\n")
		require.ErrorIs(t, err, errHandoffWrite)
		assert.Contains(t, err.Error(), "1 件（dev-service-plan AWS_ACCOUNT_ID）")
		assert.NotContains(t, err.Error(), "LEAK-MARKER")
		assert.NotContains(t, out, "LEAK-MARKER")
		assert.Len(t, g.sets(), 16)
		assert.Equal(t, 15, strings.Count(out, "✅"))
	})

	t.Run("項目ごとに前の時刻が違っても、その項目の前の時刻と比べ、進まなかった1件だけを失敗にする", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)
		for i, n := range handoffEnvNames(handoffEnvironments[2]) {
			g.secrets["dev-service-unlock"][n] = hoOld.Add(time.Duration(i) * time.Hour)
		}
		g.staleOne["dev-service-unlock TF_STATE_BUCKET"] = true

		out, err := run(t, hoOptions(), g, "tabp\n")
		require.ErrorIs(t, err, errHandoffWrite)
		assert.Contains(t, err.Error(), "1 件（dev-service-unlock TF_STATE_BUCKET）")
		assert.Equal(t, 15, strings.Count(out, "✅"))
	})

	t.Run("set が出した基準の時刻を check に渡せば成功し、1件でも置けなければ基準の時刻を出さない", func(t *testing.T) {
		t.Parallel()

		baseline := func(out string) time.Time {
			t.Helper()

			_, rest, found := strings.Cut(out, "確認の基準の時刻: ")
			require.True(t, found)

			at, err := time.Parse(time.RFC3339, strings.Fields(strings.SplitN(rest, "（", 2)[0])[0])
			require.NoError(t, err)

			return at
		}

		g := newHandoffGH(t).filled("dev", hoOld)

		out, err := run(t, hoOptions(), g, "tabp\n")
		require.NoError(t, err)
		require.NoError(t, checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", baseline(out)))

		// 置けなかった項目の前の時刻が、最初に置けた項目の更新と同じ秒でも、基準の時刻を出さない。
		g2 := newHandoffGH(t).filled("dev", hoOld)
		g2.secrets["dev-service-unlock"]["SERVICE_CONTRACT_VERSION"] = testNow.Add(time.Second)
		g2.failSet["dev-service-unlock SERVICE_CONTRACT_VERSION"] = true

		out2, err := run(t, hoOptions(), g2, "tabp\n")
		require.ErrorIs(t, err, errHandoffWrite)
		assert.NotContains(t, out2, "確認の基準の時刻")
	})

	t.Run("1つの set が落ちても残りを置き、errHandoffWrite で名前と成否だけを出して gh の出力を出さない", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)
		g.failSet["dev-service-apply AWS_RESOURCE_ROLE_ARN"] = true

		out, err := run(t, hoOptions(), g, "tabp\n")
		require.ErrorIs(t, err, errHandoffWrite)
		assert.Contains(t, err.Error(), "1 件（dev-service-apply AWS_RESOURCE_ROLE_ARN）")
		assert.NotContains(t, err.Error(), "LEAK-MARKER")
		assert.NotContains(t, err.Error(), hoRole("resource"))
		assert.Contains(t, out, "❌ dev-service-apply の AWS_RESOURCE_ROLE_ARN を置けませんでした")
		assert.NotContains(t, out, "LEAK-MARKER")
		assert.NotContains(t, out, hoRole("resource"))
		assert.Len(t, g.sets(), 16)
		assert.Equal(t, 15, strings.Count(out, "✅"))
		assert.Equal(t, hoOld, g.secrets["dev-service-apply"]["AWS_RESOURCE_ROLE_ARN"])
	})

	t.Run("置いた後に更新の時刻が進まなければ、errHandoffWrite", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)
		g.stale = true

		out, err := run(t, hoOptions(), g, "tabp\n")
		require.ErrorIs(t, err, errHandoffWrite)
		assert.Contains(t, err.Error(), "16 件")
		assert.Contains(t, out, "❌ dev-service-plan の AWS_ACCOUNT_ID を置いた後に、更新の時刻を確かめられませんでした")
		assert.Zero(t, strings.Count(out, "✅"))
		assert.NotContains(t, out, "確認の基準の時刻")
	})
}

func Test_checkServiceHandoff(t *testing.T) {
	t.Parallel()

	since := testNow.Add(-time.Hour)

	t.Run("3つの environment に管理する secret（apply は6つ）がそろい since 以後に更新されていれば成功し、ほかの secret は問わない", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", testNow)
		g.secrets["dev-service-plan"]["OTHER"] = hoOld

		var out bytes.Buffer

		require.NoError(t, checkServiceHandoff(hoOptions(), &out, g.fn(), "dev", since))
		assert.Equal(t, 16, strings.Count(out.String(), " 在る（更新 "))
		assert.Contains(t, out.String(), "値の一致は確かめていません")
		assert.Empty(t, g.sets())
	})

	t.Run("1つの environment に1つが無ければ、その名前を挙げて errHandoffMissing", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", testNow)
		delete(g.secrets["dev-service-unlock"], "TF_STATE_KEY_ARN")

		err := checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", since)
		require.ErrorIs(t, err, errHandoffMissing)
		assert.Contains(t, err.Error(), "dev-service-unlock TF_STATE_KEY_ARN が無い")
		assert.Equal(t, 1, strings.Count(err.Error(), "が無い"))
	})

	t.Run("apply に AWS_RESOURCE_ROLE_ARN が無ければ、その1件を挙げて errHandoffMissing", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", since)
		delete(g.secrets["dev-service-apply"], "AWS_RESOURCE_ROLE_ARN")

		err := checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", since)
		require.ErrorIs(t, err, errHandoffMissing)
		assert.Equal(t, "dev-service-apply AWS_RESOURCE_ROLE_ARN が無い: "+errHandoffMissing.Error(), err.Error())
	})

	t.Run("environment に secret が1つも無ければ、16 件を挙げて errHandoffMissing", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t)

		err := checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", since)
		require.ErrorIs(t, err, errHandoffMissing)
		assert.Equal(t, 16, strings.Count(err.Error(), "が無い"))
	})

	t.Run("since と同じ時刻の更新は、以後の更新として成功する", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", since)

		require.NoError(t, checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", since))
	})

	t.Run("since の1秒前の更新が1つあれば、その名前を挙げて errHandoffMissing", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", since)
		g.secrets["dev-service-apply"]["AWS_ROLE_ARN"] = since.Add(-time.Second)

		err := checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", since)
		require.ErrorIs(t, err, errHandoffMissing)
		assert.Contains(t, err.Error(), "dev-service-apply AWS_ROLE_ARN の更新が "+since.Format(time.RFC3339)+" より前のまま")
		assert.Equal(t, 1, strings.Count(err.Error(), "より前のまま"))
	})

	for i, e := range []string{"dev-service-plan", "dev-service-apply", "dev-service-unlock"} {
		t.Run(e+" の読み取りが落ちれば errGHFailed で、gh の出力を出さない", func(t *testing.T) {
			t.Parallel()

			g := newHandoffGH(t).filled("dev", testNow)
			g.failList[i+1] = true

			err := checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", since)
			require.ErrorIs(t, err, errGHFailed)
			assert.Contains(t, err.Error(), "gh secret list --env "+e)
			assert.NotContains(t, err.Error(), "LEAK-MARKER")
		})
	}

	for _, k := range []string{"GH_REPO", "GH_HOST"} {
		t.Run(k+" が環境に在れば、gh を起動せずに errPrecondition", func(t *testing.T) {
			t.Parallel()

			o := hoOptions()
			o.getenv = func(name string) string {
				if name == k {
					return "x"
				}

				return ""
			}

			g := newHandoffGH(t)

			require.ErrorIs(t, checkServiceHandoff(o, &bytes.Buffer{}, g.fn(), "dev", since), errPrecondition)
			assert.Empty(t, g.calls)
		})
	}

	t.Run("-repo の形が違えば、gh を起動せずに errUsage", func(t *testing.T) {
		t.Parallel()

		o := hoOptions()
		o.repo = "acme"

		g := newHandoffGH(t)

		require.ErrorIs(t, checkServiceHandoff(o, &bytes.Buffer{}, g.fn(), "dev", since), errUsage)
		assert.Empty(t, g.calls)
	})

	t.Run("env の形が違えば、gh を起動せずに errUsage", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t)

		require.ErrorIs(t, checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev service", since), errUsage)
		assert.Empty(t, g.calls)
	})
}

// hoWorld は、資格情報が dev のアカウントで、払い出しの契約の parameter が param の世界。
func hoWorld(t *testing.T, param awsResult) *fakeAWS {
	t.Helper()

	return newFakeAWS(t, map[string]awsResult{"sts get-caller-identity": ok(callerUser), hoParam: param})
}

func hoParamResult(t *testing.T, typ string, value []byte) awsResult {
	t.Helper()

	b, err := json.Marshal(map[string]any{"Parameter": map[string]any{"Name": "/tabp/deployment-identity/service-contract", "Type": typ, "Value": string(value)}})
	require.NoError(t, err)

	return ok(string(b))
}

func Test_setServiceHandoffEntry(t *testing.T) {
	t.Parallel()

	run := func(t *testing.T, f *fakeAWS, g *handoffGH) error {
		t.Helper()

		o := hoOptions()
		o.gh = g.fn()

		return setServiceHandoffEntry(o, &client{aws: f.fn(), region: testRegion}, newTerminal(strings.NewReader("tabp\n"), &bytes.Buffer{}, true))
	}

	t.Run("端末でなければ errNotTerminal で、gh で1つも置かない", func(t *testing.T) {
		t.Parallel()

		f := hoWorld(t, hoParamResult(t, "String", hoValue(t, nil)))
		g := newHandoffGH(t)
		o := hoOptions()
		o.gh = g.fn()
		err := setServiceHandoffEntry(o, &client{aws: f.fn(), region: testRegion}, newTerminal(strings.NewReader("tabp\n"), &bytes.Buffer{}, false))
		require.ErrorIs(t, err, errNotTerminal)
		assert.Empty(t, g.sets())
	})

	t.Run("資格情報のアカウントの parameter を読み、3つの environment に置く", func(t *testing.T) {
		t.Parallel()

		f := hoWorld(t, hoParamResult(t, "String", hoValue(t, nil)))
		g := newHandoffGH(t)

		require.NoError(t, run(t, f, g))
		assert.Contains(t, f.joined(), hoParam)
		assert.Len(t, g.sets(), 16)
	})

	t.Run("parameter の account_id が資格情報のアカウントと違えば、gh を起動せずに errHandoff", func(t *testing.T) {
		t.Parallel()

		other := hoValue(t, func(m map[string]any) {
			m["account_id"] = "222222222222"
			m["role_arns"] = map[string]any{}
			for _, r := range handoffRoles {
				m["role_arns"].(map[string]any)[r] = strings.Replace(hoRole(r), hoAccount, "222222222222", 1)
			}
			m["state_key_arn"] = strings.Replace(hoKeyARN, hoAccount, "222222222222", 1)
			m["state_bucket"] = strings.Replace(hoBucket, hoAccount, "222222222222", 1)
		})

		f := hoWorld(t, hoParamResult(t, "String", other))
		g := newHandoffGH(t)

		require.ErrorIs(t, run(t, f, g), errHandoff)
		assert.Empty(t, g.calls)
	})

	t.Run("parameter が String でなければ、gh を起動せずに errHandoff", func(t *testing.T) {
		t.Parallel()

		f := hoWorld(t, hoParamResult(t, "SecureString", hoValue(t, nil)))
		g := newHandoffGH(t)

		require.ErrorIs(t, run(t, f, g), errHandoff)
		assert.Empty(t, g.calls)
	})

	t.Run("parameter の値が壊れていれば、gh を起動せずに errHandoff", func(t *testing.T) {
		t.Parallel()

		f := hoWorld(t, hoParamResult(t, "String", []byte("{")))
		g := newHandoffGH(t)

		require.ErrorIs(t, run(t, f, g), errHandoff)
		assert.Empty(t, g.calls)
	})

	t.Run("parameter を読めなければ、gh を起動せずに errAWSFailed で、aws の診断の文を出さない", func(t *testing.T) {
		t.Parallel()

		f := hoWorld(t, fail(t, "An error occurred (AccessDenied) when calling the GetParameter operation: "+hoLeak))
		g := newHandoffGH(t)

		err := run(t, f, g)
		require.ErrorIs(t, err, errAWSFailed)
		assert.NotContains(t, err.Error(), "LEAK-MARKER")
		assert.Contains(t, f.joined(), hoParam)
		assert.Empty(t, g.calls)
	})

	t.Run("資格情報を読めなければ、parameter も gh も起動せずに errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"sts get-caller-identity": fail(t, "An error occurred (ExpiredToken) when calling the GetCallerIdentity operation: "+hoLeak)})
		g := newHandoffGH(t)

		err := run(t, f, g)
		require.ErrorIs(t, err, errAWSFailed)
		assert.NotContains(t, err.Error(), "LEAK-MARKER")
		assert.NotContains(t, f.joined(), hoParam)
		assert.Empty(t, g.calls)
	})

	t.Run("資格情報のアカウント ID が12桁でなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"sts get-caller-identity": ok(`{"Account":"x"}`)})
		g := newHandoffGH(t)

		require.ErrorIs(t, run(t, f, g), errAWSResponse)
		assert.Empty(t, g.calls)
		assert.NotContains(t, f.joined(), hoParam)
	})
}

func Test_checkServiceHandoffEntry(t *testing.T) {
	t.Parallel()

	t.Run("-since を RFC 3339 で読み、それより前の更新を挙げる", func(t *testing.T) {
		t.Parallel()

		o := hoOptions()
		o.since = testNow.Format(time.RFC3339)
		g := newHandoffGH(t).filled("dev", testNow.Add(-time.Second))
		o.gh = g.fn()

		err := checkServiceHandoffEntry(o, &bytes.Buffer{})
		require.ErrorIs(t, err, errHandoffMissing)
		assert.Equal(t, 16, strings.Count(err.Error(), "より前のまま"))
	})

	t.Run("-since の時刻以後の更新なら成功する", func(t *testing.T) {
		t.Parallel()

		o := hoOptions()
		o.since = testNow.Format(time.RFC3339)
		g := newHandoffGH(t).filled("dev", testNow)
		o.gh = g.fn()

		require.NoError(t, checkServiceHandoffEntry(o, &bytes.Buffer{}))
	})

	for name, since := range map[string]string{"空": "", "RFC 3339 でない": "2026-12-13"} {
		t.Run("-since が"+name+"なら、gh を起動せずに errUsage", func(t *testing.T) {
			t.Parallel()

			o := hoOptions()
			o.since = since
			g := newHandoffGH(t)
			o.gh = g.fn()

			require.ErrorIs(t, checkServiceHandoffEntry(o, &bytes.Buffer{}), errUsage)
			assert.Empty(t, g.calls)
		})
	}
}

func Test_handoffTarget(t *testing.T) {
	t.Parallel()

	t.Run("-repo が <owner>/<リポジトリ> で GH_REPO・GH_HOST が無ければ通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, handoffTarget(hoOptions()))
	})

	t.Run("-repo が空なら errUsage", func(t *testing.T) {
		t.Parallel()

		o := hoOptions()
		o.repo = ""

		require.ErrorIs(t, handoffTarget(o), errUsage)
	})

	for _, k := range []string{"GH_REPO", "GH_HOST"} {
		t.Run(k+" が在れば errPrecondition", func(t *testing.T) {
			t.Parallel()

			o := hoOptions()
			o.getenv = func(name string) string {
				if name == k {
					return "x"
				}

				return ""
			}

			require.ErrorIs(t, handoffTarget(o), errPrecondition)
		})
	}
}

func Test_quietGH(t *testing.T) {
	t.Parallel()

	for name, sentinel := range map[string]error{"gh の失敗": errGHFailed, "gh の起動の失敗": errGHStart} {
		t.Run(name+"は、センチネルと操作の名前だけにして子の出力を落とす", func(t *testing.T) {
			t.Parallel()

			err := quietGH("gh secret list --env e", xerrors.Wrap(sentinel, "gh secret list: "+hoLeak))
			require.ErrorIs(t, err, sentinel)
			assert.Contains(t, err.Error(), "gh secret list --env e")
			assert.NotContains(t, err.Error(), "LEAK-MARKER")
		})
	}

	t.Run("ほかのエラーはそのまま返す", func(t *testing.T) {
		t.Parallel()

		err := quietGH("op", errNotAllowed)
		assert.Equal(t, errNotAllowed, err)
	})
}

func Test_quietHandoffAWS(t *testing.T) {
	t.Parallel()

	for name, sentinel := range map[string]error{"読めない応答": errAWSResponse, "起動の失敗": errAWSStart} {
		t.Run(name+"は、センチネルと操作の名前だけにして字面を落とす", func(t *testing.T) {
			t.Parallel()

			err := quietHandoffAWS("ssm get-parameter", xerrors.Wrap(sentinel, hoLeak))
			require.ErrorIs(t, err, sentinel)
			assert.Contains(t, err.Error(), "aws ssm get-parameter")
			assert.NotContains(t, err.Error(), "LEAK-MARKER")
		})
	}

	t.Run("aws の失敗は、code と操作の名前だけにする", func(t *testing.T) {
		t.Parallel()

		err := quietHandoffAWS("ssm get-parameter", xerrors.Wrap(errAWSFailed, "An error occurred (AccessDenied) when calling the GetParameter operation: "+hoLeak))
		require.ErrorIs(t, err, errAWSFailed)
		assert.NotContains(t, err.Error(), "LEAK-MARKER")
	})

	t.Run("ほかのエラーはそのまま返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, errHandoff, quietHandoffAWS("op", errHandoff))
	})
}

func Test_serviceHandoffEntryDiagnostics(t *testing.T) {
	t.Parallel()

	args := []string{"service-handoff-set", "-project", testProject, "-region", testRegion, "-env", "dev", "-repo", testRepo}

	t.Run("run から起動して前提の確認の STS が落ちても、aws の診断の文を出さない", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"sts get-caller-identity": fail(t, "An error occurred (ExpiredToken) when calling the GetCallerIdentity operation: "+hoLeak)})
		g := newHandoffGH(t)
		d := testDeps(f, "tabp\n", nil)
		d.gh = g.fn()

		var out bytes.Buffer

		err := run(args, &out, d)
		require.ErrorIs(t, err, errAWSFailed)
		assert.NotContains(t, err.Error(), "LEAK-MARKER")
		assert.NotContains(t, out.String(), "LEAK-MARKER")
		assert.Empty(t, g.calls)
	})

	t.Run("parameter の応答が JSON として壊れていれば errAWSResponse で、応答の字面を出さない", func(t *testing.T) {
		t.Parallel()

		f := hoWorld(t, ok(`{"Parameter":{"Value":LEAK-MARKER}}`))
		g := newHandoffGH(t)
		d := testDeps(f, "tabp\n", nil)
		d.gh = g.fn()

		err := run(args, &bytes.Buffer{}, d)
		require.ErrorIs(t, err, errAWSResponse)
		assert.Equal(t, xerrors.Wrap(errAWSResponse, "aws ssm get-parameter").Error(), err.Error())
		assert.Empty(t, g.calls)
	})
}
