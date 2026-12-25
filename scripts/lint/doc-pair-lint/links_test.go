package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_slug(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"英語の見出しは小文字にし、空白を - にする":     {"Look up denials in CloudTrail", "look-up-denials-in-cloudtrail"},
		"記号を落とし、数字は残す":               {"2.0b Create the profile for aws login", "20b-create-the-profile-for-aws-login"},
		"inline code の ` を落とし、中身は残す": {"`make a` の使い方", "make-a-の使い方"},
		"リンクは文字だけを残す":                {"See [the guide](x.md#y) now", "see-the-guide-now"},
		"HTML のタグを落とす":               {"A <code>b</code> c", "a-b-c"},
		"- と _ は残し、ほかの記号は落とす":        {"a_b-c & d?", "a_b-c--d"},
		"日本語の文字は残し、全角の記号は落とす":        {"段2: plan で突合する（再）", "段2-plan-で突合する再"},
		"前後の空白は落とす":                  {"  Usage  ", "usage"},
		"大文字と小文字の混ざった識別子は小文字になる":     {"organization_admin の一時の profile", "organization_admin-の一時の-profile"},
		"空白の続きはそれぞれ - になる":           {"a  b", "a--b"},
		"ドットとスラッシュは落ちる":              {"3.11 docs/setup", "311-docssetup"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, slug(tc.in))
		})
	}
}

func Test_headingAnchors(t *testing.T) {
	t.Parallel()

	t.Run("同じアンカーは2つ目から -1・-2 と続く", func(t *testing.T) {
		t.Parallel()
		got := headingAnchors([]string{"Dup", "Other", "Dup", "dup"})
		assert.Equal(t, map[string]bool{"dup": true, "other": true, "dup-1": true, "dup-2": true}, got)
	})

	t.Run("見出しが無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, headingAnchors(nil))
	})
}

func Test_atxText(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"前後の空白を落とす":           {"  Title  ", "Title"},
		"空白の後ろの閉じの # を落とす":    {"Title ##", "Title"},
		"空白の無い # は文字の一部として残す": {"C#", "C#"},
		"# だけなら空":             {"###", ""},
		"閉じの # の後ろの空白も落とす":    {"Title #  ", "Title"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, atxText(tc.in))
		})
	}
}

func Test_resolve(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		from, p string
		want    string
		ok      bool
	}{
		"空なら参照元自身":         {"a/b.md", "", "a/b.md", true},
		"参照元のディレクトリからの相対":  {"a/b.md", "../c/d.md", "c/d.md", true},
		"/ で始まればリポジトリ直下から": {"a/b.md", "/c/d.md", "c/d.md", true},
		"直下のディレクトリは空":      {"a/b.md", "..", "", true},
		"末尾の / は落とす":       {"a/b.md", "../c/", "c", true},
		"外へ出れば偽":           {"a/b.md", "../../x.md", "", false},
		"/ で始まっても外へは出ない":   {"a/b.md", "/../x.md", "x.md", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := resolve(tc.from, tc.p)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}
