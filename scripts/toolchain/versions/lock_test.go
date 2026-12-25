package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/misetoml"
	"scripts/lib/toolrun"
	"scripts/lib/toolrun/tooltest"
	"scripts/lib/xerrors"
)

const lockMise = `min_version = "2026.12.6"

[tools]
actionlint = "1.7.12"
"aqua:aws/aws-cli" = "2.36.40"
"github:terraform-linters/tflint-ruleset-aws" = "0.50.0"
"go:golang.org/x/vuln/cmd/govulncheck" = "1.10.0"
"npm:markdownlint-cli2" = "0.24.1"

[settings]
disable_tools = ["npm:markdownlint-cli2"]
lockfile_platforms = ["linux-x64"]
`

// lockMiseVersionOut は、lockMise の min_version と同じ版の mise の `mise --version` の stdout。
const lockMiseVersionOut = "2026.12.6 linux-x64 (2026-12-10)\n"

const lockSound = `lockfile_version = 3

[[tools.actionlint]]
version = "1.7.12"
backend = "aqua:rhysd/actionlint"

[tools.actionlint."platforms.linux-x64"]
checksum = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
url = "https://github.com/rhysd/actionlint/releases/download/v1.7.12/actionlint_1.7.12_linux_amd64.tar.gz"

[[tools."aqua:aws/aws-cli"]]
version = "2.36.40"
backend = "aqua:aws/aws-cli"

[tools."aqua:aws/aws-cli"."platforms.linux-x64"]
url = "https://awscli.amazonaws.com/awscli-exe-linux-x86_64-2.36.40.zip"

[[tools."github:terraform-linters/tflint-ruleset-aws"]]
version = "0.50.0"
backend = "github:terraform-linters/tflint-ruleset-aws"

[tools."github:terraform-linters/tflint-ruleset-aws"."platforms.linux-x64"]
checksum = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
url = "https://github.com/terraform-linters/tflint-ruleset-aws/releases/download/v0.50.0/tflint-ruleset-aws_linux_amd64.zip"

[[tools."go:golang.org/x/vuln/cmd/govulncheck"]]
version = "1.10.0"
backend = "go:golang.org/x/vuln/cmd/govulncheck"
`

// 孤児の検査が、フィクスチャに無い本番用の表の項目を名指さないように専用の表を使う。
var lockTables = sourceTables{
	short:        map[string]string{"actionlint": "aqua:rhysd/actionlint"},
	dist:         map[string]distSource{"aqua:aws/aws-cli": {"awscli.amazonaws.com", []string{"/awscli-exe-"}}},
	unverified:   map[string]string{"aqua:aws/aws-cli": "配布元が照合値を公開しない"},
	githubOwners: map[string]string{"terraform-linters": "x"},
}

// lock が空なら mise.lock を置かない。
func lockRepo(t *testing.T, mise, lock string) string {
	t.Helper()
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, miseFile), []byte(mise), 0o600))
	if lock != "" {
		require.NoError(t, os.WriteFile(filepath.Join(root, misetoml.LockFile), []byte(lock), 0o600))
	}

	return root
}

const pyLockMise = `[tools]
python = "3.14.10"
"aqua:astral-sh/uv" = "0.13.13"
"pypi:graphifyy" = "0.9.130"

[settings]
disable_tools = ["pypi:graphifyy"]
lockfile_platforms = ["linux-x64", "macos-arm64"]
`

const pyLockSound = `lockfile_version = 3

[[tools."aqua:astral-sh/uv"]]
version = "0.13.13"
backend = "aqua:astral-sh/uv"
specifiers = ["0.13.13"]

[tools."aqua:astral-sh/uv"."platforms.linux-x64"]
checksum = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
url = "https://github.com/astral-sh/uv/releases/download/0.13.13/uv-x86_64-unknown-linux-gnu.tar.gz"
url_api = "https://api.github.com/repos/astral-sh/uv/releases/assets/1"
provenance = "github-attestations"

[tools."aqua:astral-sh/uv"."platforms.macos-arm64"]
checksum = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
url = "https://github.com/astral-sh/uv/releases/download/0.13.13/uv-aarch64-apple-darwin.tar.gz"
url_api = "https://api.github.com/repos/astral-sh/uv/releases/assets/2"
provenance = "github-attestations"

[[tools.python]]
version = "3.14.10"
backend = "core:python"
specifiers = ["3.14.10"]

[tools.python."platforms.linux-x64"]
checksum = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
url = "https://github.com/astral-sh/python-build-standalone/releases/download/20261201/cpython-3.14.10+20261201-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz"
provenance = "github-attestations"

[tools.python."platforms.macos-arm64"]
checksum = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
url = "https://github.com/astral-sh/python-build-standalone/releases/download/20261201/cpython-3.14.10+20261201-aarch64-apple-darwin-install_only_stripped.tar.gz"
provenance = "github-attestations"
`

// pyLockTables は、pyLockMise と pyLockSound に当てる表。core:python の行はリポジトリの表から取り、その配布元の
// 定義そのものを検める。
var pyLockTables = sourceTables{
	short: map[string]string{"python": shortBackends["python"]},
	dist:  map[string]distSource{"core:python": distSources["core:python"]},
}

func Test_command(t *testing.T) {
	t.Parallel()

	t.Run("lock の段は道具を境の後ろに置いて mise lock を組む", func(t *testing.T) {
		t.Parallel()
		c := command(context.Background(), "/x", []string{"A=1"}, stepMiseLock, "go", "aqua:o/r")
		assert.Equal(t, []string{"mise", "lock", "--", "go", "aqua:o/r"}, c.Args)
		assert.Equal(t, "/x", c.Dir)
		assert.Equal(t, []string{"A=1"}, c.Env)
	})

	t.Run("版の段は mise --version を組む", func(t *testing.T) {
		t.Parallel()
		c := command(context.Background(), "/x", []string{"A=1"}, stepMiseVersion)
		assert.Equal(t, []string{"mise", "--version"}, c.Args)
		assert.Equal(t, "/x", c.Dir)
		assert.Equal(t, []string{"A=1"}, c.Env)
	})
}

func Test_declaredMise(t *testing.T) {
	t.Parallel()

	t.Run("最上位の min_version を返す", func(t *testing.T) {
		t.Parallel()
		got, err := declaredMise([]byte(lockMise))
		require.NoError(t, err)
		assert.Equal(t, "2026.12.6", got)
	})

	t.Run("min_version が無ければ errShape", func(t *testing.T) {
		t.Parallel()
		_, err := declaredMise([]byte("[tools]\ngo = \"1\"\n"))
		require.ErrorIs(t, err, errShape)
	})

	t.Run("解釈できない min_version は misetoml の誤りを返す", func(t *testing.T) {
		t.Parallel()
		_, err := declaredMise([]byte("min_version = \"\"\n[tools]\ngo = \"1\"\n"))
		require.ErrorIs(t, err, misetoml.ErrInvalidMinVersion)
	})

	for _, v := range []string{"2026.12", "2026.12.6-rc.1", "v2026.12.6", "2026.12.6.1"} {
		t.Run("x.y.z でない min_version は errShape: "+v, func(t *testing.T) {
			t.Parallel()
			_, err := declaredMise([]byte("min_version = \"" + v + "\"\n[tools]\ngo = \"1\"\n"))
			require.ErrorIs(t, err, errShape)
		})
	}
}

func Test_checkMiseVersion(t *testing.T) {
	t.Parallel()

	const want = "2026.12.6"
	tests := []struct {
		name, out, errOut, rc string
		ok                    bool
	}{
		{"版の後ろに続く情報は見ない", "2026.12.6 macos-arm64 (2026-12-10)\n", "", "", true},
		{"stderr の警告があっても stdout の版で照らす", "2026.12.6 linux-x64\n", "warn: 2026.12.14\n", "", true},
		{"新しい版", "2026.12.14 macos-arm64 (2026-12-19)\n", "", "", false},
		{"古い版", "2026.11.7 linux-x64\n", "", "", false},
		{"先頭が同じだけの版", "2026.12.60 linux-x64\n", "", "", false},
		{"pre-release の版", "2026.12.6-rc.1 linux-x64\n", "", "", false},
		{"stderr にだけ版がある", "", "2026.12.6 linux-x64\n", "", false},
		{"出力が空", "", "", "", false},
		{"先頭の語は同じでも 0 以外で終わる", "2026.12.6 linux-x64\n", "mise.toml の min_version に満たない\n", "1", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := tooltest.New(t)
			f.Set(stepMiseVersion, "out", tt.out)
			if tt.errOut != "" {
				f.Set(stepMiseVersion, "err", tt.errOut)
			}
			if tt.rc != "" {
				f.Set(stepMiseVersion, "rc", tt.rc)
			}

			path, err := checkMiseVersion(f.Tool(), t.TempDir(), nil, want)

			if tt.ok {
				require.NoError(t, err)
				assert.Equal(t, "/bin/sh", path, "照らした起動の実行ファイルを返す")
				return
			}
			require.ErrorIs(t, err, errMiseVersion)
			assert.Contains(t, err.Error(), want, "宣言の版を添える")
			assert.Empty(t, path)
		})
	}

	t.Run("0 以外で終わったときは終了コードを添える", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		f.Set(stepMiseVersion, "rc", "3")

		_, err := checkMiseVersion(f.Tool(), t.TempDir(), nil, want)

		require.ErrorIs(t, err, errMiseVersion)
		assert.Contains(t, err.Error(), "終了コード 3")
	})

	t.Run("違う版のときは実際の版を添える", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		f.Set(stepMiseVersion, "out", "2026.12.14 macos-arm64\n")

		_, err := checkMiseVersion(f.Tool(), t.TempDir(), nil, want)

		require.ErrorIs(t, err, errMiseVersion)
		assert.Contains(t, err.Error(), "2026.12.14")
	})

	t.Run("mise を起動できなければ toolrun.ErrTool", func(t *testing.T) {
		t.Parallel()

		_, err := checkMiseVersion(tooltest.Missing, t.TempDir(), nil, want)

		require.ErrorIs(t, err, toolrun.ErrTool)
	})
}

func Test_lockTools(t *testing.T) {
	t.Parallel()

	t.Run("disable_tools の道具を除き、宣言の順で返す", func(t *testing.T) {
		t.Parallel()

		got, err := lockTools(lockRepo(t, lockMise, ""))

		require.NoError(t, err)
		keys := make([]string, 0, len(got))
		for _, e := range got {
			keys = append(keys, e.Key)
		}
		assert.Equal(t, []string{"actionlint", "aqua:aws/aws-cli", "github:terraform-linters/tflint-ruleset-aws", "go:golang.org/x/vuln/cmd/govulncheck"}, keys)
	})

	t.Run("disable_tools の pypi の道具も除く", func(t *testing.T) {
		t.Parallel()

		got, err := lockTools(lockRepo(t, pyLockMise, ""))

		require.NoError(t, err)
		keys := make([]string, 0, len(got))
		for _, e := range got {
			keys = append(keys, e.Key)
		}
		assert.Equal(t, []string{"python", "aqua:astral-sh/uv"}, keys)
	})

	t.Run("mise.toml を読めなければエラー", func(t *testing.T) {
		t.Parallel()

		_, err := lockTools(t.TempDir())

		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

// fakeLock は、版の段に照らす版を答え、lock が空でなければ mise lock の段で lock を書く台本を返す。
func fakeLock(t *testing.T, lock string) *tooltest.Fake {
	t.Helper()
	f := tooltest.New(t, tooltest.WithPrelude(`if [ "$step" = mise-lock ] && [ -e "$ctl/lock.src" ]; then cp "$ctl/lock.src" ./mise.lock; fi`))
	f.Set(stepMiseVersion, "out", lockMiseVersionOut)
	if lock != "" {
		f.Set("lock", "src", lock)
	}
	return f
}

// setRC は、rc が空でなければ段 step の終了コードを rc にする。
func setRC(f *tooltest.Fake, step, rc string) {
	if rc != "" {
		f.Set(step, "rc", rc)
	}
}

// optionalLock は、start が空なら nil を、そうでなければ start を指すポインタを返す。
func optionalLock(start string) *string {
	if start == "" {
		return nil
	}
	return &start
}

// assertLockFile は、root の lock が want の中身であることを確かめる。want が nil なら lock が無いことを確かめる。
func assertLockFile(t *testing.T, root string, want *string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, misetoml.LockFile))
	if want == nil {
		require.ErrorIs(t, err, os.ErrNotExist)
		return
	}
	require.NoError(t, err)
	assert.Equal(t, *want, string(got))
}

// adjustStep は、fake で組み立てた起動のうち、段が step のものを adjust で書き換える toolFunc を返す。
func adjustStep(fake toolFunc, step string, adjust func(*exec.Cmd)) toolFunc {
	return func(ctx context.Context, dir string, env []string, s string, operands ...string) *exec.Cmd {
		c := fake(ctx, dir, env, s, operands...)
		if s == step {
			adjust(c)
		}
		return c
	}
}

func Test_writeLock(t *testing.T) {
	t.Parallel()

	t.Run("disable_tools を除いた道具を名指して mise lock を起動し、書けた lock を検める", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "")
		f := fakeLock(t, lockSound)

		require.NoError(t, writeLock(root, &bytes.Buffer{}, f.Tool(), lockTables, passVerify))

		assert.Equal(t, []string{"mise-version", "mise-lock actionlint aqua:aws/aws-cli github:terraform-linters/tflint-ruleset-aws go:golang.org/x/vuln/cmd/govulncheck"}, f.Args())
	})

	t.Run("mise lock の出力を out へ流す", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "")
		f := fakeLock(t, lockSound)
		f.Set("mise-lock", "out", "lock を書きました\n")
		var out bytes.Buffer

		require.NoError(t, writeLock(root, &out, f.Tool(), lockTables, passVerify))

		assert.Contains(t, out.String(), "lock を書きました")
	})

	t.Run("書けた lock が宣言と合わなければ errLock", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "")
		f := fakeLock(t, strings.Replace(lockSound, `version = "1.7.12"`, `version = "1.7.11"`, 1))

		require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, f.Tool(), lockTables, passVerify), errLock)
	})

	t.Run("mise lock が 0 以外で終われば errLockFailed で、lock を検めない", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "")
		f := fakeLock(t, "")
		f.Set("mise-lock", "rc", "1")

		require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, f.Tool(), lockTables, passVerify), errLockFailed)
	})

	t.Run("版の段で mise を起動できなければ toolrun.ErrTool で、照合を走らせず root の lock を変えない", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "old\n")
		verify := func(string, io.Writer) error {
			t.Error("mise を起動できないのに署名の照合を走らせた")
			return nil
		}

		require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, tooltest.Missing, lockTables, verify), toolrun.ErrTool)

		got, err := os.ReadFile(filepath.Join(root, misetoml.LockFile))
		require.NoError(t, err)
		assert.Equal(t, "old\n", string(got))
		assert.Empty(t, candidates(t, root))
	})

	t.Run("版を照らせなければ、mise lock も照合も走らせず root の lock を変えない", func(t *testing.T) {
		t.Parallel()
		noMin := strings.Replace(lockMise, "min_version = \"2026.12.6\"\n", "", 1)
		withMin := func(v string) string { return strings.Replace(lockMise, "\"2026.12.6\"", v, 1) }
		tests := []struct {
			name, mise, start, out, rc string
			want                       error
			args                       []string // nil なら mise を1度も起動しない
		}{
			{"新しい版", lockMise, "old\n", "2026.12.14 macos-arm64 (2026-12-19)\n", "", errMiseVersion, []string{"mise-version"}},
			{"古い版", lockMise, "old\n", "2026.11.7 linux-x64\n", "", errMiseVersion, []string{"mise-version"}},
			{"lock が無いまま始めた", lockMise, "", "2026.12.14 macos-arm64\n", "", errMiseVersion, []string{"mise-version"}},
			{"出力が空", lockMise, "old\n", "", "", errMiseVersion, []string{"mise-version"}},
			{"先頭の語は同じでも 0 以外で終わる", lockMise, "old\n", lockMiseVersionOut, "1", errMiseVersion, []string{"mise-version"}},
			{"min_version が無い", noMin, "old\n", lockMiseVersionOut, "", errShape, nil},
			{"min_version が x.y.z でない", withMin(`"2026.12"`), "old\n", lockMiseVersionOut, "", errShape, nil},
			{"min_version を解釈できない", withMin(`""`), "", lockMiseVersionOut, "", misetoml.ErrInvalidMinVersion, nil},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				root := lockRepo(t, tt.mise, tt.start)
				f := fakeLock(t, lockSound)
				f.Set(stepMiseVersion, "out", tt.out)
				setRC(f, stepMiseVersion, tt.rc)
				verify := func(string, io.Writer) error {
					t.Error("版を照らせないのに署名の照合を走らせた")
					return nil
				}

				require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, f.Tool(), lockTables, verify), tt.want)

				assert.Equal(t, tt.args, f.Args(), "mise lock を起動しない")
				assertLockFile(t, root, optionalLock(tt.start))
				assert.Empty(t, candidates(t, root))
			})
		}
	})

	t.Run("照らす版は mise.toml の min_version から読む", func(t *testing.T) {
		t.Parallel()
		mise := strings.Replace(lockMise, "\"2026.12.6\"", "\"2026.12.14\"", 1)

		ok := fakeLock(t, lockSound)
		ok.Set(stepMiseVersion, "out", "2026.12.14 linux-x64\n")
		require.NoError(t, writeLock(lockRepo(t, mise, ""), &bytes.Buffer{}, ok.Tool(), lockTables, passVerify))

		old := fakeLock(t, lockSound)
		require.ErrorIs(t, writeLock(lockRepo(t, mise, ""), &bytes.Buffer{}, old.Tool(), lockTables, passVerify), errMiseVersion)
	})

	t.Run("版の段と lock の段に同じ環境を渡す", func(t *testing.T) {
		t.Parallel()
		f := fakeLock(t, lockSound)
		fake := f.Tool()
		envs := map[string][]string{}
		tool := func(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
			envs[step] = slices.Clone(env)
			return fake(ctx, dir, env, step, operands...)
		}

		require.NoError(t, writeLock(lockRepo(t, lockMise, ""), &bytes.Buffer{}, tool, lockTables, passVerify))

		require.NotEmpty(t, envs[stepMiseLock])
		assert.Equal(t, envs[stepMiseLock], envs[stepMiseVersion])
	})

	t.Run("mise lock の段を起動できなければ toolrun.ErrTool", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "old\n")
		f := fakeLock(t, lockSound)
		tool := adjustStep(f.Tool(), stepMiseLock, func(c *exec.Cmd) { c.Dir = filepath.Join(t.TempDir(), "nonexistent") })

		require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, tool, lockTables, passVerify), toolrun.ErrTool)

		got, err := os.ReadFile(filepath.Join(root, misetoml.LockFile))
		require.NoError(t, err)
		assert.Equal(t, "old\n", string(got))
	})

	t.Run("mise lock は版を照らした実行ファイルで起動する", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "")
		f := fakeLock(t, lockSound)
		tool := adjustStep(f.Tool(), stepMiseLock, func(c *exec.Cmd) {
			c.Path, c.Err = "/nonexistent/other-mise", xerrors.New("2回目の PATH の検索の誤り")
		})

		require.NoError(t, writeLock(root, &bytes.Buffer{}, tool, lockTables, passVerify))

		assert.Equal(t, []string{"mise-version", "mise-lock actionlint aqua:aws/aws-cli github:terraform-linters/tflint-ruleset-aws go:golang.org/x/vuln/cmd/govulncheck"}, f.Args())
	})

	t.Run("lock する道具が0件なら mise を起動せずに errShape", func(t *testing.T) {
		t.Parallel()
		f := fakeLock(t, "")

		require.ErrorIs(t, writeLock(lockRepo(t, "min_version = \"2026.12.6\"\n[tools]\n\"npm:a\" = \"1\"\n[settings]\ndisable_tools = [\"npm:a\"]\n", ""), &bytes.Buffer{}, f.Tool(), lockTables, passVerify), errShape)
		assert.Nil(t, f.Calls())
	})

	t.Run("候補は root の tmp の下の一時ディレクトリで作り、信頼の設定を渡し、通ったら root の lock を置き換えて一時ディレクトリを消す", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "old\n")
		f := tooltest.New(t, tooltest.WithPrelude(`if [ "$step" = mise-version ]; then pwd -P > "$ctl/version-dir"; printf '%s|%s|%s' "$MISE_TRUSTED_CONFIG_PATHS" "$MISE_CEILING_PATHS" "${MISE_USE_VERSIONS_HOST-unset}" > "$ctl/version-env"; else pwd -P > "$ctl/dir"; printf '%s|%s|%s' "$MISE_TRUSTED_CONFIG_PATHS" "$MISE_CEILING_PATHS" "${MISE_USE_VERSIONS_HOST-unset}" > "$ctl/lock-env"; printf '%s' "$MISE_TRUSTED_CONFIG_PATHS" > "$ctl/trusted"; printf '%s' "$MISE_CEILING_PATHS" > "$ctl/ceiling"; (cd "$MISE_TRUSTED_CONFIG_PATHS" && pwd -P) > "$ctl/trusted-real"; (cd "$MISE_CEILING_PATHS" && pwd -P) > "$ctl/ceiling-real"; printf '%s' "${MISE_USE_VERSIONS_HOST-unset}" > "$ctl/versions-host"; cat ./mise.lock > "$ctl/seen"; cp "$ctl/lock.src" ./mise.lock; fi`))
		f.Set(stepMiseVersion, "out", lockMiseVersionOut)
		f.Set("lock", "src", lockSound)
		var verified string
		verify := func(dir string, _ io.Writer) error {
			got, err := os.ReadFile(filepath.Join(dir, misetoml.LockFile))
			require.NoError(t, err)
			verified = string(got)
			return nil
		}

		require.NoError(t, writeLock(root, &bytes.Buffer{}, f.Tool(), lockTables, verify))

		dir := strings.TrimSpace(f.Read("dir"))
		parent, err := filepath.EvalSymlinks(filepath.Join(root, candidateDir))
		require.NoError(t, err)
		assert.Equal(t, parent, filepath.Dir(dir))
		assert.True(t, filepath.IsAbs(f.Read("trusted")), "子の作業ディレクトリから見ても候補を指すよう、絶対パスで渡す")
		assert.Equal(t, dir, strings.TrimSpace(f.Read("trusted-real")), "信頼の設定は候補そのもの")
		assert.True(t, filepath.IsAbs(f.Read("ceiling")))
		assert.Equal(t, parent, strings.TrimSpace(f.Read("ceiling-real")), "設定の探索を候補の親で止め、root の mise.toml を読ませない")
		assert.Equal(t, "0", f.Read("versions-host"), "照合値を mise の版の配信から取らせない")
		assert.Equal(t, "old\n", f.Read("seen"), "既存の lock を写してから mise lock を起動する")
		assert.Equal(t, dir, strings.TrimSpace(f.Read("version-dir")), "版を照らす起動も候補のディレクトリで走らせる")
		assert.Equal(t, f.Read("lock-env"), f.Read("version-env"), "版を照らす起動にも mise lock と同じ環境を渡す")
		assert.Equal(t, lockSound, verified, "照らすのは mise lock が書いた候補")
		got, err := os.ReadFile(filepath.Join(root, misetoml.LockFile))
		require.NoError(t, err)
		assert.Equal(t, lockSound, string(got))
		assert.Empty(t, candidates(t, root))
	})

	t.Run("lock が無くても候補を作れる", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "")

		require.NoError(t, writeLock(root, &bytes.Buffer{}, fakeLock(t, lockSound).Tool(), lockTables, passVerify))

		got, err := os.ReadFile(filepath.Join(root, misetoml.LockFile))
		require.NoError(t, err)
		assert.Equal(t, lockSound, string(got))
	})

	t.Run("候補が落ちれば root の lock は1バイトも変わらず、一時ディレクトリも残らない", func(t *testing.T) {
		t.Parallel()
		errVerify := xerrors.New("署名が合わない")
		tests := []struct {
			name   string
			lock   string
			rc     string
			verify func(string, io.Writer) error
			want   error
		}{
			{"mise lock が落ちる", lockSound, "1", passVerify, errLockFailed},
			{"候補が宣言と合わない", strings.Replace(lockSound, `version = "1.7.12"`, `version = "1.7.11"`, 1), "", passVerify, errLock},
			{"署名の照合が落ちる", lockSound, "", func(string, io.Writer) error { return errVerify }, errVerify},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				root := lockRepo(t, lockMise, "old\n")
				f := fakeLock(t, tt.lock)
				setRC(f, "mise-lock", tt.rc)

				require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, f.Tool(), lockTables, tt.verify), tt.want)

				got, err := os.ReadFile(filepath.Join(root, misetoml.LockFile))
				require.NoError(t, err)
				assert.Equal(t, "old\n", string(got))
				assert.Empty(t, candidates(t, root))
			})
		}
	})

	t.Run("root の入力が写した時点から変われば、置かずに errLockStale", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name, start, edit string
			want              *string // nil なら root の lock が無いこと
		}{
			{"mise lock の間に root の mise.lock が書き換わった", "old\n", `printf 'new\n' > "$ROOT/mise.lock"`, ptr("new\n")},
			{"mise lock の間に root の mise.toml が書き換わった", "old\n", `printf '\n' >> "$ROOT/mise.toml"`, ptr("old\n")},
			{"mise lock の間に root の mise.lock が消えた", "old\n", `rm "$ROOT/mise.lock"`, nil},
			{"lock が無いまま始め、その間に lock ができた", "", `printf 'new\n' > "$ROOT/mise.lock"`, ptr("new\n")},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				root := lockRepo(t, lockMise, tt.start)
				f := tooltest.New(t, tooltest.WithPrelude(`if [ "$step" = mise-lock ]; then ROOT='`+root+`'; `+tt.edit+`; cp "$ctl/lock.src" ./mise.lock; fi`))
				f.Set(stepMiseVersion, "out", lockMiseVersionOut)
				f.Set("lock", "src", lockSound)

				require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, f.Tool(), lockTables, passVerify), errLockStale)

				assertLockFile(t, root, tt.want)
				assert.Empty(t, candidates(t, root))
			})
		}
	})

	t.Run("署名の照合の間に root の lock が書き換われば、置かずに errLockStale", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "old\n")
		verify := func(string, io.Writer) error {
			return os.WriteFile(filepath.Join(root, misetoml.LockFile), []byte("edited\n"), 0o600)
		}

		require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, fakeLock(t, lockSound).Tool(), lockTables, verify), errLockStale)

		got, err := os.ReadFile(filepath.Join(root, misetoml.LockFile))
		require.NoError(t, err)
		assert.Equal(t, "edited\n", string(got))
		assert.Empty(t, candidates(t, root))
	})

	t.Run("署名の照合の間に root の mise.toml が書き換われば、置かずに errLockStale", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "old\n")
		edited := lockMise + "\n"
		verify := func(string, io.Writer) error {
			return os.WriteFile(filepath.Join(root, miseFile), []byte(edited), 0o600)
		}

		require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, fakeLock(t, lockSound).Tool(), lockTables, verify), errLockStale)

		got, err := os.ReadFile(filepath.Join(root, misetoml.LockFile))
		require.NoError(t, err)
		assert.Equal(t, "old\n", string(got))
		mise, err := os.ReadFile(filepath.Join(root, miseFile))
		require.NoError(t, err)
		assert.Equal(t, edited, string(mise))
		assert.Empty(t, candidates(t, root))
	})

	t.Run("ほかの writeLock が排他を持っていれば、mise lock を起動せずに errLockBusy", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "old\n")
		require.NoError(t, os.MkdirAll(filepath.Join(root, candidateDir), 0o700))
		abs, err := filepath.Abs(filepath.Join(root, candidateDir, "mise-lock.lock"))
		require.NoError(t, err)
		unlock, err := lockExclusive(abs)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, unlock()) })
		f := tooltest.New(t)

		require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, f.Tool(), lockTables, passVerify), errLockBusy)

		assert.Nil(t, f.Calls())
	})

	t.Run("照合が終わるまで排他を持ち、落ちた後は外す", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "old\n")
		errVerify := xerrors.New("照合が落ちた")
		second := tooltest.New(t)
		verify := func(string, io.Writer) error {
			require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, second.Tool(), lockTables, passVerify), errLockBusy)
			return errVerify
		}

		require.ErrorIs(t, writeLock(root, &bytes.Buffer{}, fakeLock(t, lockSound).Tool(), lockTables, verify), errVerify)
		assert.Nil(t, second.Calls(), "排他を持っている間、2つ目は mise lock を起動しない")

		require.NoError(t, writeLock(root, &bytes.Buffer{}, fakeLock(t, lockSound).Tool(), lockTables, passVerify), "落ちた後は排他が外れている")
	})

	t.Run("既存の lock を読めなければ、mise lock を起動せずに落ち、候補も残さない", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, lockMise, "")
		require.NoError(t, os.Mkdir(filepath.Join(root, misetoml.LockFile), 0o700))
		f := tooltest.New(t)

		err := writeLock(root, &bytes.Buffer{}, f.Tool(), lockTables, passVerify)

		require.ErrorIs(t, err, syscall.EISDIR)
		assert.Contains(t, err.Error(), misetoml.LockFile)
		assert.Nil(t, f.Calls())
		assert.Empty(t, candidates(t, root))
	})
}

func ptr(s string) *string { return &s }

func Test_lockEnv(t *testing.T) {
	t.Parallel()

	t.Run("base に同じ名前があっても、足した値が最後に来て効く", func(t *testing.T) {
		t.Parallel()
		base := []string{"PATH=/bin", "MISE_USE_VERSIONS_HOST=1", "MISE_TRUSTED_CONFIG_PATHS=/elsewhere", "MISE_CEILING_PATHS=/"}

		got := lockEnv(base, "/work/tmp/mise-lock-1", "/work/tmp")

		last := map[string]string{}
		for _, kv := range got {
			k, v, ok := strings.Cut(kv, "=")
			require.True(t, ok, kv)
			last[k] = v
		}
		assert.Equal(t, map[string]string{
			"PATH":                      "/bin",
			"MISE_USE_VERSIONS_HOST":    "0",
			"MISE_TRUSTED_CONFIG_PATHS": "/work/tmp/mise-lock-1",
			"MISE_CEILING_PATHS":        "/work/tmp",
		}, last)
	})

	t.Run("base を書き換えない", func(t *testing.T) {
		t.Parallel()
		base := make([]string, 1, 8)
		base[0] = "PATH=/bin"

		_ = lockEnv(base, "/d", "/p")

		assert.Equal(t, []string{"PATH=/bin"}, base)
		assert.Equal(t, []string{"PATH=/bin", "", ""}, base[:3], "base の後ろの容量にも書かない")
	})
}

func Test_unchanged(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	p := filepath.Join(dir, "a")
	require.NoError(t, os.WriteFile(p, []byte("x"), 0o600))

	require.NoError(t, unchanged(p, []byte("x")))
	require.ErrorIs(t, unchanged(p, []byte("y")), errLockStale)
	require.ErrorIs(t, unchanged(p, nil), errLockStale, "無かったはずのファイルが在る")
	require.NoError(t, unchanged(filepath.Join(dir, "none"), nil))
	require.ErrorIs(t, unchanged(filepath.Join(dir, "none"), []byte("x")), errLockStale, "在ったはずのファイルが無い")
}

func Test_lockExclusive(t *testing.T) {
	t.Parallel()

	t.Run("持っている間は取れず、外したら取れる", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "a.lock")

		unlock, err := lockExclusive(p)
		require.NoError(t, err)
		_, err = lockExclusive(p)
		require.ErrorIs(t, err, errLockBusy, "持っている間は取れない")
		require.NoError(t, unlock())
		again, err := lockExclusive(p)
		require.NoError(t, err, "外したら取れる")
		require.NoError(t, again())
	})

	t.Run("置き場のディレクトリが無ければ落ちる", func(t *testing.T) {
		t.Parallel()

		_, err := lockExclusive(filepath.Join(t.TempDir(), "none", "a.lock"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_lockOpened(t *testing.T) {
	t.Parallel()

	open := func(t *testing.T) (*os.File, string) {
		t.Helper()
		p := filepath.Join(t.TempDir(), "a.lock")
		f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
		require.NoError(t, err)
		// 途中で落ちたときに残さない。外す関数が先に閉じていれば、この Close の失敗は捨ててよい。
		t.Cleanup(func() { _ = f.Close() })

		return f, p
	}

	t.Run("子プロセスが fd の写しを持っていても、外した直後に取れる", func(t *testing.T) {
		t.Parallel()
		f, p := open(t)
		unlock, err := lockOpened(f, p)
		require.NoError(t, err)
		// 子は fork の時点の fd の写しを持つ。生きている間、排他を取った open file description が残る。
		child := exec.CommandContext(t.Context(), "sleep", "60")
		child.ExtraFiles = []*os.File{f}
		require.NoError(t, child.Start())
		exited := make(chan struct{})
		go func() {
			_ = child.Wait()
			close(exited)
		}()
		t.Cleanup(func() {
			_ = child.Process.Kill()
			<-exited
		})

		require.NoError(t, unlock())
		again, err := lockExclusive(p)

		require.NoError(t, err, "子が写しを持っていても、外した直後に取れる")
		require.NoError(t, again())
		select {
		case <-exited:
			t.Fatal("取り直す前に子が終わっていて、写しを持つ形を作れていない")
		default:
		}
	})

	t.Run("ほかが持っていれば errLockBusy で、f を閉じる", func(t *testing.T) {
		t.Parallel()
		f, p := open(t)
		unlock, err := lockOpened(f, p)
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, unlock()) })
		g, err := os.OpenFile(p, os.O_RDWR, 0o600)
		require.NoError(t, err)
		t.Cleanup(func() { _ = g.Close() })

		_, err = lockOpened(g, p)

		require.ErrorIs(t, err, errLockBusy)
		require.ErrorIs(t, g.Close(), os.ErrClosed, "取れなければ f を閉じる")
	})

	t.Run("2回外すと、LOCK_UN と Close の失敗を返す", func(t *testing.T) {
		t.Parallel()
		f, p := open(t)
		unlock, err := lockOpened(f, p)
		require.NoError(t, err)
		require.NoError(t, unlock())

		err = unlock()

		require.ErrorIs(t, err, syscall.EBADF, "閉じた fd への LOCK_UN の失敗")
		require.ErrorIs(t, err, os.ErrClosed, "閉じた f の Close の失敗")
		assert.Contains(t, err.Error(), p)
	})
}

func Test_copyFile(t *testing.T) {
	t.Parallel()

	t.Run("src を dst へ写す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a"), []byte("x"), 0o600))

		data, err := copyFile(filepath.Join(dir, "a"), filepath.Join(dir, "b"), true)
		require.NoError(t, err)

		assert.Equal(t, "x", string(data))
		got, err := os.ReadFile(filepath.Join(dir, "b"))
		require.NoError(t, err)
		assert.Equal(t, "x", string(got))
	})

	t.Run("src が無ければ、required のときだけ path を添えたエラー", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()

		data, err := copyFile(filepath.Join(dir, "a"), filepath.Join(dir, "b"), false)
		require.NoError(t, err)
		assert.Nil(t, data)
		assert.NoFileExists(t, filepath.Join(dir, "b"))
		_, err = copyFile(filepath.Join(dir, "a"), filepath.Join(dir, "b"), true)
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Contains(t, err.Error(), filepath.Join(dir, "a"))
	})
}

func Test_checkLock(t *testing.T) {
	t.Parallel()

	t.Run("宣言と同じ道具・版で、取得元が配布元を指すなら成功する", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkLock(lockRepo(t, lockMise, lockSound), lockTables))
	})

	t.Run("core:python と aqua の uv を lock し、disable_tools の pypi の道具を lock しない宣言が成功する", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkLock(lockRepo(t, pyLockMise, pyLockSound), pyLockTables))
	})

	for name, tt := range map[string]struct{ lock, say string }{
		"pypi の道具が lock にある": {
			pyLockSound + "\n[[tools.\"pypi:graphifyy\"]]\nversion = \"0.9.130\"\nbackend = \"pypi:graphifyy\"\n",
			"pypi:graphifyy は lock する道具ではありません",
		},
		"core:python の照合値が blake3": {
			strings.Replace(pyLockSound, "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd", "blake3:"+strings.Repeat("d", 64), 1),
			`python の macos-arm64 の照合値 "blake3:` + strings.Repeat("d", 64) + `" が sha256 ではありません`,
		},
		"core:python が python-build-standalone の外を指す": {
			strings.Replace(pyLockSound, "github.com/astral-sh/python-build-standalone/", "github.com/astral-sh/uv/", 1),
			"python の linux-x64 の url",
		},
		"core:python の backend が別": {
			strings.Replace(pyLockSound, `backend = "core:python"`, `backend = "aqua:astral-sh/python-build-standalone"`, 1),
			"python の backend が aqua:astral-sh/python-build-standalone です（宣言からは core:python）",
		},
		"uv の platform が欠けている": {
			strings.Replace(pyLockSound, "[tools.\"aqua:astral-sh/uv\".\"platforms.macos-arm64\"]", "[tools.\"aqua:astral-sh/uv\".\"platforms.linux-arm64\"]", 1),
			"aqua:astral-sh/uv の macos-arm64 に url がありません",
		},
	} {
		t.Run(name+"なら errLock で理由を名指す", func(t *testing.T) {
			t.Parallel()

			err := checkLock(lockRepo(t, pyLockMise, tt.lock), pyLockTables)

			require.ErrorIs(t, err, errLock)
			assert.Contains(t, err.Error(), tt.say)
		})
	}

	tests := map[string]struct {
		mise, lock string
		want       error
		say        string
	}{
		"宣言した道具の entry が無い": {
			lockMise, strings.ReplaceAll(lockSound, "tools.actionlint", "tools.other"), errLock, "actionlint の entry がありません",
		},
		"版が宣言と違う": {
			lockMise, strings.Replace(lockSound, `version = "0.50.0"`, `version = "0.49.0"`, 1), errLock, "github:terraform-linters/tflint-ruleset-aws の版が 0.49.0（宣言は 0.50.0）",
		},
		"disable_tools の道具が lock にある": {
			lockMise, lockSound + "\n[[tools.\"npm:markdownlint-cli2\"]]\nversion = \"0.24.1\"\nbackend = \"npm:markdownlint-cli2\"\n", errLock, "npm:markdownlint-cli2 は lock する道具ではありません",
		},
		"取得元が別の org の Release を指す": {
			lockMise, strings.Replace(lockSound, "github.com/terraform-linters/tflint-ruleset-aws/releases", "github.com/other/tflint-ruleset-aws/releases", 1), errLock, "github.com/terraform-linters/tflint-ruleset-aws の Release です",
		},
		"lockfile_platforms が無い": {
			strings.Replace(lockMise, "lockfile_platforms = [\"linux-x64\"]\n", "", 1), lockSound, errShape, "lockfile_platforms がありません",
		},
		"lockfile_platforms が空": {
			strings.Replace(lockMise, `lockfile_platforms = ["linux-x64"]`, `lockfile_platforms = []`, 1), lockSound, errShape, "lockfile_platforms がありません",
		},
		"mise.lock が無い": {
			lockMise, "", os.ErrNotExist, misetoml.LockFile,
		},
		"lock する道具が0件": {
			"[tools]\n\"npm:a\" = \"1\"\n[settings]\ndisable_tools = [\"npm:a\"]\nlockfile_platforms = [\"linux-x64\"]\n", "lockfile_version = 3\n", errShape, "lock する道具がありません",
		},
		"lockfile_platforms が読めない": {
			strings.Replace(lockMise, `lockfile_platforms = ["linux-x64"]`, "lockfile_platforms = [\n  \"linux-x64\",\n]", 1), lockSound, misetoml.ErrInvalidLockfilePlatforms, "lockfile_platforms",
		},
		"mise.lock が読めない": {
			lockMise, lockSound + "x = 1\n", misetoml.ErrInvalidLock, misetoml.LockFile,
		},
	}
	for name, tt := range tests {
		t.Run(name+"なら落ち、理由を名指す", func(t *testing.T) {
			t.Parallel()

			err := checkLock(lockRepo(t, tt.mise, tt.lock), lockTables)

			require.ErrorIs(t, err, tt.want)
			assert.Contains(t, err.Error(), tt.say)
		})
	}

	orphans := map[string]struct {
		tables sourceTables
		say    string
	}{
		"shortBackends に宣言に無い道具がある": {
			sourceTables{short: map[string]string{"actionlint": "aqua:rhysd/actionlint", "gone": "aqua:o/gone"}, dist: lockTables.dist, unverified: lockTables.unverified, githubOwners: lockTables.githubOwners},
			"shortBackends の gone は mise.toml の [tools] にありません",
		},
		"distSources に lock に無い backend がある": {
			sourceTables{short: lockTables.short, dist: map[string]distSource{"aqua:aws/aws-cli": {"awscli.amazonaws.com", []string{"/awscli-exe-"}}, "core:gone": {"example.com", []string{"/"}}}, unverified: lockTables.unverified, githubOwners: lockTables.githubOwners},
			"distSources の core:gone は mise.lock のどの backend にも当たりません",
		},
		"unverifiedSources に lock に無い backend がある": {
			sourceTables{short: lockTables.short, dist: lockTables.dist, unverified: map[string]string{"aqua:aws/aws-cli": "x", "aqua:o/gone": "x"}, githubOwners: lockTables.githubOwners},
			"unverifiedSources の aqua:o/gone は mise.lock のどの backend にも当たりません",
		},
	}
	orphans["githubOwners に宣言の github: に当たらない owner がある"] = struct {
		tables sourceTables
		say    string
	}{
		sourceTables{short: lockTables.short, dist: lockTables.dist, unverified: lockTables.unverified, githubOwners: map[string]string{"terraform-linters": "x", "gone": "x"}},
		"githubOwners の gone は mise.toml のどの github: の道具にも当たりません",
	}
	t.Run("githubOwners が空なら github: の道具を落とす", func(t *testing.T) {
		t.Parallel()
		tables := sourceTables{short: lockTables.short, dist: lockTables.dist, unverified: lockTables.unverified}

		err := checkLock(lockRepo(t, lockMise, lockSound), tables)

		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), "owner terraform-linters は githubOwners にありません")
	})

	for name, tt := range orphans {
		t.Run(name+"なら errLock で、そのエントリを名指す", func(t *testing.T) {
			t.Parallel()

			err := checkLock(lockRepo(t, lockMise, lockSound), tt.tables)

			require.ErrorIs(t, err, errLock)
			assert.Contains(t, err.Error(), tt.say)
		})
	}
}

func Test_checkSources(t *testing.T) {
	t.Parallel()

	sum := "sha256:" + strings.Repeat("c", 64)
	github := misetoml.LockEntry{
		Key: "aqua:o/r", Version: "1.0.0", Backend: "aqua:o/r",
		Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://github.com/o/r/releases/download/v1.0.0/r.tar.gz", Checksum: sum}},
	}

	t.Run("lockfile_platforms の各 platform の url が配布元を指し照合値を持つなら、問題を返さない", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, checkSources("aqua:o/r", github, []string{"linux-x64"}, repoTables))
	})

	t.Run("github: の owner が githubOwners にあれば、取得元の検査へ進む", func(t *testing.T) {
		t.Parallel()
		e := misetoml.LockEntry{
			Key: "github:terraform-linters/r", Version: "1.0.0", Backend: "github:terraform-linters/r",
			Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://github.com/terraform-linters/r/releases/download/v1.0.0/r.zip", Checksum: sum}},
		}

		assert.Empty(t, checkSources("github:terraform-linters/r", e, []string{"linux-x64"}, repoTables))
	})

	t.Run("github: の owner が githubOwners に無ければ、url が宣言の repo を指していても落とす", func(t *testing.T) {
		t.Parallel()
		e := misetoml.LockEntry{
			Key: "github:o/r", Version: "1.0.0", Backend: "github:o/r",
			Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://github.com/o/r/releases/download/v1.0.0/r.zip", Checksum: sum}},
		}

		assert.Equal(t, []string{"github:o/r の owner o は githubOwners にありません（足すなら理由とともに表へ）"}, checkSources("github:o/r", e, []string{"linux-x64"}, repoTables))
	})

	for name, key := range map[string]string{
		"前方が一致するだけの owner": "github:terraform-linters-evil/r",
		"大文字違いの owner":     "github:Terraform-Linters/r",
	} {
		t.Run("github: の"+name+"は落とす", func(t *testing.T) {
			t.Parallel()
			e := misetoml.LockEntry{
				Key: key, Version: "1.0.0", Backend: key,
				Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://github.com/" + strings.TrimPrefix(key, "github:") + "/releases/download/v1.0.0/r.zip", Checksum: sum}},
			}

			got := checkSources(key, e, []string{"linux-x64"}, repoTables)

			require.Len(t, got, 1)
			assert.Contains(t, got[0], "githubOwners にありません")
		})
	}

	t.Run("owner が信頼外なら、url や照合値の問題を重ねて返さない", func(t *testing.T) {
		t.Parallel()
		e := misetoml.LockEntry{
			Key: "github:o/r", Version: "1.0.0", Backend: "github:o/r",
			Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://example.com/x", Checksum: "bad"}},
		}

		assert.Len(t, checkSources("github:o/r", e, []string{"linux-x64"}, repoTables), 1)
	})

	t.Run("aqua: の owner は githubOwners に依らない", func(t *testing.T) {
		t.Parallel()
		tables := sourceTables{short: repoTables.short, dist: repoTables.dist, unverified: repoTables.unverified}

		assert.Empty(t, checkSources("aqua:o/r", github, []string{"linux-x64"}, tables))
	})

	t.Run("lockfile_platforms の platform に url が無ければ名指す", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{"aqua:o/r の linux-arm64 に url がありません"}, checkSources("aqua:o/r", github, []string{"linux-x64", "linux-arm64"}, repoTables))
	})

	t.Run("lockfile_platforms に無い platform を名指す", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{"aqua:o/r の linux-x64 は lockfile_platforms にありません"}, checkSources("aqua:o/r", github, nil, repoTables))
	})

	for name, bad := range map[string]string{
		"照合値が無い":     "",
		"桁が短い":       "sha256:abc",
		"63桁":        "sha256:" + strings.Repeat("c", 63),
		"65桁":        "sha256:" + strings.Repeat("c", 65),
		"sha256 でない": "sha512:" + strings.Repeat("c", 64),
		"大文字の16進":    "sha256:" + strings.Repeat("C", 64),
	} {
		t.Run(name+"なら照合値を名指す", func(t *testing.T) {
			t.Parallel()
			e := github
			e.Platforms = map[string]misetoml.LockPlatform{"linux-x64": {URL: github.Platforms["linux-x64"].URL, Checksum: bad}}

			assert.Equal(t, []string{fmt.Sprintf("aqua:o/r の linux-x64 の照合値 %q が sha256 ではありません", bad)}, checkSources("aqua:o/r", e, []string{"linux-x64"}, repoTables))
		})
	}

	awscli := misetoml.LockEntry{
		Key: "aqua:aws/aws-cli", Version: "2.36.40", Backend: "aqua:aws/aws-cli",
		Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://awscli.amazonaws.com/awscli-exe-linux-x86_64-2.36.40.zip"}},
	}

	t.Run("照合値を持てない配布元は、照合値が無くても問題を返さない", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, checkSources("aqua:aws/aws-cli", awscli, []string{"linux-x64"}, lockTables))
	})

	t.Run("表に無い配布元は、照合値が無ければ名指す", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{`aqua:aws/aws-cli の linux-x64 の照合値 "" が sha256 ではありません`}, checkSources("aqua:aws/aws-cli", awscli, []string{"linux-x64"}, repoTables))
	})

	t.Run("照合値を持てない配布元が照合値を持てば名指す", func(t *testing.T) {
		t.Parallel()
		e := awscli
		e.Platforms = map[string]misetoml.LockPlatform{"linux-x64": {URL: awscli.Platforms["linux-x64"].URL, Checksum: sum}}

		assert.Equal(t, []string{"aqua:aws/aws-cli の linux-x64 が照合値を持ちます（unverifiedSources から外す）"}, checkSources("aqua:aws/aws-cli", e, []string{"linux-x64"}, lockTables))
	})

	t.Run("url と照合値の両方に問題があれば両方を名指す", func(t *testing.T) {
		t.Parallel()
		e := github
		e.Platforms = map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://github.com/x/r/releases/download/v1.0.0/r.tar.gz"}}

		assert.Equal(t, []string{
			"aqua:o/r の linux-x64 の url https://github.com/x/r/releases/download/v1.0.0/r.tar.gz: 配布元は github.com/o/r の Release です",
			`aqua:o/r の linux-x64 の照合値 "" が sha256 ではありません`,
		}, checkSources("aqua:o/r", e, []string{"linux-x64"}, repoTables))
	})

	t.Run("platform の見出しはあるが url が空なら名指す", func(t *testing.T) {
		t.Parallel()
		e := github
		e.Platforms = map[string]misetoml.LockPlatform{"linux-x64": {Checksum: sum}}

		assert.Equal(t, []string{"aqua:o/r の linux-x64 に url がありません"}, checkSources("aqua:o/r", e, []string{"linux-x64"}, repoTables))
	})

	t.Run("owner/repo を書いたキーの backend が別なら名指す", func(t *testing.T) {
		t.Parallel()
		e := github
		e.Backend = "aqua:x/r"

		assert.Equal(t, []string{"aqua:o/r の backend が aqua:x/r です（宣言からは aqua:o/r）"}, checkSources("aqua:o/r", e, []string{"linux-x64"}, repoTables))
	})

	t.Run("短い名前の道具の backend が表と違えば名指す", func(t *testing.T) {
		t.Parallel()
		e := misetoml.LockEntry{
			Key: "actionlint", Version: "1.0.0", Backend: "aqua:evil/actionlint",
			Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://github.com/evil/actionlint/releases/download/v1.0.0/a.tar.gz", Checksum: sum}},
		}

		assert.Equal(t, []string{"actionlint の backend が aqua:evil/actionlint です（宣言からは aqua:rhysd/actionlint）"}, checkSources("actionlint", e, []string{"linux-x64"}, repoTables))
	})

	t.Run("表に無い短い名前は名指す", func(t *testing.T) {
		t.Parallel()
		e := misetoml.LockEntry{Key: "unknown", Version: "1", Backend: "aqua:o/unknown"}

		assert.Equal(t, []string{"unknown の解決されるべき backend を決められません（shortBackends に足す）"}, checkSources("unknown", e, []string{"linux-x64"}, repoTables))
	})

	t.Run("渡した表で判定する（照合値の免除を外せば、照合値の無い配布物を名指す）", func(t *testing.T) {
		t.Parallel()
		tables := sourceTables{short: repoTables.short, dist: repoTables.dist, unverified: map[string]string{}}

		assert.Equal(t, []string{`aqua:aws/aws-cli の linux-x64 の照合値 "" が sha256 ではありません`}, checkSources("aqua:aws/aws-cli", awscli, []string{"linux-x64"}, tables))
	})

	t.Run("go: の道具が platform を持たなければ問題を返さない", func(t *testing.T) {
		t.Parallel()
		e := misetoml.LockEntry{Key: "go:x", Version: "1", Backend: "go:x", Platforms: map[string]misetoml.LockPlatform{}}

		assert.Empty(t, checkSources("go:x", e, []string{"linux-x64"}, repoTables))
	})

	for _, key := range []string{"go:x", "npm:x"} {
		t.Run(key+" の道具が platform を持てば名指す", func(t *testing.T) {
			t.Parallel()
			e := misetoml.LockEntry{Key: key, Version: "1", Backend: key, Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://x/1"}}}

			assert.Equal(t, []string{key + " は platform の取得元を持たない backend です"}, checkSources(key, e, []string{"linux-x64"}, repoTables))
		})
	}

	t.Run("go: の道具の backend がキーと違えば名指す", func(t *testing.T) {
		t.Parallel()
		e := misetoml.LockEntry{Key: "go:x", Version: "1", Backend: "go:y"}

		assert.Equal(t, []string{"go:x の backend が go:y です（宣言からは go:x）"}, checkSources("go:x", e, nil, repoTables))
	})
}

func Test_expectedBackend(t *testing.T) {
	t.Parallel()

	for key, want := range map[string]string{"aqua:o/r": "aqua:o/r", "github:o/r": "github:o/r", "go:x/y": "go:x/y", "npm:a": "npm:a", "actionlint": "aqua:rhysd/actionlint", "go": "core:go", "node": "core:node", "aqua:o/r/x": "", "aqua:o": "", "unknown": ""} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			got, ok := expectedBackend(key, repoTables)

			assert.Equal(t, want != "", ok)
			assert.Equal(t, want, got)
		})
	}
}

func Test_checkURL(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		backend, version, url, want string
	}{
		"backend の Release を指せば空":                               {"aqua:o/r", "1.0.0", "https://github.com/o/r/releases/download/v1.0.0/r.zip", ""},
		"GitHub の外の配布元を指せば空":                                    {"core:go", "1.27.4", "https://dl.google.com/go/go1.27.4.linux-amd64.tar.gz", ""},
		"https でなければ名指す":                                        {"aqua:o/r", "1.0.0", "http://github.com/o/r/releases/download/v1.0.0/r.zip", "query・fragment・利用者を持たない https の url ではありません"},
		"query があれば名指す":                                         {"aqua:o/r", "1.0.0", "https://github.com/o/r/releases/download/v1.0.0/r.zip?x=1", "query・fragment・利用者を持たない https の url ではありません"},
		"fragment があれば名指す":                                      {"aqua:o/r", "1.0.0", "https://github.com/o/r/releases/download/v1.0.0/r.zip#x", "query・fragment・利用者を持たない https の url ではありません"},
		"url として読めなければ名指す":                                      {"aqua:o/r", "1.0.0", "https://github.com/%zz", "query・fragment・利用者を持たない https の url ではありません"},
		"利用者があれば名指す":                                            {"aqua:o/r", "1.0.0", "https://u@github.com/o/r/releases/download/v1.0.0/r.zip", "query・fragment・利用者を持たない https の url ではありません"},
		"path に .. があれば名指す":                                     {"aqua:o/r", "1.0.0", "https://github.com/o/r/releases/download/v1.0.0/../../../../x/y/releases/download/v1.0.0/r.zip", "path が正規化されていません"},
		"版を含まなければ名指す":                                           {"aqua:o/r", "1.0.0", "https://github.com/o/r/releases/download/v1.0.1/r.zip", "版 1.0.0 を含みません"},
		"版が別の版の一部としてしか現れなければ名指す":                                {"aqua:o/r", "0.5", "https://github.com/o/r/releases/download/v0.50.0/r.zip", "版 0.5 を含みません"},
		"別の repo の Release なら名指す":                               {"aqua:o/r", "1.0.0", "https://github.com/o/other/releases/download/v1.0.0/r.zip", "配布元は github.com/o/r の Release です"},
		"Release の外の github.com なら名指す":                          {"aqua:o/r", "1.0.0", "https://github.com/o/r/archive/v1.0.0.zip", "配布元は github.com/o/r の Release です"},
		"GitHub の外の配布元が別の host なら名指す":                           {"core:go", "1.27.4", "https://example.com/go1.27.4.tar.gz", "配布元は dl.google.com/go/ です"},
		"GitHub の外の配布元の別の path なら名指す":                           {"aqua:hashicorp/terraform", "1.17.2", "https://releases.hashicorp.com/vault/1.17.2/vault_1.17.2_linux_amd64.zip", "配布元は releases.hashicorp.com/terraform/ です"},
		"配布元の接頭辞のどれかに当たれば空":                                     {"aqua:aws/aws-cli", "2.36.40", "https://awscli.amazonaws.com/AWSCLIV2-2.36.40.pkg", ""},
		"github.com でない host の Release の形なら名指す":                 {"aqua:o/r", "1.0.0", "https://evil.example/o/r/releases/download/v1.0.0/r.zip", "配布元は github.com/o/r の Release です"},
		"github.com に似た host なら名指す":                             {"aqua:o/r", "1.0.0", "https://github.com.evil.example/o/r/releases/download/v1.0.0/r.zip", "配布元は github.com/o/r の Release です"},
		"\\ を含めば名指す":                                            {"aqua:o/r", "1.0.0", "https://github.com/o/r/releases/download/v1.0.0/..\\..\\..\\..\\x/y/releases/download/v1.0.0/r.zip", "\\ や符号化した文字を含みます"},
		"符号化した \\ を含めば名指す":                                      {"aqua:o/r", "1.0.0", "https://github.com/o/r/releases/download/v1.0.0/%5c/r.zip", "\\ や符号化した文字を含みます"},
		"符号化した文字を含めば名指す":                                        {"aqua:o/r", "1.0.0", "https://github.com/o/r/releases/download/v1.0.0/%72.zip", "\\ や符号化した文字を含みます"},
		"core:python が python-build-standalone の Release を指せば空": {"core:python", "3.14.10", "https://github.com/astral-sh/python-build-standalone/releases/download/20261201/cpython-3.14.10+20261201-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz", ""},
		"core:python が別の repo の Release を指せば名指す":                {"core:python", "3.14.10", "https://github.com/evil/python-build-standalone/releases/download/20261201/cpython-3.14.10+20261201-x86_64-unknown-linux-gnu-install_only_stripped.tar.gz", "配布元は github.com/astral-sh/python-build-standalone/releases/download/ です"},
		"owner/repo を持たない backend なら名指す":                        {"core:unknown", "3.12.0", "https://example.com/3.12.0.tar.gz", "配布元を決められない backend です"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, checkURL(tt.backend, tt.version, tt.url, repoTables))
		})
	}
}

func Test_versionIn(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		path, version string
		want          bool
	}{
		"v の後ろの版":                   {"/o/r/releases/download/v1.7.12/a.tar.gz", "1.7.12", true},
		"名前の中の版の後ろに . と語":           {"/go/go1.27.4.linux-amd64.tar.gz", "1.27.4", true},
		"- の後ろで . と拡張子で終わる":         {"/awscli-exe-linux-x86_64-2.36.40.zip", "2.36.40", true},
		"末尾の版":                      {"/x/1.0.0", "1.0.0", true},
		"後ろに数字が続く":                  {"/o/r/releases/download/v0.50.0/a", "0.5", false},
		"後ろに . と数字が続く":              {"/o/r/releases/download/v1.2.3/a", "1.2", false},
		"前に数字が付く":                   {"/o/r/releases/download/v11.0.0/a", "1.0.0", false},
		"前に . が付く":                  {"/o/r/releases/download/v2.1.0.0/a", "1.0.0", false},
		"後ろが . で終わる":                {"/x/1.0.0.", "1.0.0", false},
		"_ で挟まれた版":                  {"/actionlint_1.7.12_linux_amd64.tar.gz", "1.7.12", true},
		"後ろに pre-release の語が続いても通す": {"/o/r/releases/download/v1.0.0-rc1/a", "1.0.0", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, versionIn(tt.path, tt.version))
		})
	}
}

func Test_repoOf(t *testing.T) {
	t.Parallel()

	for key, want := range map[string]string{"aqua:o/r": "o/r", "github:o/r": "o/r", "actionlint": "", "aqua:o": "", "aqua:o/r/x": "", "core:go": ""} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()

			got, ok := repoOf(key)

			assert.Equal(t, want != "", ok)
			assert.Equal(t, want, got)
		})
	}
}

const soundAction = "" +
	"runs:\n" +
	"  using: composite\n" +
	"  steps:\n" +
	"    - name: Resolve\n" +
	"      shell: bash\n" +
	"      run: echo x\n" +
	"    - name: Install requested tools\n" +
	"      shell: bash\n" +
	"      env:\n" +
	"        MISE_LOCKED: \"1\"\n" +
	"      run: |\n" +
	"        mise install $TOOLS\n"

// candidates は、root の tmp の下に残った候補のディレクトリの名前。排他の印のファイルは数えない。
func candidates(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, candidateDir))
	require.NoError(t, err)
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	return dirs
}

// passVerify は署名の照合を通す。署名の照合そのものは signature_test.go が持つ。
func passVerify(string, io.Writer) error { return nil }

const soundHostToolsMake = "setup-host-tools-install:\n\t@command -v mise >/dev/null 2>&1 \\\n\t\t|| { echo \"mise が要ります\"; exit 1; }\n\t@MISE_LOCKED=1 mise install \"a@1\"\n\t@MISE_LOCKED=1 mise install \"b@1\"\n\t@MISE_LOCKED=1 mise install \"c@1\"\n\t@mise reshim\n\t@echo \"入れました\"\n"

const soundToolsDockerfile = "# MISE_LOCKED=0 はコメント\nENV A=1 \\\n    MISE_LOCKED=1\nRUN mise install x\n"

func Test_checkLockedInstalls(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, action, dockerfile string) string {
		t.Helper()
		root := t.TempDir()
		for p, content := range map[string]string{setupMiseAction: action, toolsDockerfile: dockerfile, hostToolsMake: soundHostToolsMake} {
			require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(root, p), []byte(content), 0o600))
		}
		return root
	}

	t.Run("setup-mise と Dockerfile が MISE_LOCKED を持てば成功する", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkLockedInstalls(write(t, soundAction, soundToolsDockerfile)))
	})

	t.Run("どちらかが持たなければ errLock で、そのファイルを名指す", func(t *testing.T) {
		t.Parallel()

		err := checkLockedInstalls(write(t, strings.Replace(soundAction, `MISE_LOCKED: "1"`, `MISE_LOCKED: "0"`, 1), soundToolsDockerfile))

		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), setupMiseAction)
		assert.NotContains(t, err.Error(), toolsDockerfile)
	})

	t.Run("Dockerfile だけが外れれば errLock で、Dockerfile だけを名指す", func(t *testing.T) {
		t.Parallel()

		err := checkLockedInstalls(write(t, soundAction, "RUN mise install x\n"))

		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), toolsDockerfile)
		assert.NotContains(t, err.Error(), setupMiseAction)
	})

	t.Run("両方が外れれば両方を名指す", func(t *testing.T) {
		t.Parallel()

		err := checkLockedInstalls(write(t, strings.Replace(soundAction, `MISE_LOCKED: "1"`, `MISE_LOCKED: "0"`, 1), "RUN mise install x\n"))

		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), setupMiseAction)
		assert.Contains(t, err.Error(), toolsDockerfile)
	})

	t.Run("action が無ければ、action の path を添えたエラー", func(t *testing.T) {
		t.Parallel()
		root := write(t, soundAction, soundToolsDockerfile)
		require.NoError(t, os.Remove(filepath.Join(root, setupMiseAction)))

		err := checkLockedInstalls(root)

		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Contains(t, err.Error(), setupMiseAction)
	})

	t.Run("Dockerfile が無ければ、Dockerfile の path を添えたエラー", func(t *testing.T) {
		t.Parallel()
		root := write(t, soundAction, soundToolsDockerfile)
		require.NoError(t, os.Remove(filepath.Join(root, toolsDockerfile)))

		err := checkLockedInstalls(root)

		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Contains(t, err.Error(), toolsDockerfile)
	})

	writeMake := func(t *testing.T, makefile string) string {
		t.Helper()
		root := t.TempDir()
		for p, content := range map[string]string{setupMiseAction: soundAction, toolsDockerfile: soundToolsDockerfile, hostToolsMake: makefile} {
			require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, p)), 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(root, p), []byte(content), 0o600))
		}
		return root
	}

	t.Run("host-tools.mk だけが外れれば errLock で、host-tools.mk だけを名指す", func(t *testing.T) {
		t.Parallel()

		err := checkLockedInstalls(writeMake(t, "setup-host-tools-install:\n\t@mise install \"a@1\"\n"))

		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), hostToolsMake)
		assert.NotContains(t, err.Error(), setupMiseAction)
		assert.NotContains(t, err.Error(), toolsDockerfile)
	})

	t.Run("host-tools.mk が無ければ、その path を添えたエラー", func(t *testing.T) {
		t.Parallel()
		root := writeMake(t, soundHostToolsMake)
		require.NoError(t, os.Remove(filepath.Join(root, hostToolsMake)))

		err := checkLockedInstalls(root)

		require.ErrorIs(t, err, os.ErrNotExist)
		assert.Contains(t, err.Error(), hostToolsMake)
	})
}

func Test_lockedAction(t *testing.T) {
	t.Parallel()

	step := func(name, run string) string {
		return "    - name: " + name + "\n      shell: bash\n      run: " + run + "\n"
	}
	for name, tt := range map[string]struct {
		content, want string
	}{
		"mise を呼ぶ step が MISE_LOCKED を持てば空": {soundAction, ""},
		"MISE_LOCKED を別の step へ移せば名指す": {
			strings.Replace(strings.Replace(soundAction, "      env:\n        MISE_LOCKED: \"1\"\n", "", 1), "      run: echo x\n", "      env:\n        MISE_LOCKED: \"1\"\n      run: echo x\n", 1),
			`step "Install requested tools" が MISE_LOCKED を "1" にしていません`,
		},
		"mise を呼ぶ step が無ければ名指す":             {strings.ReplaceAll(soundAction, "mise install $TOOLS", "echo $TOOLS"), "mise を呼ぶ step がありません"},
		"mise --version だけの step は数えない":      {strings.ReplaceAll(soundAction, "mise install $TOOLS", "mise --version"), "mise を呼ぶ step がありません"},
		"2つ目の step が MISE_LOCKED を持たなければ名指す": {soundAction + step("Second", "mise install y"), `step "Second" が MISE_LOCKED を "1" にしていません`},
		"option を挟んだ mise の起動も数える":           {soundAction + step("Option", "mise -y install y"), `step "Option" が MISE_LOCKED を "1" にしていません`},
		"mise exec の step も数える":              {soundAction + step("Exec", "mise exec y -- y"), `step "Exec" が MISE_LOCKED を "1" にしていません`},
		"; の後の mise も数える":                    {soundAction + step("After", "true; mise use y"), `step "After" が MISE_LOCKED を "1" にしていません`},
		"文の中の mise の語は数えない":                  {soundAction + step("Echo", "echo cached mise matches"), ""},
		"別の語の一部の mise は数えない":                 {soundAction + step("Other", "setup-mise use"), ""},
		"run の中で MISE_LOCKED を書き換えれば名指す":     {strings.Replace(soundAction, "mise install $TOOLS", "MISE_LOCKED=0 mise install $TOOLS", 1), `step "Install requested tools" が run の中で MISE_LOCKED を書き換えます`},
		"YAML として読めなければ名指す":                  {"runs: [", "読めません"},
		"steps が文字列なら読めないとして名指す":             {"runs:\n  steps: x\n", "読めません"},
		"env が式の文字列なら読めないとして名指す":             {"runs:\n  steps:\n    - name: a\n      env: ${{ x }}\n      run: mise install\n", "読めません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := lockedAction([]byte(tt.content))

			if tt.want == "" {
				assert.Empty(t, got)
				return
			}
			assert.Contains(t, got, tt.want)
		})
	}
}

func Test_miseCalls(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		text string
		want []int
	}{
		"行頭の mise":             {"mise install x", []int{0}},
		"字下げの後の mise":          {"  mise install x", []int{0}},
		"RUN の後の mise":         {"RUN mise install x", []int{0}},
		"&& の後の mise":          {"a && mise use x", []int{3}},
		"mise --version は数えない": {"mise --version", nil},
		"文の中の mise は数えない":      {"echo the mise binary", nil},
		"改行をまたぐ mise と語は数えない":  {"echo mise\nx", nil},
		"行ごとに数える":              {"mise install a\nmise install b", []int{0, 15}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, miseCalls(tt.text))
		})
	}
}

func Test_lockedDockerfile(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		content, want string
	}{
		"mise を呼ぶ stage の ENV が1つ 1 で、呼ぶより前なら空": {soundToolsDockerfile, ""},
		"ARG の代入も数える":             {"ARG MISE_LOCKED=1\nRUN mise install x\n", ""},
		"代入が2つなら名指す":              {soundToolsDockerfile + "ENV MISE_LOCKED=0\n", "mise を呼ぶ stage の ENV・ARG の MISE_LOCKED の代入が 2 件です（1件にする）"},
		"代入が無ければ名指す":              {"RUN mise install x\n", "mise を呼ぶ stage の ENV・ARG の MISE_LOCKED の代入が 0 件です（1件にする）"},
		"RUN の中の代入は数えない":          {"RUN MISE_LOCKED=1 true\nRUN mise install x\n", "mise を呼ぶ stage の ENV・ARG の MISE_LOCKED の代入が 0 件です（1件にする）"},
		"同じ行の export は数えない":       {"RUN mise install x; export MISE_LOCKED=1\n", "mise を呼ぶ stage の ENV・ARG の MISE_LOCKED の代入が 0 件です（1件にする）"},
		"値が 1 でなければ名指す":           {"ENV MISE_LOCKED=0\nRUN mise install x\n", "MISE_LOCKED が 0 です"},
		"引用符付きの値は 1 ではないとして名指す":   {"ENV MISE_LOCKED=\"1\"\nRUN mise install x\n", `MISE_LOCKED が "1" です`},
		"mise を呼ぶより後ろの ENV なら名指す": {"RUN mise install x\nENV MISE_LOCKED=1\n", "MISE_LOCKED の代入が、その stage で最初に mise を呼ぶより後ろにあります"},
		"# で始まる行の代入は数えない":         {"# ENV MISE_LOCKED=0\nENV MISE_LOCKED=1\nRUN mise install x\n", ""},
		"# で始まる行の mise は数えない":     {"ENV MISE_LOCKED=1\n# RUN mise install x\n", "mise を呼ぶ stage が 0 個です（1つにする）"},
		"別の stage の代入は数えない":       {"FROM a AS one\nENV MISE_LOCKED=1\nFROM b AS two\nRUN mise install x\n", "mise を呼ぶ stage の ENV・ARG の MISE_LOCKED の代入が 0 件です（1件にする）"},
		"mise を呼ぶ stage が2つなら名指す": {"FROM a\nENV MISE_LOCKED=1\nRUN mise install x\nFROM b\nENV MISE_LOCKED=1\nRUN mise install y\n", "mise を呼ぶ stage が 2 個です（1つにする）"},
		"ENV の継続行の代入も数える":         {"FROM a\nENV A=1 \\\n    # コメント\n    MISE_LOCKED=1\nRUN mise install x\n", ""},
		"空の Dockerfile は名指す":      {"", "mise を呼ぶ stage が 0 個です（1つにする）"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tt.want, lockedDockerfile([]byte(tt.content)))
		})
	}
}

func Test_orphanEntries(t *testing.T) {
	t.Parallel()

	tools := []misetoml.Entry{{Key: "actionlint", Version: "1"}, {Key: "github:terraform-linters/r", Version: "1"}}
	locked := []misetoml.LockEntry{{Key: "actionlint", Backend: "aqua:rhysd/actionlint"}, {Key: "aqua:aws/aws-cli", Backend: "aqua:aws/aws-cli"}}

	t.Run("どの表のエントリも宣言と lock に当たれば、問題を返さない", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, orphanEntries(tools, locked, lockTables))
	})

	t.Run("4つの表の孤児を、表ごとに名前の順で名指す", func(t *testing.T) {
		t.Parallel()
		tables := sourceTables{
			short:        map[string]string{"zz": "aqua:o/zz", "actionlint": "aqua:rhysd/actionlint", "aa": "aqua:o/aa"},
			dist:         map[string]distSource{"core:gone": {"example.com", []string{"/"}}, "core:alsogone": {"example.com", []string{"/"}}},
			unverified:   map[string]string{"aqua:o/gone": "x", "aqua:o/alsogone": "x"},
			githubOwners: map[string]string{"zz": "x", "terraform-linters": "x", "aa": "x"},
		}

		assert.Equal(t, []string{
			"shortBackends の aa は mise.toml の [tools] にありません",
			"shortBackends の zz は mise.toml の [tools] にありません",
			"githubOwners の aa は mise.toml のどの github: の道具にも当たりません",
			"githubOwners の zz は mise.toml のどの github: の道具にも当たりません",
			"distSources の core:alsogone は mise.lock のどの backend にも当たりません",
			"distSources の core:gone は mise.lock のどの backend にも当たりません",
			"unverifiedSources の aqua:o/alsogone は mise.lock のどの backend にも当たりません",
			"unverifiedSources の aqua:o/gone は mise.lock のどの backend にも当たりません",
		}, orphanEntries(tools, locked, tables))
	})
}

func Test_lockedMakefile(t *testing.T) {
	t.Parallel()

	t.Run("道具を入れる行がどれも MISE_LOCKED=1 の mise install なら空を返す", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, lockedMakefile([]byte(soundHostToolsMake)))
	})

	t.Run("レシピの頭の @・+・- は外して読む", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, lockedMakefile([]byte("setup-host-tools-install:\n\t+MISE_LOCKED=1 mise install \"a@1\"\n\t-@mise reshim\n")))
	})

	t.Run("ほかの target と、レシピの外（コメント・変数の行）は mise を呼ばなければ見ない", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, lockedMakefile([]byte("## mise install は MISE_LOCKED で\nV = mise install x\nother:\n\t@echo x\n"+soundHostToolsMake)))
	})

	t.Run("壊れた形は理由を返す", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name, content, want string
		}{
			{"1行だけ付け忘れた", strings.Replace(soundHostToolsMake, "\t@MISE_LOCKED=1 mise install \"b@1\"", "\t@mise install \"b@1\"", 1), "読めない行"},
			{"代入を別の行へ移した", "setup-host-tools-install:\n\t@MISE_LOCKED=1 true\n\t@mise install \"a@1\"\n", "読めない行"},
			{"export で書き換える", "setup-host-tools-install:\n\texport MISE_LOCKED=0; MISE_LOCKED=1 mise install \"a@1\"\n", "読めない行"},
			{"値が 1 でない", "setup-host-tools-install:\n\t@MISE_LOCKED=0 mise install \"a@1\"\n", "読めない行"},
			{"保護の無い install を足した", soundHostToolsMake + "\t@mise install \"d@1\"\n", "読めない行"},
			{"; で別の呼び出しを続ける", "setup-host-tools-install:\n\t@MISE_LOCKED=1 mise install \"a@1\"; mise use \"b@1\"\n", "読めない行"},
			{"command で包む", strings.Replace(soundHostToolsMake, "\t@MISE_LOCKED=1 mise install \"b@1\"", "\t@command mise install \"b@1\"", 1), "読めない行"},
			{"引用符の中のシェルで入れる", strings.Replace(soundHostToolsMake, "\t@MISE_LOCKED=1 mise install \"b@1\"", "\t@sh -c \"mise install b@1\"", 1), "読めない行"},
			{"継続行の中の呼び出し", "setup-host-tools-install:\n\t@MISE_LOCKED=1 mise install \"a@1\" \\\n\t\t&& mise install \"b@1\"\n", "読めない行"},
			{"ほかの target で mise を呼ぶ", soundHostToolsMake + "other:\n\t@mise install \"d@1\"\n", "ほかの target"},
			{"道具を入れる行が無い", "setup-host-tools-install:\n\t@mise reshim\n", "ありません"},
			{"ほかの target で MISE_LOCKED だけを書く", soundHostToolsMake + "other:\n\t@MISE_LOCKED=0 true\n", "ほかの target"},
			{"版の無い install", "setup-host-tools-install:\n\t@MISE_LOCKED=1 mise install \"a\"\n", "読めない行"},
			{"引用符の無い install", "setup-host-tools-install:\n\t@MISE_LOCKED=1 mise install a@1\n", "読めない行"},
			{"空", "", "ありません"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				assert.Contains(t, lockedMakefile([]byte(tt.content)), tt.want)
			})
		}
	})
}
