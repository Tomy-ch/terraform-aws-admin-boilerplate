package main

import "testing"

// FuzzReadDefs は、readDefs が panic せずに返ることを見る。readDefs はエラーを返さない（読めない行は名前の空の定義に
// する）ので、性質は panic しないことと返ることに限る。
func FuzzReadDefs(f *testing.F) {
	for _, s := range []string{
		"",
		"A = b\n",
		"override define X\nbody $(GITHUB_TOKEN)\nendef\n",
		"export B := c \\\n  d\n",
		"define\n",
		"define Y\nB = $(GH_TOKEN)\nendef\nC = d\n",
		"ifeq ($(X),y)\n\t@echo $$GH_TOKEN\nendif\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(_ *testing.T, src string) {
		readDefs(src)
	})
}
