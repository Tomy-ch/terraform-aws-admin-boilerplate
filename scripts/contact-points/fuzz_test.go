package main

import (
	"errors"
	"strings"
	"testing"
)

// FuzzLexDecls は、字句の経路が、どの入力でも panic せず返り、成功なら拾った宣言の行が入力の行の中に在り、誤りなら
// errRead であることを見る。
func FuzzLexDecls(f *testing.F) {
	for _, seed := range []string{
		rootTF,
		usecaseTF,
		"locals {\n  x = <<EOT\nresource \"aws_route53_zone\" \"h\" {\nEOT\n}\n",
		"/* resource \"aws_route53_zone\" \"c\" { */\n# backend \"s3\" {\n",
		"module \"m\" {\n  terraform {\n    backend \"s3\" {}\n  }\n}\n",
		"resource \"aws_route53_zone\" \"z",
		"terraform {\n  required_providers { aws = { source = \"hashicorp/aws\" } }\n}\n",
		"}}}{{{\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		ds, err := lexDecls("x.tf", []byte(src))
		if err != nil {
			if !errors.Is(err, errRead) {
				t.Fatalf("errRead でない誤り: %v", err)
			}
			return
		}
		lines := strings.Count(src, "\n") + 1
		for _, d := range ds {
			if d.Line < 1 || d.Line > lines {
				t.Fatalf("宣言 %v の行が入力の行 %d 本の外です", d, lines)
			}
		}
	})
}

// FuzzSourceContacts は、構文の木で読める入力では、字句の経路が同じ宣言を拾い、errCount にならないことを見る
// （どちらかの経路だけが拾い損ねる形を探す）。
func FuzzSourceContacts(f *testing.F) {
	for _, seed := range []string{
		rootTF,
		usecaseTF,
		"terraform {\n  required_providers {\n    aws /* c */ = { source = \"hashicorp/aws\" }\n  }\n}\n",
		"resource /* c */ \"\\u0061ws_route53_zone\" z {\n}\n",
		"locals {} # c\nresource \"aws_ssm_parameter\" \"p\" {}\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		_, err := sourceContacts("x.tf", []byte(src), lexDecls)
		if errors.Is(err, errCount) {
			t.Fatalf("構文の木と字句の経路が食い違いました: %v", err)
		}
	})
}
