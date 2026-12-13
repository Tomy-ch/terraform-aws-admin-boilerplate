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
		"role_arns":              map[string]any{"plan": hoRole("plan"), "apply": hoRole("apply"), "unlock": hoRole("unlock")},
		"state_bucket":           hoBucket,
		"state_key_arn":          hoKeyARN,
		"contract_version":       "1",
		"oidc_provider_arn":      "arn:aws:iam::111111111111:oidc-provider/token.actions.githubusercontent.com",
		"push_role_boundary_arn": "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-boundary",
		"output_buckets":         map[string]any{"plan": "p", "apply": "a"},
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

// handoffGH は、environment ごとの secret の更新の時刻を持つ gh。set はその secret の時刻を now へ進める
// （stale が真なら進めない）。failSet の "<environment> <名前>" への set は、stderr に秘密に見える文字列を載せて落ちる。
type handoffGH struct {
	t       *testing.T
	mu      sync.Mutex
	now     time.Time
	secrets map[string]map[string]time.Time
	failSet map[string]bool
	stale   bool
	listErr bool
	calls   []string
	stdins  []string
}

func newHandoffGH(t *testing.T) *handoffGH {
	t.Helper()

	return &handoffGH{t: t, now: testNow, secrets: map[string]map[string]time.Time{}, failSet: map[string]bool{}}
}

// filled は、env の3つの environment に、管理する5つと OTHER を at の時刻で置く。
func (g *handoffGH) filled(env string, at time.Time) *handoffGH {
	for _, r := range handoffRoles {
		m := map[string]time.Time{"OTHER": at}
		for _, n := range handoffNames {
			m[n] = at
		}

		g.secrets[handoffEnvironment(env, r)] = m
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
			if g.listErr {
				return fail(g.t, "HTTP 500")
			}

			var out []map[string]string
			for _, n := range slices.Sorted(maps.Keys(g.secrets[args[5]])) {
				out = append(out, map[string]string{"name": n, "updatedAt": g.secrets[args[5]][n].Format(time.RFC3339)})
			}

			b, err := json.Marshal(out)
			require.NoError(g.t, err)

			if out == nil {
				b = []byte("[]")
			}

			return ok(string(b))
		case len(args) == 7 && args[1] == "set" && args[4] == testRepo:
			env, name := args[6], args[2]
			if g.failSet[env+" "+name] {
				return fail(g.t, "HTTP 403: secret value "+string(stdin))
			}

			if g.secrets[env] == nil {
				g.secrets[env] = map[string]time.Time{}
			}

			if !g.stale {
				g.now = g.now.Add(time.Second)
				g.secrets[env][name] = g.now
			}

			return ok("")
		}

		g.t.Errorf("想定していない gh の呼び出し: %v", args)

		return fail(g.t, "unexpected")
	}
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
			RoleARNs:        map[string]string{"plan": hoRole("plan"), "apply": hoRole("apply"), "unlock": hoRole("unlock")},
			StateBucket:     hoBucket,
			StateKeyARN:     hoKeyARN,
			ContractVersion: "1",
		}, serviceHandoff{AccountID: h.AccountID, RoleARNs: h.RoleARNs, StateBucket: h.StateBucket, StateKeyARN: h.StateKeyARN, ContractVersion: h.ContractVersion})
	})

	t.Run("引き渡しに使わない3つの項目が無くても読む", func(t *testing.T) {
		t.Parallel()

		_, err := parseHandoff(hoValue(t, func(m map[string]any) {
			delete(m, "oidc_provider_arn")
			delete(m, "push_role_boundary_arn")
			delete(m, "output_buckets")
		}), "dev")
		require.NoError(t, err)
	})

	roles := func(plan, apply, unlock string) func(m map[string]any) {
		return func(m map[string]any) {
			m["role_arns"] = map[string]any{"plan": plan, "apply": apply, "unlock": unlock}
		}
	}

	bad := map[string]func(m map[string]any){
		"account_id が11桁":   func(m map[string]any) { m["account_id"] = "11111111111" },
		"account_id が数字でない": func(m map[string]any) { m["account_id"] = "11111111111a" },
		"知らない項目がある":         func(m map[string]any) { m["extra"] = "x" },
		"role_arns に unlock が無い": func(m map[string]any) {
			m["role_arns"] = map[string]any{"plan": hoRole("plan"), "apply": hoRole("apply")}
		},
		"role_arns に4つ目のキーがある": func(m map[string]any) {
			m["role_arns"] = map[string]any{"plan": hoRole("plan"), "apply": hoRole("apply"), "unlock": hoRole("unlock"), "push": hoRole("push")}
		},
		"role_arns の plan と apply が入れ替わっている": roles(hoRole("apply"), hoRole("plan"), hoRole("unlock")),
		"role_arns の unlock が plan の role":   roles(hoRole("plan"), hoRole("apply"), hoRole("plan")),
		"role_arns の plan がほかの env の role":   roles("arn:aws:iam::111111111111:role/tabp-stg-ci-service-plan", hoRole("apply"), hoRole("unlock")),
		"role_arns の plan がほかのアカウント":         roles("arn:aws:iam::222222222222:role/tabp-dev-ci-service-plan", hoRole("apply"), hoRole("unlock")),
		"role_arns の partition がそろわない":       roles("arn:aws-cn:iam::111111111111:role/tabp-dev-ci-service-plan", hoRole("apply"), hoRole("unlock")),
		"role_arns の plan が role の ARN でない":  roles("arn:aws:iam::111111111111:user/tabp-dev-ci-service-plan", hoRole("apply"), hoRole("unlock")),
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

	t.Run("JSON の後ろに余分な値があれば errHandoff", func(t *testing.T) {
		t.Parallel()

		_, err := parseHandoff(append(hoValue(t, nil), []byte(` {}`)...), "dev")
		require.ErrorIs(t, err, errHandoff)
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

func Test_handoffSecrets(t *testing.T) {
	t.Parallel()

	t.Run("3つの environment に5つずつ置き、AWS_ROLE_ARN だけが役割の role になる", func(t *testing.T) {
		t.Parallel()

		got := handoffSecrets(hoParsed(t), "dev")
		want := map[string]map[string]string{}

		for _, r := range handoffRoles {
			want["dev-service-"+r] = map[string]string{
				"AWS_ACCOUNT_ID": hoAccount, "AWS_ROLE_ARN": hoRole(r), "TF_STATE_BUCKET": hoBucket,
				"TF_STATE_KEY_ARN": hoKeyARN, "SERVICE_CONTRACT_VERSION": "1",
			}
		}

		assert.Equal(t, want, got)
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

	t.Run("3つの environment に5つずつ、値を標準入力で置き、置くたびに更新を読み直す", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)

		out, err := run(t, hoOptions(), g, "tabp\n")
		require.NoError(t, err)

		var wantCalls, wantStdins []string

		for _, r := range handoffRoles {
			wantCalls = append(wantCalls, "secret list --repo "+testRepo+" --env dev-service-"+r+" --json name,updatedAt")
			wantStdins = append(wantStdins, "")
		}

		values := handoffSecrets(hoParsed(t), "dev")

		for _, r := range handoffRoles {
			e := "dev-service-" + r
			for _, n := range handoffNames {
				wantCalls = append(wantCalls, "secret set "+n+" --repo "+testRepo+" --env "+e, "secret list --repo "+testRepo+" --env "+e+" --json name,updatedAt")
				wantStdins = append(wantStdins, values[e][n], "")
			}
		}

		assert.Equal(t, wantCalls, g.calls)
		assert.Equal(t, wantStdins, g.stdins)
		assert.Equal(t, hoOld, g.secrets["dev-service-plan"]["OTHER"])
		assert.Contains(t, out, "書き込みの前の時刻: "+testNow.Format(time.RFC3339))
		assert.Contains(t, out, "末尾 1111")
		assert.Equal(t, 15, strings.Count(out, "✅"))
		assert.NotContains(t, out, hoKeyARN)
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

	t.Run("書き込みの前の読み取りが落ちれば、1つも置かない", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t)
		g.listErr = true

		_, err := run(t, hoOptions(), g, "tabp\n")
		require.ErrorIs(t, err, errGHFailed)
		assert.Empty(t, g.sets())
	})

	t.Run("1つの set が落ちても残りを置き、errHandoffWrite で名前と成否だけを出して gh の出力を出さない", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)
		g.failSet["dev-service-apply AWS_ROLE_ARN"] = true

		out, err := run(t, hoOptions(), g, "tabp\n")
		require.ErrorIs(t, err, errHandoffWrite)
		assert.Contains(t, err.Error(), "1 件（dev-service-apply AWS_ROLE_ARN）")
		assert.NotContains(t, err.Error(), "HTTP 403")
		assert.NotContains(t, err.Error(), hoRole("apply"))
		assert.Contains(t, out, "❌ dev-service-apply の AWS_ROLE_ARN を置けませんでした")
		assert.NotContains(t, out, "HTTP 403")
		assert.NotContains(t, out, hoRole("apply"))
		assert.Len(t, g.sets(), 15)
		assert.Equal(t, 14, strings.Count(out, "✅"))
		assert.Equal(t, hoOld, g.secrets["dev-service-apply"]["AWS_ROLE_ARN"])
	})

	t.Run("置いた後に更新の時刻が進まなければ、errHandoffWrite", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)
		g.stale = true

		out, err := run(t, hoOptions(), g, "tabp\n")
		require.ErrorIs(t, err, errHandoffWrite)
		assert.Contains(t, err.Error(), "15 件")
		assert.Contains(t, out, "❌ dev-service-plan の AWS_ACCOUNT_ID を置いた後に、更新の時刻を確かめられませんでした")
		assert.Zero(t, strings.Count(out, "✅"))
	})
}

func Test_checkServiceHandoff(t *testing.T) {
	t.Parallel()

	since := testNow.Add(-time.Hour)

	t.Run("3つの environment に5つがそろえば成功し、ほかの secret は問わない", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", testNow)

		var out bytes.Buffer

		require.NoError(t, checkServiceHandoff(hoOptions(), &out, g.fn(), "dev", &since))
		assert.Equal(t, 15, strings.Count(out.String(), " 在る（更新 "))
		assert.Contains(t, out.String(), "値の一致は確かめていません")
		assert.Empty(t, g.sets())
	})

	t.Run("since を渡さなければ、古い更新でも成功する", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", hoOld)

		require.NoError(t, checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", nil))
	})

	t.Run("1つの environment に1つが無ければ、その名前を挙げて errHandoffMissing", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", testNow)
		delete(g.secrets["dev-service-unlock"], "TF_STATE_KEY_ARN")

		err := checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", nil)
		require.ErrorIs(t, err, errHandoffMissing)
		assert.Contains(t, err.Error(), "dev-service-unlock TF_STATE_KEY_ARN が無い")
	})

	t.Run("environment に secret が1つも無ければ、15 件を挙げて errHandoffMissing", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t)

		err := checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", nil)
		require.ErrorIs(t, err, errHandoffMissing)
		assert.Equal(t, 15, strings.Count(err.Error(), "が無い"))
	})

	t.Run("since と同じ時刻の更新は、後に更新されたと扱わず errHandoffMissing", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", since)

		err := checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", &since)
		require.ErrorIs(t, err, errHandoffMissing)
		assert.Contains(t, err.Error(), "dev-service-plan AWS_ACCOUNT_ID が "+since.Format(time.RFC3339)+" より後に更新されていない")
	})

	t.Run("since の1秒後の更新なら成功する", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t).filled("dev", since.Add(time.Second))

		require.NoError(t, checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", &since))
	})

	t.Run("読み取りが落ちれば errGHFailed", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t)
		g.listErr = true

		err := checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev", nil)
		require.ErrorIs(t, err, errGHFailed)
	})

	t.Run("-repo の形が違えば、gh を起動せずに errUsage", func(t *testing.T) {
		t.Parallel()

		o := hoOptions()
		o.repo = "acme"

		g := newHandoffGH(t)

		require.ErrorIs(t, checkServiceHandoff(o, &bytes.Buffer{}, g.fn(), "dev", nil), errUsage)
		assert.Empty(t, g.calls)
	})

	t.Run("env の形が違えば、gh を起動せずに errUsage", func(t *testing.T) {
		t.Parallel()

		g := newHandoffGH(t)

		require.ErrorIs(t, checkServiceHandoff(hoOptions(), &bytes.Buffer{}, g.fn(), "dev service", nil), errUsage)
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

	t.Run("資格情報のアカウントの parameter を読み、3つの environment に置く", func(t *testing.T) {
		t.Parallel()

		f := hoWorld(t, hoParamResult(t, "String", hoValue(t, nil)))
		g := newHandoffGH(t)

		require.NoError(t, run(t, f, g))
		assert.Contains(t, f.joined(), hoParam)
		assert.Len(t, g.sets(), 15)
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

	t.Run("parameter を読めなければ、gh を起動せずに止まる", func(t *testing.T) {
		t.Parallel()

		f := hoWorld(t, fail(t, "An error occurred (ParameterNotFound)"))
		g := newHandoffGH(t)

		require.Error(t, run(t, f, g))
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

	t.Run("-since を RFC 3339 で読み、その時刻より後の更新を求める", func(t *testing.T) {
		t.Parallel()

		o := hoOptions()
		o.since = testNow.Format(time.RFC3339)
		g := newHandoffGH(t).filled("dev", testNow)
		o.gh = g.fn()

		err := checkServiceHandoffEntry(o, &bytes.Buffer{})
		require.ErrorIs(t, err, errHandoffMissing)
		assert.Contains(t, err.Error(), "より後に更新されていない")
	})

	t.Run("-since が空なら更新の時刻を見ない", func(t *testing.T) {
		t.Parallel()

		o := hoOptions()
		g := newHandoffGH(t).filled("dev", hoOld)
		o.gh = g.fn()

		require.NoError(t, checkServiceHandoffEntry(o, &bytes.Buffer{}))
	})

	t.Run("-since が RFC 3339 でなければ、gh を起動せずに errUsage", func(t *testing.T) {
		t.Parallel()

		o := hoOptions()
		o.since = "2026-12-13"
		g := newHandoffGH(t)
		o.gh = g.fn()

		require.ErrorIs(t, checkServiceHandoffEntry(o, &bytes.Buffer{}), errUsage)
		assert.Empty(t, g.calls)
	})
}
