package main

import (
	"context"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	// limitedAt と deferAt は、1分の load average を CPU の数で割った値に対する閾値。根拠は scripts/README.md の
	// load-band の行が持つ。
	limitedAt = 0.75
	deferAt   = 1.0
	// maxJobs は、制限の帯で tf-validate-test に渡す並列度の上限。pre-commit は複数の検査を並行に起動するので、
	// 1つの検査に CPU を寄せない。
	maxJobs = 2
	// activeWindow は、index の更新からこの時間の内にある worktree を、動いている作業として数える窓。
	activeWindow = time.Hour
	// sysctlTimeout は、load average を読む sysctl の上限。
	sysctlTimeout = 5 * time.Second
	// maxPointer は、.git と commondir の読み取りの上限。中身は1行のパスである。
	maxPointer = 4096
	// maxDecl は、checks.json の読み取りの上限。
	maxDecl = 1 << 20
)

var (
	errLoadFormat      = xerrors.New("❌ load average を解釈できません")
	errLoadUnsupported = xerrors.New("❌ この OS の load average の読み方を持っていません")
	errGitPointer      = xerrors.New("❌ .git の指し先を解釈できません")
	errNotRegular      = xerrors.New("❌ 通常のファイルでないか、大きすぎます")
)

// band は、手元の検査をどう走らせるかの帯。
type band string

const (
	bandNormal  band = "normal"
	bandLimited band = "limited"
	bandDefer   band = "defer"
)

// resolveBand は、load average と CPU の数から帯を決めます。ok が false（読めなかった）なら normal を返す ——
// 読めないことを理由に検査を手元から外さない。
func resolveBand(load float64, cpus int, ok bool) band {
	if !ok || cpus < 1 {
		return bandNormal
	}

	ratio := load / float64(cpus)

	switch {
	case ratio >= deferAt:
		return bandDefer
	case ratio >= limitedAt:
		return bandLimited
	default:
		return bandNormal
	}
}

// jobsFor は、制限の帯の並列度を返します。active が負（数えられなかった）なら 1 にする。
func jobsFor(cpus, active int) int {
	if active < 0 || cpus < 1 {
		return 1
	}

	return max(1, min(maxJobs, cpus/max(1, active)))
}

// readLoad は、ホストの直近1分の load average を返します。goos が darwin なら sysctl の出力を、linux なら
// procFile（/proc/loadavg）を読む。
func readLoad(goos string, sysctl func() ([]byte, error), procFile string) (float64, error) {
	switch goos {
	case "darwin":
		out, err := sysctl()
		if err != nil {
			return 0, xerrors.Wrap(err, "sysctl -n vm.loadavg")
		}

		return parseLoad(string(out))
	case "linux":
		out, err := readUnder(filepath.Dir(procFile), filepath.Base(procFile))
		if err != nil {
			return 0, xerrors.Wrap(err, procFile)
		}

		return parseLoad(string(out))
	default:
		return 0, xerrors.Wrap(errLoadUnsupported, goos)
	}
}

// sysctlLoad は、darwin の `sysctl -n vm.loadavg` の出力を返します。
func sysctlLoad() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sysctlTimeout)
	defer cancel()

	return exec.CommandContext(ctx, "sysctl", "-n", "vm.loadavg").Output()
}

// parseLoad は、sysctl の `{ 1.00 2.00 3.00 }` と /proc/loadavg の `1.00 2.00 3.00 1/2 3` の、先頭の値を読みます。
func parseLoad(s string) (float64, error) {
	fields := strings.Fields(strings.NewReplacer("{", " ", "}", " ").Replace(s))
	if len(fields) == 0 {
		return 0, xerrors.Wrap(errLoadFormat, strconv.Quote(s))
	}

	v, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || v < 0 || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, xerrors.Wrap(errLoadFormat, strconv.Quote(s))
	}

	return v, nil
}

// countActive は、root の checkout が属するリポジトリの worktree のうち、index が now から activeWindow の内に
// 更新されたものの数を返します。git は起動せず、.git の指し先を辿る。index が無い worktree は動いていない
// ものとして数え、読めない index は誤りとして返す。
func countActive(root string, now time.Time) (int, error) {
	common, err := commonDir(root)
	if err != nil {
		return 0, err
	}

	indexes := []string{filepath.Join(common, "index")}

	entries, err := os.ReadDir(filepath.Join(common, "worktrees"))
	if err != nil && !xerrors.Is(err, fs.ErrNotExist) {
		return 0, xerrors.Wrap(err, "worktree の一覧")
	}

	for _, e := range entries {
		indexes = append(indexes, filepath.Join(common, "worktrees", e.Name(), "index"))
	}

	n := 0

	for _, p := range indexes {
		info, err := os.Stat(p)
		if xerrors.Is(err, fs.ErrNotExist) {
			continue
		}

		if err != nil {
			return 0, xerrors.Wrap(err, p)
		}

		if !info.ModTime().Before(now.Add(-activeWindow)) {
			n++
		}
	}

	return n, nil
}

// commonDir は、root/.git が指すリポジトリの共有の git ディレクトリを返します。root/.git がディレクトリなら
// それ自身、ファイル（linked worktree）なら `gitdir:` の先の commondir を辿る。
func commonDir(root string) (string, error) {
	dotgit := filepath.Join(root, ".git")

	info, err := os.Stat(dotgit)
	if err != nil {
		return "", xerrors.Wrap(err, dotgit)
	}

	if info.IsDir() {
		return dotgit, nil
	}

	body, err := readRegular(root, ".git", maxPointer)
	if err != nil {
		return "", err
	}

	gitdir, found := strings.CutPrefix(strings.TrimSpace(string(body)), "gitdir:")
	if gitdir = strings.TrimSpace(gitdir); !found || gitdir == "" {
		return "", xerrors.Wrap(errGitPointer, dotgit)
	}

	gitdir = resolveFrom(root, gitdir)

	// 指し先が無いまま進むと、数える index が0件になり、動いている worktree が無いと読める。
	if err := requireDir(gitdir); err != nil {
		return "", err
	}

	cd, err := readRegular(gitdir, "commondir", maxPointer)
	if xerrors.Is(err, fs.ErrNotExist) {
		return gitdir, nil
	}

	if err != nil {
		return "", err
	}

	rel := strings.TrimSpace(string(cd))
	if rel == "" {
		return "", xerrors.Wrap(errGitPointer, filepath.Join(gitdir, "commondir"))
	}

	common := resolveFrom(gitdir, rel)
	if err := requireDir(common); err != nil {
		return "", err
	}

	return common, nil
}

// requireDir は、p がディレクトリでなければ誤りを返します。
func requireDir(p string) error {
	info, err := os.Stat(p)
	if err != nil {
		return xerrors.Wrap(err, p)
	}

	if !info.IsDir() {
		return xerrors.Wrap(errGitPointer, p+" はディレクトリではありません")
	}

	return nil
}

// readRegular は、dir を開いた [os.Root] の中で、name が通常のファイルなら limit バイトまで読みます。symlink は辿らず、
// FIFO などで待ち続けない。
func readRegular(dir, name string, limit int) ([]byte, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, xerrors.Wrap(err, dir)
	}
	defer func() { _ = r.Close() }()

	info, err := r.Lstat(name)
	if err != nil {
		return nil, xerrors.Wrap(err, filepath.Join(dir, name))
	}

	if !info.Mode().IsRegular() {
		return nil, xerrors.Wrap(errNotRegular, filepath.Join(dir, name))
	}

	f, err := r.Open(name)
	if err != nil {
		return nil, xerrors.Wrap(err, filepath.Join(dir, name))
	}
	defer func() { _ = f.Close() }()

	body, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, xerrors.Wrap(err, filepath.Join(dir, name))
	}

	if len(body) > limit {
		return nil, xerrors.Wrap(errNotRegular, filepath.Join(dir, name))
	}

	return body, nil
}

// resolveFrom は、p が相対なら base からのパスにします。
func resolveFrom(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}

	return filepath.Join(base, p)
}

// readUnder は、dir を開いた [os.Root] の中で name を読みます。dir の外へは辿らない。
func readUnder(dir, name string) ([]byte, error) {
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, xerrors.Wrap(err, dir)
	}
	defer func() { _ = r.Close() }()

	return r.ReadFile(name)
}
