package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	idPSPrefix   = "module.organization_baseline.module.access[0].aws_ssoadmin_permission_set.this"
	idInstance   = "arn:aws:sso:::instance/ssoins-0123456789abcdef"
	idPSARN      = "arn:aws:sso:::permissionSet/ssoins-0123456789abcdef/ps-0123456789abcdef"
	idMember     = "1111" + "1111" + "1111"
	idKeyARN     = "arn:aws:kms:ap-northeast-1:" + idMember + ":key/0123abcd-0123-4abc-8def-0123456789ab"
	idStateKey   = "module.state_backend_dev.module.kms.aws_kms_key.this"
	idAccounts   = "module.organization_baseline.module.organization.aws_organizations_account.this"
	idOwnerTag   = `{"Tags":[{"Key":"owner","Value":"deployment-identity"},{"Key":"extra","Value":"x"}]}`
	idDescribePS = `{"PermissionSet":{"PermissionSetArn":"` + idPSARN + `","Name":"tabp-read-only"}}`
)

func idPS(key string) string { return fmt.Sprintf(permissionSetFormat, idPSPrefix, key) }

// idShow は、組織のメンバー dev のアカウント（ID は idMember）を足した state。
func idShow(t *testing.T, values map[string]map[string]any, tainted ...string) string {
	t.Helper()
	all := map[string]map[string]any{fmt.Sprintf(permissionSetFormat, idAccounts, "dev"): {"id": idMember}}
	for k, v := range values {
		all[k] = v
	}
	return bpaShow(t, all, tainted...)
}

// idDecl は、回復の対象の宣言。instances が true なら、立ち上げの中のメンバー dev を admin-identity に持つ。
func idDecl(t *testing.T, instances bool) string {
	t.Helper()
	sb := map[string]any{
		"module":    "module.state_backend.",
		"state_key": "module.state_backend.module.kms.aws_kms_key.this",
		"instances": map[string]any{"state-backend": []any{
			map[string]any{"name": "security", "state_backend": "module.state_backend_security."},
		}},
	}
	if instances {
		sb["instances"].(map[string]any)[identityRecoveryRoot] = []any{map[string]any{"name": "dev", "env": "dev", "state_backend": "module.state_backend_dev."}}
	}
	raw, err := json.Marshal(map[string]any{"policy_plan": map[string]any{
		"identity_recovery": map[string]any{"permission_set": idPSPrefix, "permission_set_keys": []string{"read_only", "billing"}, "member_account": idAccounts},
		"state_backend":     sb,
	}})
	require.NoError(t, err)
	return string(raw)
}

func idPSValues(arn string) map[string]any {
	return map[string]any{"arn": arn, "instance_arn": idInstance, "tags_all": map[string]any{"owner": "deployment-identity"}}
}

func idKeyValues(arn string) map[string]any { return map[string]any{"arn": arn, "key_id": "x"} }

func idDescribeKey(arn, acct, state string, extra string) string {
	return `{"KeyMetadata":{"Arn":"` + arn + `","AWSAccountId":"` + acct + `","KeyState":"` + state +
		`","KeyManager":"CUSTOMER","MultiRegion":false` + extra + `}}`
}

// idTainted は、permission set の read_only とメンバー dev の state の鍵が taint され、billing は taint されていない state。
func idTainted(t *testing.T) string {
	t.Helper()
	return idShow(t, map[string]map[string]any{
		idPS("read_only"): idPSValues(idPSARN),
		idPS("billing"):   idPSValues("arn:aws:sso:::permissionSet/ssoins-0123456789abcdef/ps-fedcba9876543210"),
		idStateKey:        idKeyValues(idKeyARN),
	}, idPS("read_only"), idStateKey)
}

func idUntainted(t *testing.T) string {
	t.Helper()
	return idShow(t, map[string]map[string]any{idPS("read_only"): idPSValues(idPSARN), idStateKey: idKeyValues(idKeyARN)})
}

// newIdentityFlow は、管理アカウントの identity root の taint を外す入口の偽の道具。既定では、targets と import の
// 確かめ直しの show が idTainted、show の段の show が idUntainted、AWS 側は2件とも同じ実体で作成を終えている。
func newIdentityFlow(t *testing.T, knobs map[string]string) (*flow, string) {
	t.Helper()
	f := memberFlow(t, "admin", "identity")
	k := map[string]string{
		stepBPAShow + ".1.out":        idTainted(t),
		stepBPAShow + ".2.out":        idTainted(t),
		stepBPAShow + ".3.out":        idUntainted(t),
		stepPermissionSet + ".out":    idDescribePS,
		stepPermissionSetTag + ".out": idOwnerTag,
		stepKMSDescribeKey + ".out":   idDescribeKey(idKeyARN, idMember, "Enabled", ""),
	}
	for name, v := range knobs {
		k[name] = v
	}
	for name, v := range k {
		require.NoError(t, os.WriteFile(filepath.Join(f.k, name), []byte(v), 0o600))
	}
	return f, fileWith(t, idDecl(t, true))
}

// identitySteps は、ci.mk の CI_REIMPORT を管理アカウントの identity root で同じ順に起動し、最初の失敗を返す。
func (f *flow) identitySteps(decl string) error {
	steps := [][]string{
		{"ci-prepare", "-mode", ciModeReimport, "-project", "tabp", "-env", "admin", "-root", "identity",
			"-profile", "tabp-admin-ci-apply-identity", "-base", f.base, "-header", f.header, "-state", f.state},
		{"ci-init", "-state", f.state},
		{"ci-reimport-targets", "-state", f.state, "-decl", decl},
		{"ci-reimport-check", "-state", f.state},
		{"ci-reimport-import", "-state", f.state, "-decl", decl},
		{"ci-reimport-show", "-state", f.state},
	}
	for _, s := range steps {
		if err := f.step(s[0], s[1:]...); err != nil {
			return err
		}
	}
	return nil
}

func (f *flow) knob(name string) string {
	raw, err := os.ReadFile(filepath.Join(f.k, name))
	if err != nil {
		return ""
	}
	return string(raw)
}

func Test_identityDeclared(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("permission set の key と、admin-identity の instance の state の鍵を宣言とする", func(t *testing.T) {
			t.Parallel()
			got, err := identityDeclared([]byte(idDecl(t, true)))
			require.NoError(t, err)
			assert.Equal(t, map[string]declaredTarget{
				idPS("read_only"): {kind: identityKindPermissionSet, label: "permission set read_only"},
				idPS("billing"):   {kind: identityKindPermissionSet, label: "permission set billing"},
				idStateKey:        {identityKindKey, "dev の state の鍵", idAccounts + `["dev"]`},
			}, got)
		})

		t.Run("立ち上げの中のメンバーが無ければ、鍵は宣言に入らない。state-backend の検査の例は読まない", func(t *testing.T) {
			t.Parallel()
			got, err := identityDeclared([]byte(idDecl(t, false)))
			require.NoError(t, err)
			assert.Len(t, got, 2)
			assert.NotContains(t, got, "module.state_backend_security.module.kms.aws_kms_key.this")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		mutate := func(t *testing.T, f func(pp map[string]any)) []byte {
			t.Helper()
			var d map[string]any
			require.NoError(t, json.Unmarshal([]byte(idDecl(t, true)), &d))
			f(d["policy_plan"].(map[string]any))
			raw, err := json.Marshal(d)
			require.NoError(t, err)
			return raw
		}
		ir := func(pp map[string]any) map[string]any { return pp["identity_recovery"].(map[string]any) }
		sb := func(pp map[string]any) map[string]any { return pp["state_backend"].(map[string]any) }
		for name, f := range map[string]func(pp map[string]any){
			"identity_recovery が無い":       func(pp map[string]any) { delete(pp, "identity_recovery") },
			"state_backend が無い":           func(pp map[string]any) { delete(pp, "state_backend") },
			"permission set の address が空": func(pp map[string]any) { ir(pp)["permission_set"] = "" },
			"permission set の key が0件":    func(pp map[string]any) { ir(pp)["permission_set_keys"] = []string{} },
			"key の形が不正":                   func(pp map[string]any) { ir(pp)["permission_set_keys"] = []string{`x"]`} },
			"メンバーのアカウントの address が空":      func(pp map[string]any) { ir(pp)["member_account"] = "" },
			"instances が無い":               func(pp map[string]any) { delete(sb(pp), "instances") },
			"instances が空の object":        func(pp map[string]any) { sb(pp)["instances"] = map[string]any{} },
			"admin-identity が null":       func(pp map[string]any) { sb(pp)["instances"].(map[string]any)[identityRecoveryRoot] = nil },
			"admin-identity が空の配列":        func(pp map[string]any) { sb(pp)["instances"].(map[string]any)[identityRecoveryRoot] = []any{} },
			"instance の env が空": func(pp map[string]any) {
				sb(pp)["instances"] = map[string]any{identityRecoveryRoot: []any{map[string]any{"name": "dev", "env": "", "state_backend": "module.state_backend_dev."}}}
			},
			"state_key が module の下に無い":    func(pp map[string]any) { sb(pp)["state_key"] = "module.other.aws_kms_key.this" },
			"module が module 名の途中で切れている":  func(pp map[string]any) { sb(pp)["module"] = "module.state_backend.module.k" },
			"module が区切りの . で終わらない":       func(pp map[string]any) { sb(pp)["module"] = "module.state_backend" },
			"module が無い":                  func(pp map[string]any) { delete(sb(pp), "module") },
			"state_key が aws_kms_key でない": func(pp map[string]any) { sb(pp)["state_key"] = "module.state_backend.module.kms.aws_kms_alias.this" },
			"instance の接頭辞の形が不正": func(pp map[string]any) {
				sb(pp)["instances"] = map[string]any{identityRecoveryRoot: []any{map[string]any{"name": "dev", "state_backend": "module.x."}}}
			},
			"instance の名前が空": func(pp map[string]any) {
				sb(pp)["instances"] = map[string]any{identityRecoveryRoot: []any{map[string]any{"name": "", "state_backend": "module.state_backend_dev."}}}
			},
		} {
			t.Run(name+"なら errIdentityDecl", func(t *testing.T) {
				t.Parallel()
				_, err := identityDeclared(mutate(t, f))
				require.ErrorIs(t, err, errIdentityDecl)
			})
		}

		t.Run("JSON でなければ errIdentityDecl", func(t *testing.T) {
			t.Parallel()
			_, err := identityDeclared([]byte("not json"))
			require.ErrorIs(t, err, errIdentityDecl)
		})
	})

	t.Run("リポジトリの宣言の permission set の address と key が、管理アカウントの identity root と access module の宣言と一致する", func(t *testing.T) {
		t.Parallel()
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "conftest", "plan", "decl.json"))
		require.NoError(t, err)
		got, err := identityDeclared(raw)
		require.NoError(t, err)
		var d identityDecl
		require.NoError(t, json.Unmarshal(raw, &d))
		assert.Equal(t, idPSPrefix, d.PolicyPlan.IdentityRecovery.PermissionSet)

		read := func(parts ...string) string {
			b, err := os.ReadFile(filepath.Join(append([]string{"..", "..", ".."}, parts...)...))
			require.NoError(t, err)
			return string(b)
		}
		assert.Regexp(t, `(?m)^module "organization_baseline" \{\n\s+source\s+= "\.\./\.\./\.\./usecases/organization-baseline"`, read("env", "admin", "identity", "main.tf"))
		assert.Regexp(t, `(?m)^module "access" \{\n\s+source\s+= "\./internal/access"\n\s+count\s+=`, read("usecases", "organization-baseline", "main.tf"))
		access := read("usecases", "organization-baseline", "internal", "access", "main.tf")
		assert.Regexp(t, `(?m)^resource "aws_ssoadmin_permission_set" "this" \{\n\s+provider\s+= aws\.permission_set_owner\n\s+for_each\s+= local\.permission_sets\n`, access)
		block := regexp.MustCompile(`(?s)\n  permission_sets = \{\n(.*?)\n  \}\n`).FindStringSubmatch(access)
		require.NotNil(t, block)
		var keys []string
		for _, m := range regexp.MustCompile(`(?m)^\s+([a-z_]+)\s+= \{`).FindAllStringSubmatch(block[1], -1) {
			keys = append(keys, m[1])
		}
		require.NotEmpty(t, keys)
		assert.ElementsMatch(t, keys, d.PolicyPlan.IdentityRecovery.PermissionSetKeys)
		for _, k := range keys {
			assert.Contains(t, got, idPS(k))
		}
		assert.Equal(t, idAccounts, d.PolicyPlan.IdentityRecovery.MemberAccount)
		assert.Regexp(t, `(?m)^module "organization" \{\n\s+source\s+= "\./internal/organization"\n`, read("usecases", "organization-baseline", "main.tf"))
		assert.Regexp(t, `(?m)^resource "aws_organizations_account" "this" \{\n\s+for_each\s+= local\.member_accounts\n`, read("usecases", "organization-baseline", "internal", "organization", "accounts.tf"))
	})
}

func Test_identityTargets(t *testing.T) {
	t.Parallel()

	declared, err := identityDeclared([]byte(idDecl(t, true)))
	require.NoError(t, err)
	values := func(t *testing.T, raw string) map[string]bpaShown {
		t.Helper()
		v, err := bpaShowValues([]byte(raw))
		require.NoError(t, err)
		return v
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言の address の taint だけを、address の順に、state の識別子とともに返す", func(t *testing.T) {
			t.Parallel()
			got, err := identityTargets(values(t, idTainted(t)), declared)
			require.NoError(t, err)
			require.Len(t, got, 2)
			assert.Equal(t, identityTarget{Address: idPS("read_only"), Kind: identityKindPermissionSet, Label: "permission set read_only",
				ID: idPSARN, Instance: idInstance, Tags: map[string]string{"owner": "deployment-identity"}}, got[0])
			assert.Equal(t, identityTarget{Address: idStateKey, Kind: identityKindKey, Label: "dev の state の鍵", ID: idKeyARN, Account: idMember}, got[1])
		})

		t.Run("taint が無ければ0件", func(t *testing.T) {
			t.Parallel()
			got, err := identityTargets(values(t, idUntainted(t)), declared)
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言の外の taint が1つでもあれば、address を出さずに件数で止める", func(t *testing.T) {
			t.Parallel()
			raw := idShow(t, map[string]map[string]any{
				idPS("read_only"):                    idPSValues(idPSARN),
				`module.secret_mark.aws_y.this["k"]`: {"id": "x"},
				idPS("support"):                      idPSValues(idPSARN),
			}, idPS("read_only"), `module.secret_mark.aws_y.this["k"]`, idPS("support"))
			_, err := identityTargets(values(t, raw), declared)
			require.ErrorIs(t, err, errIdentityOutside)
			assert.Contains(t, err.Error(), "2 件")
			assert.NotContains(t, err.Error(), "secret_mark")
		})

		for name, v := range map[string]map[string]any{
			"permission set の arn が無い":   {"instance_arn": idInstance, "tags_all": map[string]any{"owner": "x"}},
			"instance_arn が別の instance":  {"arn": idPSARN, "instance_arn": "arn:aws:sso:::instance/ssoins-ffffffffffffffff", "tags_all": map[string]any{"owner": "x"}},
			"tags_all が空":                {"arn": idPSARN, "instance_arn": idInstance, "tags_all": map[string]any{}},
			"tags_all の値が文字列でない":         {"arn": idPSARN, "instance_arn": idInstance, "tags_all": map[string]any{"owner": 1}},
			"arn が permission set の形でない": {"arn": "arn:aws:sso:::permissionSet/x", "instance_arn": idInstance, "tags_all": map[string]any{"owner": "x"}},
		} {
			t.Run(name+"なら errIdentityState", func(t *testing.T) {
				t.Parallel()
				raw := idShow(t, map[string]map[string]any{idPS("read_only"): v}, idPS("read_only"))
				_, err := identityTargets(values(t, raw), declared)
				require.ErrorIs(t, err, errIdentityState)
			})
		}

		t.Run("state に env のアカウントが無ければ errIdentityState", func(t *testing.T) {
			t.Parallel()
			raw := bpaShow(t, map[string]map[string]any{idStateKey: idKeyValues(idKeyARN)}, idStateKey)
			_, err := identityTargets(values(t, raw), declared)
			require.ErrorIs(t, err, errIdentityState)
		})

		t.Run("鍵の ARN が別のアカウントの鍵なら、宣言の env のアカウントと違うとして errIdentityState", func(t *testing.T) {
			t.Parallel()
			other := strings.Replace(idKeyARN, idMember, "2222"+"2222"+"2222", 1)
			raw := idShow(t, map[string]map[string]any{idStateKey: idKeyValues(other)}, idStateKey)
			_, err := identityTargets(values(t, raw), declared)
			require.ErrorIs(t, err, errIdentityState)
			assert.Contains(t, err.Error(), "宣言の env のアカウントと違います")
		})

		for name, arn := range map[string]string{
			"鍵の arn が無い":     "",
			"複数 region の鍵":   "arn:aws:kms:ap-northeast-1:" + idMember + ":key/mrk-0123456789abcdef0123456789abcdef",
			"鍵の arn が alias": "arn:aws:kms:ap-northeast-1:" + idMember + ":alias/x",
		} {
			t.Run(name+"なら errIdentityState", func(t *testing.T) {
				t.Parallel()
				raw := idShow(t, map[string]map[string]any{idStateKey: idKeyValues(arn)}, idStateKey)
				_, err := identityTargets(values(t, raw), declared)
				require.ErrorIs(t, err, errIdentityState)
			})
		}
	})
}

func Test_permissionSetReady(t *testing.T) {
	t.Parallel()

	target := identityTarget{Label: "permission set read_only", ID: idPSARN, Tags: map[string]string{"owner": "deployment-identity"}}

	t.Run("state の tag の値が空なら、AWS にそのキーが空の値で在るときだけ通す", func(t *testing.T) {
		t.Parallel()
		empty := identityTarget{Label: "x", ID: idPSARN, Tags: map[string]string{"owner": ""}}
		require.NoError(t, permissionSetReady([]byte(idDescribePS), []byte(`{"Tags":[{"Key":"owner","Value":""}]}`), empty))
		require.ErrorIs(t, permissionSetReady([]byte(idDescribePS), []byte(`{"Tags":[]}`), empty), errIdentityMismatch)
		for _, partial := range []string{`{"Tags":[{"Key":"owner"}]}`, `{"Tags":[{"Key":"owner","Value":null}]}`, `{"Tags":[{"Key":"owner","Value":""},{"Key":"extra","Value":null}]}`} {
			require.ErrorIs(t, permissionSetReady([]byte(idDescribePS), []byte(partial), empty), errIdentityAWS, partial)
		}
	})

	t.Run("同じ ARN で読め、state の tag をすべて同じ値で持てば通す（AWS 側の余分な tag は見ない）", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, permissionSetReady([]byte(idDescribePS), []byte(idOwnerTag), target))
	})

	for name, c := range map[string]struct {
		describe, tags string
		want           error
	}{
		"別の permission set":   {strings.Replace(idDescribePS, "ps-0123456789abcdef", "ps-ffffffffffffffff", 1), idOwnerTag, errIdentityMismatch},
		"所有の tag が無い":         {idDescribePS, `{"Tags":[{"Key":"extra","Value":"x"}]}`, errIdentityMismatch},
		"所有の tag の値が違う":       {idDescribePS, `{"Tags":[{"Key":"owner","Value":"other"}]}`, errIdentityMismatch},
		"tag が0件":             {idDescribePS, `{"Tags":[]}`, errIdentityMismatch},
		"describe が JSON でない": {"x", idOwnerTag, errIdentityAWS},
		"PermissionSet が無い":   {`{}`, idOwnerTag, errIdentityAWS},
		"tag の応答が JSON でない":   {idDescribePS, "x", errIdentityAWS},
		"Tags が無い":            {idDescribePS, `{}`, errIdentityAWS},
	} {
		t.Run(name+"なら止める", func(t *testing.T) {
			t.Parallel()
			err := permissionSetReady([]byte(c.describe), []byte(c.tags), target)
			require.ErrorIs(t, err, c.want)
			assert.NotContains(t, err.Error(), "deployment-identity")
		})
	}
}

func Test_keyReady(t *testing.T) {
	t.Parallel()

	target := identityTarget{Label: "dev の state の鍵", ID: idKeyARN}

	t.Run("同じ ARN とアカウントの、有効で削除の予約の無い単一 region の顧客管理の鍵なら通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, keyReady([]byte(idDescribeKey(idKeyARN, idMember, "Enabled", "")), target, idMember))
	})

	for name, c := range map[string]struct {
		raw   string
		want  error
		field string
	}{
		"別の鍵":                {idDescribeKey(strings.Replace(idKeyARN, "0123abcd", "ffffffff", 1), idMember, "Enabled", ""), errIdentityMismatch, "ARN"},
		"別のアカウント":            {idDescribeKey(idKeyARN, account, "Enabled", ""), errIdentityMismatch, "ARN"},
		"削除の予約":              {idDescribeKey(idKeyARN, idMember, "PendingDeletion", `,"DeletionDate":"2027-01-01T00:00:00Z"`), errIdentityMismatch, "状態"},
		"無効":                 {idDescribeKey(idKeyARN, idMember, "Disabled", ""), errIdentityMismatch, "状態"},
		"作成の途中":              {idDescribeKey(idKeyARN, idMember, "Creating", ""), errIdentityMismatch, "状態"},
		"有効だが削除の日付がある":       {idDescribeKey(idKeyARN, idMember, "Enabled", `,"DeletionDate":"2027-01-01T00:00:00Z"`), errIdentityMismatch, "状態"},
		"AWS 管理の鍵":           {strings.Replace(idDescribeKey(idKeyARN, idMember, "Enabled", ""), "CUSTOMER", "AWS", 1), errIdentityMismatch, "種類"},
		"複数 region の鍵":       {strings.Replace(idDescribeKey(idKeyARN, idMember, "Enabled", ""), `"MultiRegion":false`, `"MultiRegion":true`, 1), errIdentityMismatch, "種類"},
		"JSON でない":           {"x", errIdentityAWS, ""},
		"MultiRegion が欠ける":   {strings.Replace(idDescribeKey(idKeyARN, idMember, "Enabled", ""), `,"MultiRegion":false`, "", 1), errIdentityAWS, ""},
		"MultiRegion が null": {strings.Replace(idDescribeKey(idKeyARN, idMember, "Enabled", ""), `"MultiRegion":false`, `"MultiRegion":null`, 1), errIdentityAWS, ""},
		"KeyMetadata が無い":    {`{}`, errIdentityAWS, ""},
	} {
		t.Run(name+"なら止める", func(t *testing.T) {
			t.Parallel()
			err := keyReady([]byte(c.raw), target, idMember)
			require.ErrorIs(t, err, c.want)
			assert.Contains(t, err.Error(), c.field)
			assert.NotContains(t, err.Error(), idMember)
		})
	}
}

func Test_memberConfig(t *testing.T) {
	t.Parallel()

	t.Run("元の profile の資格情報で、メンバーの OrganizationAccountAccessRole を引き受ける profile を組む", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "[profile "+memberProfile+"]\nrole_arn = arn:aws:iam::"+idMember+":role/OrganizationAccountAccessRole\n"+
			"source_profile = tabp-admin-ci-apply-identity\nregion = ap-northeast-1\n",
			memberConfig("tabp-admin-ci-apply-identity", "aws", idMember, "ap-northeast-1"))
	})
}

func Test_identitySameTargets(t *testing.T) {
	t.Parallel()

	a := []identityTarget{{Address: "x", Kind: identityKindKey, ID: "1"}}

	t.Run("address・種類・識別子が同じなら同じ", func(t *testing.T) {
		t.Parallel()
		assert.True(t, identitySameTargets(a, []identityTarget{{Address: "x", Kind: identityKindKey, ID: "1", Label: "別の名前"}}))
		assert.True(t, identitySameTargets(nil, nil))
	})

	for name, b := range map[string][]identityTarget{
		"識別子が違う":       {{Address: "x", Kind: identityKindKey, ID: "2"}},
		"address が違う":  {{Address: "y", Kind: identityKindKey, ID: "1"}},
		"instance が違う": {{Address: "x", Kind: identityKindKey, ID: "1", Instance: "i"}},
		"件数が違う":        {},
		"アカウントが違う":     {{Address: "x", Kind: identityKindKey, ID: "1", Account: "a"}},
		"tag が違う":      {{Address: "x", Kind: identityKindKey, ID: "1", Tags: map[string]string{"k": "v"}}},
	} {
		t.Run(name+"なら違う", func(t *testing.T) {
			t.Parallel()
			assert.False(t, identitySameTargets(a, b))
		})
	}
}

func Test_identityRootGuard(t *testing.T) {
	t.Parallel()

	t.Run("管理アカウントの identity root と workload root は通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, identityRootGuard("admin-identity"))
		require.NoError(t, identityRootGuard("dev-workload"))
	})

	t.Run("メンバーの identity root は errIdentityRoot", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, identityRootGuard("dev-identity"), errIdentityRoot)
	})
}

func Test_identityReadTargets(t *testing.T) {
	t.Parallel()

	t.Run("-decl が無ければ errUsage で、state を読まない", func(t *testing.T) {
		t.Parallel()
		f, _ := newIdentityFlow(t, nil)
		require.NoError(t, f.step("ci-prepare", "-mode", ciModeReimport, "-project", "tabp", "-env", "admin", "-root", "identity",
			"-profile", "tabp-admin-ci-apply-identity", "-base", f.base, "-header", f.header, "-state", f.state))
		_, err := identityReadTargets(f.d, f.ciState(), "")
		require.ErrorIs(t, err, errUsage)
		assert.Empty(t, f.callsOf(stepBPAShow))
	})

	t.Run("宣言を読めなければ errIdentityDecl で、state を読まない", func(t *testing.T) {
		t.Parallel()
		f, _ := newIdentityFlow(t, nil)
		require.NoError(t, f.step("ci-prepare", "-mode", ciModeReimport, "-project", "tabp", "-env", "admin", "-root", "identity",
			"-profile", "tabp-admin-ci-apply-identity", "-base", f.base, "-header", f.header, "-state", f.state))
		_, err := identityReadTargets(f.d, f.ciState(), filepath.Join(t.TempDir(), "none.json"))
		require.ErrorIs(t, err, errIdentityDecl)
		assert.Empty(t, f.callsOf(stepBPAShow))
	})
}

func Test_identityRecoveryFlow(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言の taint を AWS で確かめてから1件ずつ untaint し、外れたことを確かめる", func(t *testing.T) {
			t.Parallel()
			f, decl := newIdentityFlow(t, nil)
			require.NoError(t, f.identitySteps(decl))
			assert.Equal(t, "-no-color '"+idPS("read_only")+"'\n-no-color '"+idStateKey+"'\n", f.knob("untaint.log"))
			assert.Equal(t, `{"InstanceArn":"`+idInstance+`","PermissionSetArn":"`+idPSARN+`"}`+"\n"+
				`{"InstanceArn":"`+idInstance+`","ResourceArn":"`+idPSARN+`"}`+"\n"+
				`{"KeyId":"`+idKeyARN+`"}`+"\n", f.knob("identity.log"))
			assert.Equal(t, memberConfig("tabp-admin-ci-apply-identity", "aws", idMember, "ap-northeast-1"), f.knob("config.log"))
			for _, c := range f.callsOf(stepPermissionSet) {
				assert.Contains(t, c, "profile=tabp-admin-ci-apply-identity region=ap-northeast-1")
			}
			calls := f.callsOf(stepKMSDescribeKey)
			require.Len(t, calls, 1)
			assert.Contains(t, calls[0], "profile="+memberProfile+" region=ap-northeast-1")
			out := f.stdout.String()
			for _, want := range []string{"permission set read_only: taint されています", "dev の state の鍵: 同じ実体が在り、作成を終えています",
				"permission set read_only: taint を外しました", "dev の state の鍵: taint は無く、確かめた実体を指しています"} {
				assert.Contains(t, out, want)
			}
			public := out + f.d.stderr.(*bytes.Buffer).String()
			assertNoSecrets(t, public, "deployment-identity", "ssoins-", idMember, "0123abcd")
			for _, c := range f.callsOf(stepPermissionSetTag) {
				assert.Contains(t, c, "profile=tabp-admin-ci-apply-identity region=ap-northeast-1")
			}
			assert.Empty(t, f.callsOf(stepBPADescribe))
		})

		t.Run("宣言の taint が無ければ、AWS を読まず、state を変えない", func(t *testing.T) {
			t.Parallel()
			f, decl := newIdentityFlow(t, map[string]string{stepBPAShow + ".1.out": idUntainted(t)})
			require.NoError(t, f.identitySteps(decl))
			assert.Empty(t, f.callsOf(stepPermissionSet))
			assert.Empty(t, f.callsOf(stepKMSDescribeKey))
			assert.Empty(t, f.knob("untaint.log"))
			assert.Len(t, f.callsOf(stepBPAShow), 1)
		})
	})

	t.Run("workload root の取り込み直しは -decl を渡しても VPC BPA の段のまま", func(t *testing.T) {
		t.Parallel()
		f := newReimportFlow(t, nil)
		require.NoError(t, f.reimportPrepare())
		require.NoError(t, f.step("ci-reimport-targets", "-state", f.state, "-decl", fileWith(t, idDecl(t, true))))
		s := f.ciState()
		assert.Equal(t, []string{"us-east-1", "us-west-2"}, s.BPARegions)
		assert.Empty(t, s.IdentityTargets)
		assert.True(t, slices.Contains(s.Done, stageReimportTargets))
	})
}

func Test_identityRecoveryFlow_failure(t *testing.T) {
	t.Parallel()

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言の外の taint があれば、AWS を読まず state を変えずに止める", func(t *testing.T) {
			t.Parallel()
			raw := idShow(t, map[string]map[string]any{idPS("read_only"): idPSValues(idPSARN), "module.x.aws_y.this": {"id": "x"}},
				idPS("read_only"), "module.x.aws_y.this")
			f, decl := newIdentityFlow(t, map[string]string{stepBPAShow + ".1.out": raw})
			require.ErrorIs(t, f.identitySteps(decl), errIdentityOutside)
			assert.Empty(t, f.callsOf(stepPermissionSet))
			assert.Empty(t, f.knob("untaint.log"))
		})

		t.Run("宣言に output_key が残っていても、旧の出力の鍵の taint は宣言の外として止め、state の鍵も変えない", func(t *testing.T) {
			t.Parallel()
			var d map[string]any
			require.NoError(t, json.Unmarshal([]byte(idDecl(t, true)), &d))
			d["policy_plan"].(map[string]any)["state_backend"].(map[string]any)["output_key"] = "module.state_backend.module.output_kms.aws_kms_key.this"
			raw, err := json.Marshal(d)
			require.NoError(t, err)
			oldOutputKey := "module.state_backend_dev.module.output_kms.aws_kms_key.this"
			state := idShow(t, map[string]map[string]any{
				idStateKey:   idKeyValues(idKeyARN),
				oldOutputKey: idKeyValues("arn:aws:kms:ap-northeast-1:" + idMember + ":key/ffffffff-0123-4abc-8def-0123456789ab"),
			}, idStateKey, oldOutputKey)
			f, _ := newIdentityFlow(t, map[string]string{stepBPAShow + ".1.out": state})
			require.ErrorIs(t, f.identitySteps(fileWith(t, string(raw))), errIdentityOutside)
			assert.Empty(t, f.callsOf(stepKMSDescribeKey))
			assert.Empty(t, f.knob("untaint.log"))
		})

		t.Run("立ち上げの中のメンバーの宣言が無ければ、そのメンバーの鍵の taint は宣言の外として止める", func(t *testing.T) {
			t.Parallel()
			f, _ := newIdentityFlow(t, nil)
			require.ErrorIs(t, f.identitySteps(fileWith(t, idDecl(t, false))), errIdentityOutside)
			assert.Empty(t, f.knob("untaint.log"))
		})

		for name, c := range map[string]struct {
			knobs map[string]string
			want  error
		}{
			"permission set の tag が揃っていない": {map[string]string{stepPermissionSetTag + ".out": `{"Tags":[]}`}, errIdentityMismatch},
			"鍵が削除の予約の中":                    {map[string]string{stepKMSDescribeKey + ".out": idDescribeKey(idKeyARN, idMember, "PendingDeletion", "")}, errIdentityMismatch},
			"鍵を読めない":                       {map[string]string{stepKMSDescribeKey + ".rc": "254", stepKMSDescribeKey + ".stderr": "raw-aws-error\n"}, errIdentityAWS},
			"permission set を読めない":         {map[string]string{stepPermissionSet + ".rc": "254"}, errIdentityAWS},
		} {
			t.Run(name+"なら、確かめの段で止まり、untaint しない", func(t *testing.T) {
				t.Parallel()
				f, decl := newIdentityFlow(t, c.knobs)
				require.ErrorIs(t, f.identitySteps(decl), c.want)
				require.ErrorIs(t, f.errs["ci-reimport-check"], c.want)
				assert.Empty(t, f.knob("untaint.log"))
				assert.NotContains(t, f.d.stderr.(*bytes.Buffer).String(), "raw-aws-error")
				require.ErrorIs(t, f.step("ci-reimport-import", "-state", f.state, "-decl", decl), errReimportNotReady)
				assert.Empty(t, f.knob("untaint.log"))
			})
		}

		t.Run("管理アカウント自身の鍵は、引き受けずに止める", func(t *testing.T) {
			t.Parallel()
			own := strings.Replace(idKeyARN, idMember, account, 1)
			// 組織の dev のアカウントも管理アカウントに揃え、targets の段を通してから check の段の拒否に当てる。
			raw := bpaShow(t, map[string]map[string]any{
				fmt.Sprintf(permissionSetFormat, idAccounts, "dev"): {"id": account},
				idStateKey: idKeyValues(own),
			}, idStateKey)
			f, decl := newIdentityFlow(t, map[string]string{stepBPAShow + ".1.out": raw})
			require.ErrorIs(t, f.identitySteps(decl), errIdentityState)
			require.NoError(t, f.errs["ci-reimport-targets"])
			require.ErrorIs(t, f.errs["ci-reimport-check"], errIdentityState)
			assert.Empty(t, f.callsOf(stepKMSDescribeKey))
			assert.Empty(t, f.knob("untaint.log"))
		})

		t.Run("確かめた後に taint が変われば、untaint せずに止める", func(t *testing.T) {
			t.Parallel()
			moved := idShow(t, map[string]map[string]any{idPS("read_only"): idPSValues(idPSARN), idStateKey: idKeyValues(idKeyARN)}, idStateKey)
			f, decl := newIdentityFlow(t, map[string]string{stepBPAShow + ".2.out": moved})
			require.ErrorIs(t, f.identitySteps(decl), errBPAMoved)
			assert.Empty(t, f.knob("untaint.log"))
		})

		t.Run("確かめた後に state の実体が入れ替われば、untaint せずに止める", func(t *testing.T) {
			t.Parallel()
			swapped := idShow(t, map[string]map[string]any{
				idPS("read_only"): idPSValues(idPSARN),
				idStateKey:        idKeyValues(strings.Replace(idKeyARN, "0123abcd", "ffffffff", 1)),
			}, idPS("read_only"), idStateKey)
			f, decl := newIdentityFlow(t, map[string]string{stepBPAShow + ".2.out": swapped})
			require.ErrorIs(t, f.identitySteps(decl), errBPAMoved)
			assert.Empty(t, f.knob("untaint.log"))
		})

		for name, c := range map[string]struct {
			knobs map[string]string
			stage string
			want  error
		}{
			"targets の段で state を読めない":          {map[string]string{stepBPAShow + ".1.rc": "1"}, "ci-reimport-targets", errBPATerraform},
			"targets の段で state を JSON として読めない": {map[string]string{stepBPAShow + ".1.out": "not json"}, "ci-reimport-targets", errBPAShow},
			"import の段で state を読み直せない":         {map[string]string{stepBPAShow + ".2.rc": "1"}, "ci-reimport-import", errBPATerraform},
			"import の段で読み直した state が JSON でない": {map[string]string{stepBPAShow + ".2.out": "not json"}, "ci-reimport-import", errBPAShow},
			"show の段で state を読めない":             {map[string]string{stepBPAShow + ".3.rc": "1"}, "ci-reimport-show", errBPATerraform},
			"show の段で state が JSON でない":        {map[string]string{stepBPAShow + ".3.out": "not json"}, "ci-reimport-show", errBPAShow},
		} {
			t.Run(name+"なら、その段で止まり、それより前なら untaint しない", func(t *testing.T) {
				t.Parallel()
				f, decl := newIdentityFlow(t, c.knobs)
				require.ErrorIs(t, f.identitySteps(decl), c.want)
				require.ErrorIs(t, f.errs[c.stage], c.want)
				if c.stage != "ci-reimport-show" {
					assert.Empty(t, f.knob("untaint.log"))
				}
			})
		}

		t.Run("照合が失敗しても、公開の出力と返す文に ARN・アカウント・tag の値を出さない", func(t *testing.T) {
			t.Parallel()
			f, decl := newIdentityFlow(t, map[string]string{stepPermissionSetTag + ".out": `{"Tags":[{"Key":"owner","Value":"aws-side-mark"}]}`})
			err := f.identitySteps(decl)
			require.ErrorIs(t, err, errIdentityMismatch)
			assert.Empty(t, f.knob("untaint.log"))
			public := f.stdout.String() + f.d.stderr.(*bytes.Buffer).String() + err.Error()
			assertNoSecrets(t, public, "deployment-identity", "aws-side-mark", "ssoins-", idMember, "0123abcd")
		})

		t.Run("untaint が落ちれば、残りを外さずに止める", func(t *testing.T) {
			t.Parallel()
			f, decl := newIdentityFlow(t, map[string]string{stepIdentityUntaint + ".1.rc": "1"})
			require.ErrorIs(t, f.identitySteps(decl), errBPATerraform)
			assert.Equal(t, "-no-color '"+idPS("read_only")+"'\n", f.knob("untaint.log"))
		})

		for name, raw := range map[string]func(t *testing.T) string{
			"taint が残っている": idTainted,
			"対象が state に無い": func(t *testing.T) string {
				return idShow(t, map[string]map[string]any{idStateKey: idKeyValues(idKeyARN)})
			},
			"別の実体を指している": func(t *testing.T) string {
				return idShow(t, map[string]map[string]any{idPS("read_only"): idPSValues(idPSARN), idStateKey: idKeyValues(strings.Replace(idKeyARN, "0123abcd", "ffffffff", 1))})
			},
		} {
			t.Run("untaint の後の state で"+name+"なら errIdentityState", func(t *testing.T) {
				t.Parallel()
				f, decl := newIdentityFlow(t, map[string]string{stepBPAShow + ".3.out": raw(t)})
				require.ErrorIs(t, f.identitySteps(decl), errIdentityState)
				require.ErrorIs(t, f.errs["ci-reimport-show"], errIdentityState)
			})
		}

		t.Run("メンバーの identity root では、state を読まずに止める", func(t *testing.T) {
			t.Parallel()
			f := memberFlow(t, "dev", "identity")
			require.NoError(t, f.step("ci-prepare", "-mode", ciModeReimport, "-project", "tabp", "-env", "dev", "-root", "identity",
				"-profile", "tabp-dev-ci-apply-identity", "-base", f.base, "-header", f.header, "-state", f.state))
			require.NoError(t, f.step("ci-init", "-state", f.state))
			require.ErrorIs(t, f.step("ci-reimport-targets", "-state", f.state, "-decl", fileWith(t, idDecl(t, true))), errIdentityRoot)
			assert.Empty(t, f.callsOf(stepBPAShow))
		})
	})
}

// assertNoSecrets は、公開の出力 public が secrets のどれも含まないことを確かめます。
func assertNoSecrets(t *testing.T, public string, secrets ...string) {
	t.Helper()

	for _, secret := range secrets {
		assert.NotContains(t, public, secret)
	}
}

// idPrepared は、管理アカウントの identity root の取り込み直しの入口を prepare まで進めた段の state を返す。
func idPrepared(t *testing.T, f *flow) ciState {
	t.Helper()
	require.NoError(t, f.step("ci-prepare", "-mode", ciModeReimport, "-project", "tabp", "-env", "admin", "-root", "identity",
		"-profile", "tabp-admin-ci-apply-identity", "-base", f.base, "-header", f.header, "-state", f.state))
	return f.ciState()
}

var (
	idPSTarget  = identityTarget{Address: idPS("read_only"), Kind: identityKindPermissionSet, Label: "permission set read_only", ID: idPSARN, Instance: idInstance, Tags: map[string]string{"owner": "deployment-identity"}}
	idKeyTarget = identityTarget{Address: idStateKey, Kind: identityKindKey, Label: "dev の state の鍵", ID: idKeyARN, Account: idMember}
)

func Test_identityTargetOf(t *testing.T) {
	t.Parallel()

	t.Run("instance の ID は deployment-identity の検査と同じ形（ins- と英大文字）も受ける", func(t *testing.T) {
		t.Parallel()
		ps := "arn:aws:sso:::permissionSet/ins-ABCDEF0123456789/ps-ABCDEF0123456789"
		v := map[string]any{"arn": ps, "instance_arn": "arn:aws:sso:::instance/ins-ABCDEF0123456789", "tags_all": map[string]any{"owner": "x"}}
		_, err := identityTargetOf(idPS("read_only"), declaredTarget{kind: identityKindPermissionSet, label: "x"}, v, nil)
		require.NoError(t, err)
	})

	t.Run("permission set は ARN・instance・tag を、鍵は ARN と env のアカウントを state から運ぶ", func(t *testing.T) {
		t.Parallel()
		v, err := bpaShowValues([]byte(idShow(t, nil)))
		require.NoError(t, err)
		got, err := identityTargetOf(idPS("read_only"), declaredTarget{kind: identityKindPermissionSet, label: "permission set read_only"}, idPSValues(idPSARN), v)
		require.NoError(t, err)
		assert.Equal(t, idPSTarget, got)
		got, err = identityTargetOf(idStateKey, declaredTarget{identityKindKey, "dev の state の鍵", idAccounts + `["dev"]`}, idKeyValues(idKeyARN), v)
		require.NoError(t, err)
		assert.Equal(t, idKeyTarget, got)
	})

	t.Run("識別子が型の形でなければ errIdentityState で、値を文に出さない", func(t *testing.T) {
		t.Parallel()
		_, err := identityTargetOf(idStateKey, declaredTarget{identityKindKey, "dev の state の鍵", idAccounts + `["dev"]`}, idKeyValues("MARK-arn"), nil)
		require.ErrorIs(t, err, errIdentityState)
		assert.NotContains(t, err.Error(), "MARK")
	})
}

func Test_identityRunAWS(t *testing.T) {
	t.Parallel()

	t.Run("input を input.json に置いて起動し、stdout を返す", func(t *testing.T) {
		t.Parallel()
		f, _ := newIdentityFlow(t, nil)
		s := idPrepared(t, f)
		out, err := identityRunAWS(f.d, t.TempDir(), localEnv(f.d.environ, s.Profile), stepPermissionSet, map[string]string{"InstanceArn": "i"})
		require.NoError(t, err)
		assert.Equal(t, idDescribePS, string(out))
		assert.Equal(t, `{"InstanceArn":"i"}`+"\n", f.knob("identity.log"))
	})

	t.Run("aws が落ちれば errIdentityAWS で、stderr の生の文は出さない", func(t *testing.T) {
		t.Parallel()
		f, _ := newIdentityFlow(t, map[string]string{stepPermissionSet + ".rc": "254", stepPermissionSet + ".stderr": "raw-aws-error\n"})
		s := idPrepared(t, f)
		_, err := identityRunAWS(f.d, t.TempDir(), localEnv(f.d.environ, s.Profile), stepPermissionSet, map[string]string{})
		require.ErrorIs(t, err, errIdentityAWS)
		assert.NotContains(t, f.d.stderr.(*bytes.Buffer).String(), "raw-aws-error")
	})
}

func Test_identityCheckTargets(t *testing.T) {
	t.Parallel()

	t.Run("対象ごとに読み、同じ実体で作成を終えていれば行を出す", func(t *testing.T) {
		t.Parallel()
		f, _ := newIdentityFlow(t, nil)
		var out bytes.Buffer
		require.NoError(t, identityCheckTargets(f.d, idPrepared(t, f), []identityTarget{idPSTarget, idKeyTarget}, &out))
		assert.Equal(t, "permission set read_only: 同じ実体が在り、作成を終えています\ndev の state の鍵: 同じ実体が在り、作成を終えています\n", out.String())
	})

	t.Run("対象が無ければ AWS を読まない", func(t *testing.T) {
		t.Parallel()
		f, _ := newIdentityFlow(t, nil)
		require.NoError(t, identityCheckTargets(f.d, idPrepared(t, f), nil, &bytes.Buffer{}))
		assert.Empty(t, f.knob("identity.log"))
	})

	t.Run("1件目が確かめられなければ、2件目を読まずに止まる", func(t *testing.T) {
		t.Parallel()
		f, _ := newIdentityFlow(t, map[string]string{stepPermissionSetTag + ".out": `{"Tags":[]}`})
		require.ErrorIs(t, identityCheckTargets(f.d, idPrepared(t, f), []identityTarget{idPSTarget, idKeyTarget}, &bytes.Buffer{}), errIdentityMismatch)
		assert.Empty(t, f.callsOf(stepKMSDescribeKey))
	})

	for name, target := range map[string]identityTarget{
		"管理アカウントの鍵":             {Address: idStateKey, Kind: identityKindKey, Label: "x", ID: strings.Replace(idKeyARN, idMember, account, 1), Account: account},
		"env のアカウントと鍵の ARN が違う": {Address: idStateKey, Kind: identityKindKey, Label: "x", ID: idKeyARN, Account: account},
		"鍵の ARN の形が不正":          {Address: idStateKey, Kind: identityKindKey, Label: "x", ID: "arn"},
		"知らない種類":                {Address: idStateKey, Kind: "other", Label: "x", ID: idKeyARN},
	} {
		t.Run(name+"なら、AWS を読まずに errIdentityState", func(t *testing.T) {
			t.Parallel()
			f, _ := newIdentityFlow(t, nil)
			require.ErrorIs(t, identityCheckTargets(f.d, idPrepared(t, f), []identityTarget{target}, &bytes.Buffer{}), errIdentityState)
			assert.Empty(t, f.knob("identity.log"))
		})
	}
}

func Test_identityUntaintTargets(t *testing.T) {
	t.Parallel()

	t.Run("state が確かめたときのままなら、1件ずつ untaint する", func(t *testing.T) {
		t.Parallel()
		f, decl := newIdentityFlow(t, nil)
		s := idPrepared(t, f)
		s.IdentityTargets = []identityTarget{idPSTarget, idKeyTarget}
		var out bytes.Buffer
		require.NoError(t, identityUntaintTargets(f.d, s, decl, &out))
		assert.Equal(t, "-no-color '"+idPS("read_only")+"'\n-no-color '"+idStateKey+"'\n", f.knob("untaint.log"))
		assert.Equal(t, "permission set read_only: taint を外しました\ndev の state の鍵: taint を外しました\n", out.String())
	})

	t.Run("確かめた対象と state が違えば、untaint せずに errBPAMoved", func(t *testing.T) {
		t.Parallel()
		f, decl := newIdentityFlow(t, nil)
		s := idPrepared(t, f)
		s.IdentityTargets = []identityTarget{idPSTarget}
		require.ErrorIs(t, identityUntaintTargets(f.d, s, decl, &bytes.Buffer{}), errBPAMoved)
		assert.Empty(t, f.knob("untaint.log"))
	})
}

func Test_identityVerifyTargets(t *testing.T) {
	t.Parallel()

	t.Run("taint が無く、確かめた実体を指していれば行を出す", func(t *testing.T) {
		t.Parallel()
		f, _ := newIdentityFlow(t, map[string]string{stepBPAShow + ".1.out": idUntainted(t)})
		s := idPrepared(t, f)
		s.IdentityTargets = []identityTarget{idPSTarget, idKeyTarget}
		var out bytes.Buffer
		require.NoError(t, identityVerifyTargets(f.d, s, &out))
		assert.Equal(t, "permission set read_only: taint は無く、確かめた実体を指しています\ndev の state の鍵: taint は無く、確かめた実体を指しています\n", out.String())
	})

	t.Run("taint が残っていれば errIdentityState", func(t *testing.T) {
		t.Parallel()
		f, _ := newIdentityFlow(t, nil)
		s := idPrepared(t, f)
		s.IdentityTargets = []identityTarget{idPSTarget}
		require.ErrorIs(t, identityVerifyTargets(f.d, s, &bytes.Buffer{}), errIdentityState)
	})
}
