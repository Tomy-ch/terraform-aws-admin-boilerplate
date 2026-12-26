package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_readService(t *testing.T) {
	t.Parallel()

	t.Run("service の Dockerfile・target・secret を読む", func(t *testing.T) {
		t.Parallel()

		got, err := readService([]byte(testCompose), "go_tool_runner")

		require.NoError(t, err)
		assert.Equal(t, buildSpec{dockerfile: "docker/Dockerfile", target: "go_tools", secrets: []secret{{id: "github_token", env: "GITHUB_TOKEN"}}}, got)
	})

	for name, tt := range map[string]struct{ from, to string }{
		"service が無い":         {from: "  go_tool_runner:", to: "  other:"},
		"image を名乗る":          {from: "    pull_policy: build", to: "    image: x\n    pull_policy: build"},
		"platform を持つ":        {from: "    pull_policy: build", to: "    platform: linux/amd64\n    pull_policy: build"},
		"extends を持つ":         {from: "    pull_policy: build", to: "    extends: {service: x}\n    pull_policy: build"},
		"pull_policy が無い":     {from: "    pull_policy: build\n", to: ""},
		"context が在る場所を指す":    {from: "./tmp/run-via-make", to: "."},
		"build に知らない鍵が在る":     {from: "      target:", to: "      args: {A: b}\n      target:"},
		"target が無い":          {from: "      target: go_tools\n", to: ""},
		"dockerfile が木の外を指す":  {from: "docker/Dockerfile", to: "../Dockerfile"},
		"secret の宣言が無い":       {from: "secrets:\n  github_token:\n    environment: GITHUB_TOKEN\n", to: ""},
		"secret をファイルから読む":    {from: "environment: GITHUB_TOKEN", to: "file: ./t"},
		"YAML として読めない":        {from: "services:", to: "services: ["},
		"build が mapping でない": {from: "    build:\n      context: ./tmp/run-via-make\n      dockerfile: docker/Dockerfile\n      target: go_tools\n      secrets: [github_token]\n", to: "    build: .\n"},
	} {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()
			require.Contains(t, testCompose, tt.from, "fixture の置き換え元が無い")

			_, err := readService([]byte(strings.Replace(testCompose, tt.from, tt.to, 1)), "go_tool_runner")

			require.ErrorIs(t, err, errCompose)
		})
	}
}

func Test_dockerfileInputs(t *testing.T) {
	t.Parallel()

	const head = "FROM a:1 AS t\n"
	for name, tt := range map[string]struct {
		body string
		want []string
	}{
		"全部の段の COPY を、重なりを除いて名前の順に返す": {body: "FROM a:1 AS x\nCOPY b a ./\n" + head + "COPY a c/d.txt /x/\n", want: []string{"a", "b", "c/d.txt"}},
		"先に宣言した段からの COPY は入力でない":      {body: "FROM a:1 AS x\nCOPY a ./\n" + head + "COPY --from=x /out/ /bin/\n", want: []string{"a"}},
		"継続行の間の注記と空行を読み飛ばす":           {body: head + "COPY a \\\n  # 注記\n\n  b ./\nENV A=1 \\\n  # COPY z ./\n  B=2\n", want: []string{"a", "b"}},
		"小文字の命令と CRLF を読む":            {body: strings.ReplaceAll(head+"copy a ./\n", "\n", "\r\n"), want: []string{"a"}},
		"secret の mount を読む":          {body: head + "COPY a ./\nRUN --mount=type=secret,id=tok true\n", want: []string{"a"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := dockerfileInputs([]byte(tt.body), "t")

			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	for name, body := range map[string]string{
		"文脈から写すファイルが0件": head + "RUN true\n",
		"空の Dockerfile": "",
		"target の段が無い":  "FROM a:1 AS other\nCOPY a ./\n",
		"段の名前が無い":       "FROM a:1\nCOPY a ./\n",
		"FROM に変数":      "FROM $BASE AS t\nCOPY a ./\n",
		"FROM に option": "FROM --platform=linux/amd64 a:1 AS t\nCOPY a ./\n",
		"ADD":           head + "COPY a ./\nADD b ./\n",
		"ONBUILD":       head + "COPY a ./\nONBUILD COPY b ./\n",
		"COPY に変数":      head + "COPY $A ./\n",
		"COPY に glob":   head + "COPY *.toml ./\n",
		"COPY に文脈の全体":   head + "COPY . ./\n",
		"COPY に末尾の / の付いたディレクトリ": head + "COPY a/ ./\n",
		"COPY に木の外":                 head + "COPY ../a ./\n",
		"COPY に絶対パス":                head + "COPY /a ./\n",
		"COPY の JSON の形":            head + "COPY [\"a\", \"./\"]\n",
		"COPY に --from のほかの option": head + "COPY --chown=1 a ./\n",
		"COPY の元が無い":                head + "COPY a\n",
		"外のイメージからの COPY":            head + "COPY a ./\nCOPY --from=b:1 /x /y\n",
		"後で宣言する段からの COPY":           head + "COPY a ./\nCOPY --from=z /x /y\nFROM a:1 AS z\n",
		"COPY の heredoc":            head + "COPY a ./\nCOPY <<E /x\nb\nE\n",
		"RUN の heredoc":             head + "COPY a ./\nRUN <<E\ntrue\nE\n",
		"bind の mount":              head + "COPY a ./\nRUN --mount=type=bind,target=/x true\n",
		"cache の mount":             head + "COPY a ./\nRUN --mount=type=cache,target=/x true\n",
		"継続行の先の bind の mount":       head + "COPY a ./\nRUN --mount=type=secret,id=tok \\\n  --mount=type=bind,target=/x true\n",
		"secret の mount に余分な指定":     head + "COPY a ./\nRUN --mount=type=secret,id=tok,target=/x true\n",
		"RUN の --network":           head + "COPY a ./\nRUN --network=host true\n",
		"syntax の指示":                "# syntax=docker/dockerfile:1\n" + head + "COPY a ./\n",
		"escape の指示":                "#escape=`\n" + head + "COPY a ./\n",
		"継続の途中で終わる":                 head + "COPY a ./ \\\n",
		"読んだ数と字面の COPY の数が違う":       head + "COPY a ./\nRUN echo \\\n  COPY b\n",
	} {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()

			_, err := dockerfileInputs([]byte(body), "t")

			require.ErrorIs(t, err, errDockerfile)
		})
	}
}

func Test_readInputs(t *testing.T) {
	t.Parallel()

	t.Run("中身と実行ビットを読む", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		write(t, root, "d/a", "x")
		write(t, root, "b", "y")
		require.NoError(t, os.Chmod(filepath.Join(root, "b"), 0o700))

		got, err := readInputs(root, []string{"d/a", "b"})

		require.NoError(t, err)
		assert.Equal(t, []inputFile{{name: "d/a", body: []byte("x")}, {name: "b", exec: true, body: []byte("y")}}, got)
	})

	for name, target := range map[string]string{
		"無いファイル":            "missing",
		"ディレクトリ":            "d",
		"symlink":           "link",
		"symlink のディレクトリの先": "dlink/a",
	} {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			write(t, root, "d/a", "x")
			require.NoError(t, os.Symlink("d/a", filepath.Join(root, "link")))
			require.NoError(t, os.Symlink("d", filepath.Join(root, "dlink")))

			_, err := readInputs(root, []string{target})

			require.ErrorIs(t, err, errInput)
		})
	}
}

func Test_refuseIgnore(t *testing.T) {
	t.Parallel()
	require.NoError(t, refuseIgnore(t.TempDir(), "docker/Dockerfile"))

	for _, name := range []string{".dockerignore", "docker/Dockerfile.dockerignore"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			write(t, root, name, "x")

			require.ErrorIs(t, refuseIgnore(root, "docker/Dockerfile"), errInput)
		})
	}
}

func Test_imageKey(t *testing.T) {
	t.Parallel()

	files := func() []inputFile { return []inputFile{{name: "a", body: []byte("x")}, {name: "b", body: []byte("y")}} }
	base := imageKey("linux/arm64", "t", []byte("FROM"), files())
	assert.Regexp(t, `^[0-9a-f]{64}$`, base)
	assert.Equal(t, base, imageKey("linux/arm64", "t", []byte("FROM"), files()), "同じ入力なら同じ名前")

	mode, body, name, moved := files(), files(), files(), files()
	mode[0].exec = true
	body[0].body = []byte("z")
	name[0].name = "c"
	moved[0].body, moved[1].body = []byte("xb"), nil
	for what, got := range map[string]string{
		"platform":   imageKey("linux/amd64", "t", []byte("FROM"), files()),
		"target":     imageKey("linux/arm64", "u", []byte("FROM"), files()),
		"Dockerfile": imageKey("linux/arm64", "t", []byte("FROM "), files()),
		"実行ビット":      imageKey("linux/arm64", "t", []byte("FROM"), mode),
		"中身":         imageKey("linux/arm64", "t", []byte("FROM"), body),
		"パス":         imageKey("linux/arm64", "t", []byte("FROM"), name),
		"欄の境目":       imageKey("linux/arm64", "t", []byte("FROM"), moved),
		"ファイルの数":     imageKey("linux/arm64", "t", []byte("FROM"), files()[:1]),
	} {
		assert.NotEqual(t, base, got, "%s が変われば名前も変わる", what)
	}
}

func Test_contextTar(t *testing.T) {
	t.Parallel()

	raw, err := contextTar([]byte("FROM"), []inputFile{{name: "d/a", body: []byte("x")}, {name: "b", exec: true, body: []byte("y")}})
	require.NoError(t, err)

	type entry struct {
		name, body string
		mode, time int64
		uid        int
	}
	var got []entry
	for r := tar.NewReader(bytes.NewReader(raw)); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		body, err := io.ReadAll(r)
		require.NoError(t, err)
		got = append(got, entry{name: h.Name, body: string(body), mode: h.Mode, time: h.ModTime.Unix(), uid: h.Uid})
	}
	assert.Equal(t, []entry{{name: "Dockerfile", body: "FROM", mode: 0o644}, {name: "d/a", body: "x", mode: 0o644}, {name: "b", body: "y", mode: 0o755}}, got)
}

func Test_plainFile(t *testing.T) {
	t.Parallel()

	for _, ok := range []string{"a", "d/a.toml", ".x", "a-b_c"} {
		assert.True(t, plainFile(ok), ok)
	}
	for _, bad := range []string{"", ".", "..", "../a", "/a", "a/", "./a", "a//b", "a/../b", "*", "$A", "a b", "-x"} {
		assert.False(t, plainFile(bad), bad)
	}
}

func Test_instructions(t *testing.T) {
	t.Parallel()

	got, err := instructions([]byte("# 注記\n\nRUN a \\  \n# 間\n  b\nUSER 1"))

	require.NoError(t, err)
	assert.Equal(t, [][]string{{"RUN", "a", "b"}, {"USER", "1"}}, got)
}

func Test_stageName(t *testing.T) {
	t.Parallel()

	got, err := stageName([]string{"a:1", "as", "x_1"})
	require.NoError(t, err)
	assert.Equal(t, "x_1", got)

	_, err = stageName([]string{"a:1", "AS", "X"})
	require.ErrorIs(t, err, errDockerfile, "イメージの名前に使えない段の名前")
}

func Test_copySources(t *testing.T) {
	t.Parallel()

	got, err := copySources([]string{"a", "b", "./"}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, got)

	_, err = copySources([]string{"Dockerfile", "./"}, nil)
	require.ErrorIs(t, err, errDockerfile, "文脈の Dockerfile と名前がぶつかる")
	_, err = copySources([]string{"--from=x", "/a"}, map[string]bool{"x": true})
	require.ErrorIs(t, err, errDockerfile)
	_, err = copySources(nil, nil)
	require.ErrorIs(t, err, errDockerfile)
}

func Test_readOne(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "a", "x")
	r, err := os.OpenRoot(root)
	require.NoError(t, err)
	defer func() { _ = r.Close() }()

	got, err := readOne(r, "a")
	require.NoError(t, err)
	assert.Equal(t, inputFile{name: "a", body: []byte("x")}, got)
	_, err = readOne(r, "../a")
	require.ErrorIs(t, err, errInput)
}
