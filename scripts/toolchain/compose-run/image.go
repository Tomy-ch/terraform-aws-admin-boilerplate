package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

const (
	// imagePrefix は、共有のイメージの名前の頭です。localhost はレジストリの名前として読まれるので、在らないときに
	// Docker Hub の同名のイメージを取りに行かない。
	imagePrefix = "localhost/tool-image/"
	keyLabel    = "tool-image.key"
	// stopGrace は、中断で組み立てへ SIGTERM を送ってから、出力のパイプを手放すまで待つ時間です。
	stopGrace = 10 * time.Second

	stepPlatform = "platform"
	stepInspect  = "inspect"
	stepBuild    = "build"
	stepRemove   = "remove"
)

var (
	errDaemon = xerrors.New("docker に問い合わせられません")
	errImage  = xerrors.New("組み立ては通りましたが、期待した名前と入力のイメージが在りません")

	platformName = regexp.MustCompile(`^[a-z0-9]+/[a-z0-9_]+(/[a-z0-9]+)?$`)
)

type image struct {
	target, key, platform string
	secrets               []secret
	context               []byte
}

func (i image) ref() string { return imagePrefix + i.target + ":" + i.key }

// resolveImage は、service の組み立ての入力を1回だけ読み、名前と文脈を決めます。
func resolveImage(ctx context.Context, service string, d deps) (image, error) {
	raw, err := os.ReadFile(filepath.Join(d.root, composeFile))
	if err != nil {
		return image{}, xerrors.Wrapf(errInput, "%v", err)
	}
	spec, err := readService(raw, service)
	if err != nil {
		return image{}, err
	}
	if err := refuseIgnore(d.root, spec.dockerfile); err != nil {
		return image{}, err
	}
	df, err := readInputs(d.root, []string{spec.dockerfile})
	if err != nil {
		return image{}, err
	}
	names, err := dockerfileInputs(df[0].body, spec.target)
	if err != nil {
		return image{}, err
	}
	files, err := readInputs(d.root, names)
	if err != nil {
		return image{}, err
	}
	platform, err := resolvePlatform(ctx, d)
	if err != nil {
		return image{}, err
	}
	body, err := contextTar(df[0].body, files)
	if err != nil {
		return image{}, err
	}

	return image{target: spec.target, key: imageKey(platform, spec, df[0].body, files), platform: platform, secrets: spec.secrets, context: body}, nil
}

// resolvePlatform は、組み立てと起動に使う platform を返します。DOCKER_DEFAULT_PLATFORM が無ければ daemon に聞く。
func resolvePlatform(ctx context.Context, d deps) (string, error) {
	p := lookupEnv(d.environ(), "DOCKER_DEFAULT_PLATFORM")
	if p == "" {
		r, err := toolrun.Run(d.tool(ctx, "", runEnv(d.environ()), stepPlatform))
		if err != nil {
			return "", err
		}
		if r.Code != 0 {
			return "", xerrors.Wrap(errDaemon, strings.TrimSpace(r.Combined))
		}
		p = strings.TrimSpace(r.Stdout)
	}
	if !platformName.MatchString(p) {
		return "", xerrors.Wrapf(errDaemon, "platform を読めません: %q", p)
	}

	return p, nil
}

// present は、img の名前のイメージが在り、入力のハッシュと OS・アーキテクチャが要求に合うかを返します。docker が
// no such image と答えたときだけ無いとし、ほかの失敗は errDaemon にする。
func present(ctx context.Context, img image, d deps) (bool, error) {
	r, err := toolrun.Run(d.tool(ctx, "", runEnv(d.environ()), stepInspect, img.ref()))
	if err != nil {
		return false, err
	}
	if r.Code != 0 {
		if noSuchImage(r.Combined) {
			return false, nil
		}

		return false, xerrors.Wrap(errDaemon, strings.TrimSpace(r.Combined))
	}
	platform, raw, _ := strings.Cut(strings.TrimSpace(r.Stdout), " ")
	var labels map[string]string
	if err := json.Unmarshal([]byte(raw), &labels); err != nil {
		return false, xerrors.Wrapf(errDaemon, "イメージの label を読めません: %q", r.Stdout)
	}

	return labels[keyLabel] == img.key && strings.HasPrefix(img.platform+"/", platform+"/"), nil
}

func noSuchImage(out string) bool { return strings.Contains(strings.ToLower(out), "no such image") }

// buildArgs は、img を tag の名前で組む docker build の引数です。secret は、値の在るものだけを環境変数の名前で渡す。
func (i image) buildArgs(tag string, environ []string) []string {
	args := []string{"--platform=" + i.platform, "--target=" + i.target, "--label=" + keyLabel + "=" + i.key, "--tag=" + tag}
	for _, s := range i.secrets {
		if lookupEnv(environ, s.env) != "" {
			args = append(args, "--secret=id="+s.id+",env="+s.env)
		}
	}

	return args
}

// buildCommand は、img の文脈を標準入力で渡して組むコマンドです。
func (i image) buildCommand(ctx context.Context, d deps, operands []string) (*exec.Cmd, error) {
	if ctx.Err() != nil {
		return nil, errInterrupted
	}
	env := d.environ()
	if len(i.secrets) == 0 {
		env = runEnv(env)
	}
	cmd := d.tool(ctx, "", env, stepBuild, operands...)
	cmd.Stdin = bytes.NewReader(i.context)

	return cmd, nil
}

// ensureImage は、img が無ければ組み立ての錠を取って組みます。組み立てが落ちれば、出力を stderr へ出し、組み立ての終了コードを
// 返す。ただし、その時に同じ入力のイメージが在れば成功とする。
//
// 錠を置くのは、同じ名前のイメージを同時に書き出すと、後の側が「already exists」で落ちるためである。錠の fd は組み立ての
// 子にも継がせ、この process だけが先に落ちても、子が生きている間は錠が残るようにする。
func ensureImage(ctx context.Context, st store, img image, d deps) (int, error) {
	if ok, err := present(ctx, img, d); err != nil || ok {
		return 0, err
	}
	lock, err := acquireLock(ctx, st.path(img, ".build"), syscall.LOCK_EX, d)
	if err != nil {
		return 0, err
	}
	defer releaseLock(lock)
	if ok, err := present(ctx, img, d); err != nil || ok {
		return 0, err
	}
	cmd, err := img.buildCommand(ctx, d, img.buildArgs(img.ref(), d.environ()))
	if err != nil {
		return 0, err
	}
	cmd.ExtraFiles = []*os.File{lock}
	r, err := toolrun.Run(cmd)
	if ctx.Err() != nil {
		return 0, errInterrupted
	}
	if err != nil {
		return 0, err
	}
	if r.Code != 0 {
		fmt.Fprint(d.stderr, r.Combined)
	}
	ok, err := present(ctx, img, d)
	switch {
	case ok:
		return 0, nil
	case r.Code != 0:
		// 錠の届かない相手（別の利用者など）が同じ名前を書き出していたら在る。無ければ、組み立ての失敗をそのまま返す。
		return r.Code, nil
	case err != nil:
		return 0, err
	}

	return 0, xerrors.Wrap(errImage, img.ref())
}

func command(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
	var args []string
	switch step {
	case stepPlatform:
		args = []string{"version", "--format={{.Server.Os}}/{{.Server.Arch}}"}
	case stepInspect:
		args = append([]string{"image", "inspect", "--format={{.Os}}/{{.Architecture}} {{json .Config.Labels}}", "--"}, operands...)
	case stepRemove:
		args = append([]string{"image", "rm", "--"}, operands...)
	case stepBuild:
		args = append(append([]string{"build", "--load", "--progress=plain", "--file=" + contextDockerfile}, operands...), "-")
	default:
		panic(fmt.Sprintf("compose-run: 知らない段 %q", step))
	}
	cmd := exec.CommandContext(ctx, "docker", args...) //nolint:gosec // 起動するのは docker の決めた段に固定し、値は = の後ろか境の後ろにだけ置く
	cmd.Dir, cmd.Env = dir, env
	// 中断では SIGKILL ではなく SIGTERM を送り、docker が自分の子を止めてから終われるようにする。
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace

	return cmd
}

// lookupEnv は、environ の name の値です。同じ名前が重なれば、起動した process と同じく最後を採る。
func lookupEnv(environ []string, name string) string {
	var out string
	for _, kv := range environ {
		if n, v, _ := strings.Cut(kv, "="); n == name {
			out = v
		}
	}

	return out
}
