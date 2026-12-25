package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testDenyRule = "package plan.p\n\ndeny contains msg if {\n\tfalse\n\tmsg := \"x\"\n}\n"

func Test_policyResultFlags_single(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		f    policyResultFlags
		want bool
	}{
		"-namespace があれば1つの package の起動":  {policyResultFlags{namespace: "plan.p"}, true},
		"-rego があれば1つの package の起動":       {policyResultFlags{rego: "p.rego"}, true},
		"-policy だけなら1つの package の起動ではない": {policyResultFlags{policy: "dir"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, c.f.single())
		})
	}
}

func Test_policyResultFlags_validate(t *testing.T) {
	t.Parallel()

	for name, f := range map[string]policyResultFlags{
		"-namespace と -rego の組":        {namespace: "plan.p", rego: "p.rego"},
		"-policy だけ":                   {policy: "dir"},
		"-policy と -decl と -target の組": {policy: "dir", decl: "d.json", target: "env"},
		"-target と -units の組":          {policy: "dir", decl: "d.json", target: "env", units: "u.json"},
	} {
		t.Run(name+"は使い方に合う", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, f.validate(1))
		})
	}

	for name, c := range map[string]struct {
		f     policyResultFlags
		nargs int
	}{
		"-target の無い -units":       {policyResultFlags{policy: "dir", units: "u.json"}, 1},
		"位置の引数が無い":                 {policyResultFlags{policy: "dir"}, 0},
		"-policy と -namespace の両方": {policyResultFlags{policy: "dir", namespace: "plan.p", rego: "p.rego"}, 1},
		"-policy も -namespace も無い": {policyResultFlags{}, 1},
		"-rego の無い -namespace":     {policyResultFlags{namespace: "plan.p"}, 1},
		"1つの package の起動に -decl":   {policyResultFlags{namespace: "plan.p", rego: "p.rego", decl: "d.json"}, 1},
		"-target の無い -decl":        {policyResultFlags{policy: "dir", decl: "d.json"}, 1},
		"-decl の無い -target":        {policyResultFlags{policy: "dir", target: "env"}, 1},
	} {
		t.Run(name+"は errUsage", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, c.f.validate(c.nargs), errUsage)
		})
	}
}

func Test_policyResultFlags_rules(t *testing.T) {
	t.Parallel()

	t.Run("1つの package の起動は、-rego の規則の数を -namespace の名前で返す", func(t *testing.T) {
		t.Parallel()

		got, err := policyResultFlags{namespace: "plan.x", rego: regoWith(t, 2)}.rules(os.ReadFile)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"plan.x": 2}, got)
	})

	t.Run("1つの package の起動で規則が無ければ空を返す", func(t *testing.T) {
		t.Parallel()

		got, err := policyResultFlags{namespace: "plan.x", rego: fileWith(t, "package plan.p\n")}.rules(os.ReadFile)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("-rego を読めなければ errPolicyRules", func(t *testing.T) {
		t.Parallel()

		_, err := policyResultFlags{namespace: "plan.x", rego: filepath.Join(t.TempDir(), "missing")}.rules(os.ReadFile)
		require.ErrorIs(t, err, errPolicyRules)
	})

	t.Run("-policy の木の package ごとの規則の数を返す", func(t *testing.T) {
		t.Parallel()

		dir := policyDirWith(t, map[string]string{"p.rego": testDenyRule})
		got, err := policyResultFlags{policy: dir}.rules(os.ReadFile)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"plan.p": 1}, got)
	})

	t.Run("-target があれば、掛けた先の package だけを返す", func(t *testing.T) {
		t.Parallel()

		dir := policyDirWith(t, map[string]string{
			"p.rego":     testDenyRule,
			"env_q.rego": "package plan.env_q\n\ndeny contains msg if {\n\tfalse\n\tmsg := \"x\"\n}\n",
		})
		decl := fileWith(t, `{"policy_plan":{"env_mock_roots":{"env-a":{"namespaces":["plan.env_q"]}}}}`)
		got, err := policyResultFlags{policy: dir, decl: decl, target: "env"}.rules(os.ReadFile)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"plan.env_q": 1}, got)
	})
}

func Test_envNamespaces(t *testing.T) {
	t.Parallel()

	rules := map[string]int{"plan.p": 1, "plan.env_q": 2, "plan.env_r": 1}

	t.Run("env の root の namespaces の和を返す", func(t *testing.T) {
		t.Parallel()

		got, err := envNamespaces(rules, "d.json", []byte(`{"policy_plan":{"env_mock_roots":{"a":{"namespaces":["plan.env_q"]},"b":{"namespaces":["plan.env_q","plan.env_r"]}}}}`))
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"plan.env_q": true, "plan.env_r": true}, got)
	})

	for name, data := range map[string]string{
		"JSON でない": "x",
		"接頭辞 plan.env_ で始まらない package": `{"policy_plan":{"env_mock_roots":{"a":{"namespaces":["plan.p"]}}}}`,
		"規則を持たない package":              `{"policy_plan":{"env_mock_roots":{"a":{"namespaces":["plan.env_none"]}}}}`,
	} {
		t.Run(name+"は errPolicyRules", func(t *testing.T) {
			t.Parallel()

			_, err := envNamespaces(rules, "d.json", []byte(data))
			require.ErrorIs(t, err, errPolicyRules)
		})
	}
}
