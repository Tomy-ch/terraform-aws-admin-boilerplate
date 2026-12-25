package main

import (
	"bytes"
	"encoding/binary"
)

const (
	// headSize は、形式の判定に読む先頭の長さです。PE の先頭の DOS header の長さに揃えます。
	headSize = 64

	fatMagic   = 0xcafebabe
	fatMagic64 = 0xcafebabf
	// maxFatArch は、fatMagic で始まるものを universal binary と読む architecture の数の上限です。Java の class ファイルも
	// 0xcafebabe で始まり、同じ位置に版（45 以上）を持つので、それより小さい数だけを universal binary と読みます。
	maxFatArch = 44
)

// executable は、head（blob の先頭。[headSize] まで）が実行形式ならその名前を、そうでなければ空を返します。
//
// PE は `MZ` の2文字で始まり、それだけでは文章の書き出しと区別できないので、DOS header の長さが在り、その中に NUL を
// 持つことも求めます。
func executable(head []byte) string {
	switch {
	case bytes.HasPrefix(head, []byte("\x7fELF")):
		return "ELF"
	case machO(head):
		return "Mach-O"
	case len(head) >= headSize && bytes.HasPrefix(head, []byte("MZ")) && bytes.IndexByte(head, 0) >= 0:
		return "PE"
	default:
		return ""
	}
}

// machO は、head が Mach-O（32・64 bit、両方の byte 順、universal binary）で始まるかを返します。
func machO(head []byte) bool {
	const magicSize, fatHeaderSize = 4, 8
	if len(head) < magicSize {
		return false
	}
	switch magic := binary.BigEndian.Uint32(head); magic {
	case 0xfeedface, 0xfeedfacf, 0xcefaedfe, 0xcffaedfe:
		return true
	case fatMagic, fatMagic64:
		if len(head) < fatHeaderSize {
			return false
		}
		n := binary.BigEndian.Uint32(head[magicSize:])

		return n > 0 && (magic == fatMagic64 || n <= maxFatArch)
	default:
		return false
	}
}
