package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"sort"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// buildID は、build の入口（make agent-hook-build）が `-ldflags -X main.buildID=<値>` で埋め込む、binary の入力の
// hash。入口を通さずに build した binary は空で、どの source とも合わない。
var buildID string

var (
	// errStaleBinary は、binary の入力の hash が、今の source と合わないこと。
	errStaleBinary = xerrors.New("binary が今の source と合いません")
	// errSourceRead は、binary の入力の source を読めないこと（古いかどうかは分からない）。
	errSourceRead = xerrors.New("binary の入力の source を読めません")
	// errContract は、設定が渡す契約の版が、binary の表の版と合わないこと。
	errContract = xerrors.New("設定の契約の版が binary の表と合いません")
)

// sourceDirs と sourceFiles は、binary の入力。sourceDirs の下のテストでない .go と、sourceFiles。
var (
	sourceDirs  = []string{"scripts/agent-hook", "scripts/lib"}
	sourceFiles = []string{"scripts/go.mod", "scripts/go.sum"}
)

// sourceHash は、root の木の binary の入力（path と中身）の hash を返します。path の順に並べ、symlink は辿らない。無い
// 入力は含めない。読むのは root を開いた os.Root の中だけ。
func sourceHash(ctx context.Context, root string) (string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return "", xerrors.Wrap(err, "root")
	}
	defer func() { _ = r.Close() }()
	var rels []string
	for _, d := range sourceDirs {
		err := fs.WalkDir(r.FS(), d, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				if xerrors.Is(err, fs.ErrNotExist) {
					return nil
				}

				return err
			}
			if e.Type().IsRegular() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
				rels = append(rels, p)
			}

			return nil
		})
		if err != nil {
			return "", xerrors.Wrap(err, d)
		}
	}
	for _, f := range sourceFiles {
		if st, err := r.Lstat(f); err == nil && st.Mode().IsRegular() {
			rels = append(rels, f)
		}
	}
	sort.Strings(rels)
	h := sha256.New()
	for _, rel := range rels {
		if err := ctx.Err(); err != nil {
			return "", xerrors.Wrap(err, "source")
		}
		b, err := r.ReadFile(rel)
		if err != nil {
			return "", xerrors.Wrap(err, rel)
		}
		h.Write([]byte(rel + "\x00" + strconv.Itoa(len(b)) + "\x00"))
		h.Write(b)
	}

	return hex.EncodeToString(h.Sum(nil)), nil
}

// checkIdentity は、埋め込んだ id が、root の今の source の hash と同じかを確かめます。違えば errStaleBinary、source を
// 読めなければ errSourceRead。
func checkIdentity(ctx context.Context, root, id string) error {
	got, err := sourceHash(ctx, root)
	if err != nil {
		return xerrors.Wrap(errSourceRead, "source の hash")
	}
	if id == "" || id != got {
		return errStaleBinary
	}

	return nil
}

// checkContract は、設定が渡す契約の版 v が、binary の表の版と同じかを確かめます。違えば errContract。
func checkContract(v string) error {
	if v != agentrules.Contract() {
		return errContract
	}

	return nil
}
