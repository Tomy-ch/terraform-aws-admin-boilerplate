package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"scripts/lib/xerrors"
)

const (
	composeFile = "docker-compose.yaml"
	// noContext は、compose を直に打ったときの組み立ての文脈です。在らない場所を指し、compose だけでは組めなくする。
	noContext         = "./tmp/run-via-make"
	contextDockerfile = "Dockerfile"
	// keyVersion は、ハッシュの作り方の版です。作り方か文脈の形を変えたら上げる。
	keyVersion = "tool-image/1"
)

var (
	errCompose    = xerrors.New("docker-compose.yaml の service が、イメージを共有できる形ではありません")
	errDockerfile = xerrors.New("Dockerfile に、組み立ての入力を読み取れない書き方が在ります")
	errInput      = xerrors.New("組み立ての入力を読めません")

	targetName = regexp.MustCompile(`^[a-z][a-z0-9_-]*$`)
	secretName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)
	// directive は、frontend を替えるか、行の継続の読みを替える、Dockerfile の指示の注記です。
	directive = regexp.MustCompile(`(?i)^[ \t]*#[ \t]*(syntax|escape)[ \t]*=`)
	// copyLine は、読み取りとは別に COPY を数えるための字面です。
	copyLine = regexp.MustCompile(`(?im)^[ \t]*COPY[ \t]`)
	// plainPath は、変数・glob・引用を含まない、ファイル1つの相対パスです。
	plainPath = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._/-]*$`)
	secretRun = regexp.MustCompile(`^--mount=type=secret,id=[A-Za-z0-9_]+$`)
)

type secret struct{ id, env string }

// buildSpec は、docker-compose.yaml の service 1つの組み立ての宣言です。
type buildSpec struct {
	dockerfile, target string
	secrets            []secret
}

// readService は、compose の宣言 raw から service の組み立てを読みます。知らない鍵は、組み立ての結果を変えうるのに
// ハッシュに入らないので、読み飛ばさず errCompose にする。
func readService(raw []byte, service string) (buildSpec, error) {
	var file struct {
		Services map[string]struct {
			Image      string    `yaml:"image"`
			Platform   string    `yaml:"platform"`
			Extends    yaml.Node `yaml:"extends"`
			PullPolicy string    `yaml:"pull_policy"`
			Build      yaml.Node `yaml:"build"`
		} `yaml:"services"`
		Secrets map[string]struct {
			Environment string `yaml:"environment"`
		} `yaml:"secrets"`
	}
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return buildSpec{}, xerrors.Wrapf(errCompose, "%v", err)
	}
	s, ok := file.Services[service]
	if !ok {
		return buildSpec{}, xerrors.Wrapf(errCompose, "service %q が在りません", service)
	}
	if s.Image != "" || s.Platform != "" || !s.Extends.IsZero() || s.PullPolicy != "build" {
		return buildSpec{}, xerrors.Wrapf(errCompose, "%s: image・platform・extends を置かず、pull_policy を build にしてください", service)
	}
	var context string
	var ids []string
	var spec buildSpec
	if err := decodeBuild(s.Build, map[string]any{"context": &context, "dockerfile": &spec.dockerfile, "target": &spec.target, "secrets": &ids}); err != nil {
		return buildSpec{}, xerrors.Wrap(err, service)
	}
	if context != noContext {
		return buildSpec{}, xerrors.Wrapf(errCompose, "%s: build の context を %s にしてください", service, noContext)
	}
	if !plainFile(spec.dockerfile) || !targetName.MatchString(spec.target) {
		return buildSpec{}, xerrors.Wrapf(errCompose, "%s: build の dockerfile か target が読めません", service)
	}
	for _, id := range ids {
		env := file.Secrets[id].Environment
		if !secretName.MatchString(id) || !secretName.MatchString(env) {
			return buildSpec{}, xerrors.Wrapf(errCompose, "%s: secret %q の環境変数の名前を読めません", service, id)
		}
		spec.secrets = append(spec.secrets, secret{id: id, env: env})
	}

	return spec, nil
}

// decodeBuild は、build の鍵ごとの値を into の宛先へ読みます。into に無い鍵は errCompose にする。
func decodeBuild(node yaml.Node, into map[string]any) error {
	var build map[string]yaml.Node
	if err := node.Decode(&build); err != nil || len(build) == 0 {
		return xerrors.Wrap(errCompose, "build が mapping ではありません")
	}
	for key, value := range build {
		dst, ok := into[key]
		if !ok {
			return xerrors.Wrapf(errCompose, "build の %s は読めません", key)
		}
		if err := value.Decode(dst); err != nil {
			return xerrors.Wrapf(errCompose, "build の %s: %v", key, err)
		}
	}

	return nil
}

// plainFile は、p がリポジトリの中のファイル1つを、変数・glob・.. なしで指すかを返します。
func plainFile(p string) bool {
	return plainPath.MatchString(p) && path.Clean(p) == p && p != "." && p != ".." && !strings.HasPrefix(p, "../")
}

// dockerfileInputs は、Dockerfile の全部の段が文脈から写すファイルのパスを、名前の順に返します。target の段が在ることも
// 確かめる。
//
// 読める書き方は、ファイルを名指す COPY、先に宣言した段からの COPY --from、secret の mount に限る。文脈をハッシュに
// 入れたファイルだけに絞っても、「在れば使う」形の mount や、文脈の外から取る ADD は落ちないので、ここで落とす。
func dockerfileInputs(raw []byte, target string) ([]string, error) {
	lines, err := instructions(raw)
	if err != nil {
		return nil, err
	}
	stages := map[string]bool{}
	var inputs []string
	copies := 0
	for _, words := range lines {
		op, args := strings.ToUpper(words[0]), words[1:]
		if strings.Contains(strings.Join(args, " "), "<<") {
			return nil, xerrors.Wrapf(errDockerfile, "heredoc: %s", strings.Join(words, " "))
		}
		switch op {
		case "FROM":
			name, err := stageName(args)
			if err != nil {
				return nil, err
			}
			stages[name] = true
		case "COPY":
			copies++
			files, err := copySources(args, stages)
			if err != nil {
				return nil, err
			}
			inputs = append(inputs, files...)
		case "RUN":
			if err := checkRun(args); err != nil {
				return nil, err
			}
		case "ARG", "ENV", "SHELL", "WORKDIR", "USER", "ENTRYPOINT", "CMD", "LABEL":
		default:
			return nil, xerrors.Wrapf(errDockerfile, "%s", op)
		}
	}
	if n := len(copyLine.FindAll(raw, -1)); n != copies {
		return nil, xerrors.Wrapf(errDockerfile, "COPY を %d 件読みましたが、字面では %d 件です", copies, n)
	}
	if !stages[target] {
		return nil, xerrors.Wrapf(errDockerfile, "段 %s が在りません", target)
	}
	if len(inputs) == 0 {
		return nil, xerrors.Wrap(errDockerfile, "文脈から写すファイルが0件です")
	}
	slices.Sort(inputs)

	return slices.Compact(inputs), nil
}

// checkRun は、RUN の先頭の option が secret の mount だけかを確かめます。
func checkRun(args []string) error {
	for _, a := range args {
		if !strings.HasPrefix(a, "--") {
			return nil
		}
		if !secretRun.MatchString(a) {
			return xerrors.Wrapf(errDockerfile, "RUN %s", a)
		}
	}

	return nil
}

// instructions は、Dockerfile を、行の継続を繋いだ命令ごとの語の並びに分けます。BuildKit は継続行を空白を足さずに繋ぐので、
// 同じ繋ぎ方をする（足すと、行をまたいで割った --mount が option に見えない）。
func instructions(raw []byte) ([][]string, error) {
	var out [][]string
	var cur strings.Builder
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimRight(line, "\r\n")
		if directive.MatchString(line) {
			return nil, xerrors.Wrapf(errDockerfile, "%s", strings.TrimSpace(line))
		}
		if t := strings.TrimSpace(line); t == "" || t[0] == '#' {
			continue
		}
		body, more := strings.CutSuffix(strings.TrimRight(line, " \t"), `\`)
		if strings.HasSuffix(body, `\`) {
			return nil, xerrors.Wrapf(errDockerfile, "行末の \\\\ は継続に読めません: %s", strings.TrimSpace(line))
		}
		cur.WriteString(body)
		if more {
			continue
		}
		if words := strings.Fields(cur.String()); len(words) > 0 {
			out = append(out, words)
		}
		cur.Reset()
	}
	if strings.TrimSpace(cur.String()) != "" {
		return nil, xerrors.Wrap(errDockerfile, "行の継続の途中で終わっています")
	}

	return out, nil
}

// stageName は、FROM <イメージ> AS <段> の段の名前を返します。
func stageName(args []string) (string, error) {
	if len(args) != 3 || !strings.EqualFold(args[1], "AS") || strings.HasPrefix(args[0], "--") || strings.Contains(args[0], "$") || !targetName.MatchString(args[2]) {
		return "", xerrors.Wrapf(errDockerfile, "FROM %s（FROM <イメージ> AS <段> の形だけを読む）", strings.Join(args, " "))
	}

	return args[2], nil
}

// copySources は、COPY の引数 args が文脈から写すファイルを返します。先に宣言した段から写すものは空です。
func copySources(args []string, stages map[string]bool) ([]string, error) {
	bad := func() ([]string, error) {
		return nil, xerrors.Wrapf(errDockerfile, "COPY %s（ファイルを名指す形か、先に宣言した段からの --from だけを読む）", strings.Join(args, " "))
	}
	if len(args) == 0 {
		return bad()
	}
	if from, ok := strings.CutPrefix(args[0], "--from="); ok {
		if !stages[from] || len(args) < 3 || strings.HasPrefix(args[1], "--") {
			return bad()
		}

		return nil, nil
	}
	if len(args) < 2 {
		return bad()
	}
	srcs := args[:len(args)-1]
	for _, s := range srcs {
		if !plainFile(s) || s == contextDockerfile {
			return bad()
		}
	}

	return srcs, nil
}

type inputFile struct {
	name string
	exec bool
	body []byte
}

// readInputs は、root の下の names を読みます。symlink と、ファイルでないものは errInput です。
func readInputs(root string, names []string) ([]inputFile, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, xerrors.Wrapf(errInput, "%v", err)
	}
	defer func() { _ = r.Close() }()
	files := make([]inputFile, 0, len(names))
	for _, name := range names {
		for dir := name; dir != "."; dir = path.Dir(dir) {
			info, err := r.Lstat(filepath.FromSlash(dir))
			if err != nil {
				return nil, xerrors.Wrapf(errInput, "%v", err)
			}
			if (dir == name && !info.Mode().IsRegular()) || (dir != name && !info.IsDir()) {
				return nil, xerrors.Wrapf(errInput, "%s がファイルではありません", dir)
			}
		}
		f, err := readOne(r, name)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}

	return files, nil
}

func readOne(r *os.Root, name string) (inputFile, error) {
	f, err := r.Open(filepath.FromSlash(name))
	if err != nil {
		return inputFile{}, xerrors.Wrapf(errInput, "%v", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return inputFile{}, xerrors.Wrapf(errInput, "%v", err)
	}
	body, err := io.ReadAll(f)
	if err != nil {
		return inputFile{}, xerrors.Wrapf(errInput, "%v", err)
	}

	return inputFile{name: name, exec: info.Mode().Perm()&0o111 != 0, body: body}, nil
}

// refuseIgnore は、組み立ての文脈を黙って削る .dockerignore が在れば errInput を返します。
func refuseIgnore(root, dockerfile string) error {
	for _, name := range []string{".dockerignore", dockerfile + ".dockerignore"} {
		_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
		if err == nil {
			return xerrors.Wrapf(errInput, "%s が在ります。CI の組み立てとここの組み立てで、写るファイルが変わります", name)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return xerrors.Wrapf(errInput, "%v", err)
		}
	}

	return nil
}

// imageKey は、組み立ての入力のハッシュです。secret は宣言だけを入れ、値を入れない。欄の境目を長さで分け、隣の欄との取り違えを防ぐ。
func imageKey(platform string, spec buildSpec, dockerfile []byte, files []inputFile) string {
	h := sha256.New()
	field := func(b []byte) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(b)))
		h.Write(n[:])
		h.Write(b)
	}
	for _, s := range []string{keyVersion, platform, spec.target, strconv.Itoa(len(spec.secrets))} {
		field([]byte(s))
	}
	for _, s := range spec.secrets {
		field([]byte(s.id))
		field([]byte(s.env))
	}
	field(dockerfile)
	for _, f := range files {
		field([]byte(f.name))
		field(strconv.AppendBool(nil, f.exec))
		field(f.body)
	}

	return hex.EncodeToString(h.Sum(nil))
}

// contextTar は、Dockerfile と files だけを持つ、組み立ての文脈の tar です。時刻と所有者は固定する。
func contextTar(dockerfile []byte, files []inputFile) ([]byte, error) {
	var buf bytes.Buffer
	w := tar.NewWriter(&buf)
	for _, f := range append([]inputFile{{name: contextDockerfile, body: dockerfile}}, files...) {
		mode := int64(0o644)
		if f.exec {
			mode = 0o755
		}
		h := &tar.Header{Typeflag: tar.TypeReg, Name: f.name, Mode: mode, Size: int64(len(f.body)), ModTime: time.Unix(0, 0), Format: tar.FormatPAX}
		if err := w.WriteHeader(h); err != nil {
			return nil, xerrors.Wrapf(errInput, "%v", err)
		}
		if _, err := w.Write(f.body); err != nil {
			return nil, xerrors.Wrapf(errInput, "%v", err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, xerrors.Wrapf(errInput, "%v", err)
	}

	return buf.Bytes(), nil
}
