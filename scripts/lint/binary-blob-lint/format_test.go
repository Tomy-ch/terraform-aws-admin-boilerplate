package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// dosHeaderSize は PE の DOS header の長さです。実装の定数を使うと、定数の誤りにフィクスチャが付いて動きます。
const dosHeaderSize = 64

// peHead は、DOS header の長さを持つ PE の先頭です。
func peHead() string { return "MZ\x90\x00" + strings.Repeat("\x00", dosHeaderSize-4) }

func Test_executable(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ head, want string }{
		"ELF":           {"\x7fELF\x02\x01\x01\x00", "ELF"},
		"ELF の識別子だけ":    {"\x7fELF", "ELF"},
		"Mach-O":        {"\xcf\xfa\xed\xfe\x0c\x00\x00\x01", "Mach-O"},
		"PE":            {peHead(), "PE"},
		"空":             {"", ""},
		"ELF の識別子の途中まで": {"\x7fEL", ""},
		"先頭でない位置の ELF の識別子": {" \x7fELF", ""},
		"shebang の script":  {"#!/bin/sh\necho x\n", ""},
		"PNG":               {"\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR", ""},
		"MZ で始まる、DOS header より長い文章":     {"MZ" + strings.Repeat("a", dosHeaderSize-2), ""},
		"MZ と NUL を持つが DOS header より短い": {peHead()[:dosHeaderSize-1], ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, executable([]byte(c.head)))
		})
	}
}

func Test_machO(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		head string
		want bool
	}{
		"32 bit の big endian":                          {"\xfe\xed\xfa\xce", true},
		"64 bit の big endian":                          {"\xfe\xed\xfa\xcf", true},
		"32 bit の little endian":                       {"\xce\xfa\xed\xfe", true},
		"64 bit の little endian":                       {"\xcf\xfa\xed\xfe", true},
		"universal binary":                             {"\xca\xfe\xba\xbe\x00\x00\x00\x02", true},
		"64 bit の universal binary":                    {"\xca\xfe\xba\xbf\x00\x00\x00\x02", true},
		"universal binary の数の上限":                       {"\xca\xfe\xba\xbe\x00\x00\x00\x2c", true},
		"Java の class（最も小さい版の 45）":                     {"\xca\xfe\xba\xbe\x00\x00\x00\x2d", false},
		"architecture が1個の universal binary":           {"\xca\xfe\xba\xbe\x00\x00\x00\x01", true},
		"64 bit の universal binary は数の上限を持たない":         {"\xca\xfe\xba\xbf\x00\x00\x00\x2d", true},
		"architecture が0個":                             {"\xca\xfe\xba\xbe\x00\x00\x00\x00", false},
		"64 bit の universal binary で architecture が0個": {"\xca\xfe\xba\xbf\x00\x00\x00\x00", false},
		"universal binary の数の途中まで":                     {"\xca\xfe\xba\xbe\x00\x00\x00", false},
		"識別子の途中まで":                                     {"\xcf\xfa\xed", false},
		"別の値":                                          {"\xcf\xfa\xed\xff", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, machO([]byte(c.head)))
		})
	}
}
