package conftestrule

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHeadLines(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want []int
	}{
		"事故の形の deny_only":              {"package p_test\n\ndeny_only := {\"x\"}\n", []int{3}},
		"接頭辞だけの deny":                  {"deny := 1\n", []int{1}},
		"接頭辞だけの warn":                  {"warn if { true }\n", []int{1}},
		"接頭辞だけの violation":             {"violation contains msg if { msg := \"x\" }\n", []int{1}},
		"contains の無い deny_x if":       {"deny_x if { true }\n", []int{1}},
		"default の後の空白":                {"default deny_x := false\n", []int{1}},
		"default の後のタブ":                {"default\tdeny_x := false\n", []int{1}},
		"古い書き方の deny[msg]":             {"deny[msg] {\n\tmsg := \"x\"\n}\n", []int{1}},
		"段の重なる warn_x と violation_x_y": {"warn_x := 1\n\nviolation_x_y := 2\n", []int{1, 3}},
		"行末で終わる名前":                     {"deny_x\n", []int{1}},
		"字下げした本体のローカル変数":               {"test_x if {\n\tdeny_only := {\"x\"}\n}\n", nil},
		"test_ で始まる名前":                 {"test_deny_x if true\n", nil},
		"接頭辞が途中にある名前":                  {"not_deny := 1\n", nil},
		"接頭辞に英字が続く名前":                  {"denylist := 1\n\nwarning := 2\n", nil},
		"末尾が _ の名前":                    {"deny_ := 1\n\ndeny_x_ := 2\n", nil},
		"コメント":                         {"# deny_x := 1\n", nil},
		"空":                            {"", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, HeadLines(c.src))
		})
	}
}
