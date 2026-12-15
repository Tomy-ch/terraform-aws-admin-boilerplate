// Package gittree は、git archive の tar を、ディレクトリへ data として取り出します。どの commit を開くかと、fetch と
// その確認は、使う側が持ちます。取り出した木のコードは実行しません。
package gittree

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrTree は、木を取り出せないことを表します。
var ErrTree = xerrors.New("版の木を取り出せません")

// Untar は、git archive の tar を dir へ展開します。通常のファイルとディレクトリだけを置き、dir の外を指す名前と
// ほかの種類（symlink を含む）は落とします。書き込みは dir を根とする os.Root を通し、外へ出さない。ファイルが0件なら落とす。
func Untar(data []byte, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return xerrors.Wrap(ErrTree, err.Error())
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return xerrors.Wrap(ErrTree, err.Error())
	}
	defer func() { _ = root.Close() }()

	tr := tar.NewReader(bytes.NewReader(data))
	files := 0
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return xerrors.Wrapf(ErrTree, "版の木の tar を読めない: %v", err)
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name := filepath.Clean(filepath.FromSlash(h.Name))
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return xerrors.Wrapf(ErrTree, "版の木の tar に外を指す名前 %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := mkdirAllIn(root, name); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := mkdirAllIn(root, filepath.Dir(name)); err != nil {
				return err
			}
			if err := writeEntry(root, name, tr, h.FileInfo().Mode().Perm()); err != nil {
				return err
			}
			files++
		default:
			return xerrors.Wrapf(ErrTree, "版の木の tar に通常のファイルでない %q", h.Name)
		}
	}
	if files == 0 {
		return xerrors.Wrap(ErrTree, "版の木の tar にファイルが無い")
	}

	return nil
}

// mkdirAllIn は、root の下に name のディレクトリを、途中も含めて作ります。
func mkdirAllIn(root *os.Root, name string) error {
	if name == "." {
		return nil
	}
	cur := ""
	for _, part := range strings.Split(name, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		if err := root.Mkdir(cur, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return xerrors.Wrap(ErrTree, err.Error())
		}
	}

	return nil
}

// writeEntry は、root の下の name に r の中身を書きます。同じ名前を2度書かず、group と other の権限を落とす。
func writeEntry(root *os.Root, name string, r io.Reader, perm os.FileMode) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm&0o700|0o600)
	if err != nil {
		return xerrors.Wrap(ErrTree, err.Error())
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()

		return xerrors.Wrap(ErrTree, err.Error())
	}

	return xerrors.Wrap(f.Close(), "close")
}
