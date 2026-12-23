// Package atomicwrite は、複数ファイルの書き換えを1箇所へ集める。
//
// このリポジトリの道具のいくつかは、宣言を正として複数のファイルを書き換える。
// 素朴に `os.WriteFile` を並べると、2つ目で失敗したとき
// 1つ目だけが新しい内容になった作業ツリーが残る。呼び出し側にはエラーしか見えないので、
// **「失敗した」と「一部だけ適用された」が区別できなくなる。**
//
// 一時ファイルへ全部書き切ってから、まとめて rename する。rename の途中で落ちる窓は
// 残るが、write の途中で落ちる窓よりはるかに狭い。消せないので、残った一時ファイルは
// 後始末する。
package atomicwrite

import (
	"io/fs"
	"os"
	"sort"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 作業ツリーへ残っても正体が分かる名前にする。
const tmpSuffix = ".atomicwrite.tmp"

// Apply は changes（パス→新しい内容）をすべてのファイルへ反映します。
//
// 書き込みの順序は安定させる（パスの昇順）。失敗したときにどこまで進んだかが
// 実行ごとに変わると、再現できない。
//
// 途中で失敗したときは、この呼び出しが作り、まだ rename していない一時ファイルを消そうと
// してから返す。消せていれば、原因を取り除いた後の同じ引数の再実行が通る。
//
// **`<path>.atomicwrite.tmp` が既に在れば、そのパスで失敗します。** 強制終了で残った
// 一時ファイルは、人が正体を見て消すまで次の実行を通しません。
func Apply(changes map[string]string, perm fs.FileMode) error {
	return apply(changes, perm, osOps)
}

// tempFile は、一時ファイルへの書き込みに使う操作だけを持ちます。
type tempFile interface {
	WriteString(s string) (int, error)
	Close() error
}

// fileOps は、失敗を差し込みたい段（作成・書き込み・close・rename）の境界です。
type fileOps struct {
	create func(name string, perm fs.FileMode) (tempFile, error)
	rename func(oldpath, newpath string) error
}

var osOps = fileOps{create: createExclusive, rename: os.Rename}

// createExclusive は、name が在れば失敗する形でファイルを作ります。
//
// 一時ファイルの名前は走査したファイル名から予測できる。O_EXCL は既に在るもの（symlink も
// 前回の残骸も）を拒むので、その名前に置かれた symlink を辿ってツリーの外へ書くことは無い。
// 先に調べてから開く形と違い、その間に挿し替える隙が無い。
// 撤回条件: 一時ファイルの名前が予測できない形になったとき。
func createExclusive(name string, perm fs.FileMode) (tempFile, error) {
	return os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm) //nolint:gosec // 上のコメントを参照
}

func apply(changes map[string]string, perm fs.FileMode, ops fileOps) error {
	paths := sortedPaths(changes)
	temps := make(map[string]string, len(paths))

	defer func() {
		for _, tmp := range temps {
			_ = os.Remove(tmp)
		}
	}()

	for _, path := range paths {
		tmp := path + tmpSuffix
		f, err := ops.create(tmp, modeOf(path, perm))
		if err != nil {
			return xerrors.Wrap(err, "create "+tmp)
		}
		// 作れた時点で後始末に載せる。書き込みか close で返ったときに残すと、O_EXCL が
		// 次の実行を止める。作れなかったもの（呼び出し前から在ったもの）は載らないので消さない。
		temps[path] = tmp

		_, writeErr := f.WriteString(changes[path])
		closeErr := f.Close()
		if writeErr != nil {
			return xerrors.Wrap(writeErr, "write "+tmp)
		}
		if closeErr != nil {
			return xerrors.Wrap(closeErr, "close "+tmp)
		}
	}

	for _, path := range paths {
		if err := ops.rename(temps[path], path); err != nil {
			return xerrors.Wrap(err, "rename "+path)
		}

		delete(temps, path)
	}

	return nil
}

// modeOf は、既存ファイルのモードを返します。無ければ fallback を返します。
//
// `os.WriteFile` は既存ファイルのモードを変えない。一時ファイル経由で置き換えるここでは、
// 引き継がないと書き換えのたびにモードが既定値へ戻ってしまう。
func modeOf(path string, fallback fs.FileMode) fs.FileMode {
	info, err := os.Stat(path)
	if err != nil {
		return fallback
	}

	return info.Mode().Perm()
}

func sortedPaths(changes map[string]string) []string {
	paths := make([]string, 0, len(changes))
	for path := range changes {
		paths = append(paths, path)
	}

	sort.Strings(paths)

	return paths
}
