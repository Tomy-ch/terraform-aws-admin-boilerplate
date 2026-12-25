package closedloop

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"scripts/lib/gitenv"
	"scripts/lib/xerrors"
)

// Open は、checkout の直下 repo が属する clone の置き場を返します。
func Open(ctx context.Context, repo string) (Store, error) {
	common, err := CommonDir(ctx, repo)
	if err != nil {
		return Store{}, err
	}
	return NewStore(repo, common), nil
}

// CommonDir は、checkout の直下 repo の、git の共通ディレクトリ（本体とすべての worktree で同じ）を絶対パスで返します。
// post-commit の hook から呼ばれても外側の GIT_DIR などに左右されないよう、git の位置を決める環境変数を外して問います。
func CommonDir(ctx context.Context, repo string) (string, error) {
	env, err := gitenv.EnvContext(ctx, os.Environ())
	if err != nil {
		return "", xerrors.Wrap(ErrStore, "git の環境を組めません")
	}
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--path-format=absolute", "--git-common-dir")
	cmd.Dir = repo
	cmd.Env = env
	// ctx で git を止めても、出力を継いだ子孫がパイプを開いたままなら Output は待ち続ける。
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	dir := strings.TrimSuffix(string(out), "\n")
	if err != nil || !filepath.IsAbs(dir) {
		return "", xerrors.Wrap(ErrStore, "git の共通ディレクトリを得られません")
	}
	return dir, nil
}
