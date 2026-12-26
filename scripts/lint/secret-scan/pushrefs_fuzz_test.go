package main

import (
	"strings"
	"testing"
)

// FuzzReadPushRefs は、任意の入力で panic せず、成功したなら入力の行を1つも落としていないことを確かめます。
func FuzzReadPushRefs(f *testing.F) {
	sha := strings.Repeat("a", 40)
	f.Add("")
	f.Add("refs/heads/x " + sha + " refs/heads/x " + zeroOID + "\n")
	f.Add("(delete) " + zeroOID + " refs/heads/x " + sha + "\n")
	f.Add("HEAD@{1 day ago} " + sha + " refs/heads/a\u3000b " + zeroOID)
	f.Fuzz(func(t *testing.T, in string) {
		refs, deleted, err := readPushRefs(strings.NewReader(in))
		if err != nil {
			return
		}
		lines := strings.Count(in, "\n")
		if in != "" && !strings.HasSuffix(in, "\n") {
			lines++
		}
		if len(refs)+deleted != lines {
			t.Fatalf("%d 行の入力から ref %d 件・削除 %d 件を読みました: %q", lines, len(refs), deleted, in)
		}
	})
}
