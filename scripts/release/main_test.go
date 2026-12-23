package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/fakeexec"
	"terraform-aws-boilerplate/scripts/lib/releaserecord"
	"terraform-aws-boilerplate/scripts/lib/reporoot"
	"terraform-aws-boilerplate/scripts/lib/testenv"
	"terraform-aws-boilerplate/scripts/lib/xerrors"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	tagListCall       = "git tag"
	fetchTagsCall     = "git fetch --tags origin"
	annotateTagCall   = "git tag -a v1.2.4 " + fakeSHA + " --cleanup=verbatim -F .github/release/v1.2.4.md"
	tagPushCall       = "git push origin v1.2.4"
	releaseCreateCall = "gh release create v1.2.4 --repo o/r --verify-tag --title v1.2.4 --notes-file tmp/release/v1.2.4/notes.md"
	assetUploadCall   = "gh release upload v1.2.4 tmp/release/v1.2.4/release-record.json --repo o/r"
	assetGetCall      = "gh release download v1.2.4 --repo o/r --pattern release-record.json --output -"
	recordCall        = "record production v1.2.4"
	tipCall           = "git rev-parse --verify origin/production"
	fakeSHA           = "1111111111111111111111111111111111111111"
	fakeRecord        = "{\"record\": true}\n"
	fakeTable         = "## Release の記録（達成）\n"
	branchCreateCall  = "git switch -c release/v1.3.0 origin/production"
	branchPushCall    = "git push origin release/v1.3.0"
	defaultBranchCall = "gh repo edit --default-branch release/v1.3.0"
	statusCall        = "git status --porcelain"
)

var errFakeCommand = xerrors.New("fake command failed")

// fakeRunner は、git / gh を一切起動せず呼び出しの並びだけを控える実行器。
type fakeRunner struct {
	// calls は、run / output が呼ばれた順の「実行ファイル 引数...」表記。
	calls []string
	// outputs は、output が返す標準出力（キーは calls と同じ表記）。
	outputs map[string]string
	// failOn は、この表記の呼び出しだけを失敗させます（空なら常に成功）。
	failOn string
	// failSkip は、failOn の呼び出しを失敗させる前に成功させる回数（タグの前と後で同じ呼び出しがある段を分ける）。
	failSkip       int
	failSeen       int
	remoteBranches map[string]bool
	lsRemoteFails  bool
	// outputSeq は、呼ばれるたびに先頭から順に返す標準出力。最後の値を繰り返す。outputs より先に見る。
	outputSeq map[string][]string
	// remoteBranchSeq は、remoteBranchExists が呼ばれるたびに先頭から順に返す値。最後の値を繰り返す。
	remoteBranchSeq map[string][]bool
	// refs は、remoteRef が返す origin の ref の commit（無い ref は「無い」）。
	refs map[string]string
	// refSeq は、remoteRef が呼ばれるたびに先頭から順に返す commit（空は「無い」）。最後の値を繰り返す。refs より先に見る。
	refSeq map[string][]string
	// refFailOn は、この ref の remoteRef だけを照会できない誤りにします。
	refFailOn string
	// errOn は、この表記の output の呼び出しが返す誤り。標準出力は outputs の値を一緒に返す。
	errOn map[string]error
	// recordErr は、record が返す誤り（空なら、作業ディレクトリへ記録と表を書いて達成を返す）。
	recordErr error
}

func (f *fakeRunner) runner() runner {
	return runner{run: f.run, output: f.output, remoteBranchExists: f.remoteBranchExists, remoteRef: f.remoteRef, record: f.record}
}

// pop は、seq の key の列の先頭を返して進める。最後の値は残して繰り返す。
func pop[T any](seq map[string][]T, key string) (T, bool) {
	var zero T

	list, ok := seq[key]
	if !ok || len(list) == 0 {
		return zero, false
	}

	if len(list) > 1 {
		seq[key] = list[1:]
	}

	return list[0], true
}

// remoteRef は、照会を「ls-remote <ref>」として控え、refSeq・refs の commit を返す。
func (f *fakeRunner) remoteRef(ref string) (string, bool, error) {
	f.calls = append(f.calls, "ls-remote "+ref)
	if ref == f.refFailOn {
		return "", false, errRemoteRef
	}

	if sha, ok := pop(f.refSeq, ref); ok {
		return sha, sha != "", nil
	}

	sha, ok := f.refs[ref]

	return sha, ok, nil
}

// record は、記録の作成の代わりに、作業ディレクトリの tmp/release/<next> へ記録と表を書き、fakeSHA を返す。
func (f *fakeRunner) record(_ branchdecl.Branches, base, next string) (recordOut, error) {
	f.calls = append(f.calls, "record "+base+" "+next)
	if f.recordErr != nil {
		return recordOut{}, f.recordErr
	}

	dir := filepath.Join(recordDir, next)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return recordOut{}, err
	}

	if err := os.WriteFile(filepath.Join(dir, recordAsset), []byte(fakeRecord), 0o600); err != nil {
		return recordOut{}, err
	}

	note, err := os.ReadFile(notePath(next))
	if err != nil {
		return recordOut{}, err
	}

	notes, err := writeNotes(dir, string(note), fakeTable)

	return recordOut{SHA: fakeSHA, Record: filepath.Join(dir, recordAsset), Notes: notes, Body: []byte(fakeRecord), Repo: "o/r"}, err
}

// fails は、call が failOn で、成功させる回数 failSkip を使い切っていれば真を返す。
func (f *fakeRunner) fails(call string) bool {
	if call != f.failOn {
		return false
	}

	f.failSeen++

	return f.failSeen > f.failSkip
}

func (f *fakeRunner) run(s step) error {
	call := s.String()
	f.calls = append(f.calls, call)

	if f.fails(call) {
		return errFakeCommand
	}

	return nil
}

func (f *fakeRunner) output(name string, args ...string) (string, error) {
	call := step{name: name, args: args}.String()
	f.calls = append(f.calls, call)

	if f.fails(call) {
		return "", errFakeCommand
	}

	if err, ok := f.errOn[call]; ok {
		return f.outputs[call], err
	}

	if out, ok := pop(f.outputSeq, call); ok {
		return out, nil
	}

	return f.outputs[call], nil
}

// existsCall は、remoteBranchExists の照会の控えの表記。
func existsCall(branch string) string { return "git ls-remote --exit-code --heads origin " + branch }

var errLsRemote = xerrors.New("ls-remote に失敗しました")

// remoteBranchExists は、照会を「git ls-remote --exit-code --heads origin <branch>」として控える。
func (f *fakeRunner) remoteBranchExists(branch string) (bool, error) {
	f.calls = append(f.calls, existsCall(branch))

	if f.lsRemoteFails {
		return false, errLsRemote
	}

	if exists, ok := pop(f.remoteBranchSeq, branch); ok {
		return exists, nil
	}

	return f.remoteBranches[branch], nil
}

var testDecl = branchdecl.Branches{
	Deploy:      []branchdecl.DeployBranch{{Branch: "production", ReleaseBase: true}, {Branch: "develop"}},
	Lines:       branchdecl.Lines{Release: "release/", Hotfix: "hotfix/"},
	LineVersion: branchdecl.VersionForm,
	Revert:      "revert/",
}

// otherDecl は、基点と線の接頭辞を testDecl と違う名前にした宣言です。手順が名前を宣言から読むことを見る。
var otherDecl = branchdecl.Branches{
	Deploy:      []branchdecl.DeployBranch{{Branch: "main", ReleaseBase: true}},
	Lines:       branchdecl.Lines{Release: "rel/", Hotfix: "fix/"},
	LineVersion: branchdecl.VersionForm,
	Revert:      "revert/",
}

func taggableRunner() *fakeRunner {
	return &fakeRunner{outputs: map[string]string{tagListCall: "v1.2.3\n", tipCall: fakeSHA + "\n", assetGetCall: fakeRecord}}
}

// writeNote は、writeNoteFor を v1.2.4（taggableRunner の次のパッチ版）で呼ぶ。
func writeNote(t *testing.T) {
	t.Helper()
	writeNoteFor(t, "v1.2.4")
}

// writeNoteFor は、作業ディレクトリを一時ディレクトリへ移し、指定の版のリリースノートを置きます。
func writeNoteFor(t *testing.T, v string) {
	t.Helper()

	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, releaseNoteDir), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, notePath(v)), []byte("note\n"), 0o600))
	t.Chdir(dir)
}

func commands(steps []step) []string {
	got := make([]string, 0, len(steps))
	for _, s := range steps {
		got = append(got, s.String())
	}

	return got
}

// gitIn は、一時リポジトリに対して git を実行します。ホストの設定に左右されないよう
// 著者と署名を固定します。
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()

	base := []string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}

	//nolint:gosec // 引数は本ファイル内のリテラルと t.TempDir のパス
	out, err := exec.CommandContext(t.Context(), "git", append(base, args...)...).CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

// newRepo は、origin を自分自身へ向けた production ブランチ 1 本のリポジトリを用意します。
// origin がローカルパスなので、fetch も ls-remote も実際の GitHub には触れません。
func newRepo(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "production")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("x\n"), 0o600))
	gitIn(t, dir, "add", "README.md")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	gitIn(t, dir, "remote", "add", "origin", dir)
	gitIn(t, dir, "fetch", "-q", "--tags", "origin")

	return dir
}

func Test_latestVersion(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("数値順で比較するため v1.10.0 は v1.9.0 より新しい", func(t *testing.T) {
			t.Parallel()
			v, ok := latestVersion("v1.9.0\nv1.10.0\nv1.2.0\n")
			require.True(t, ok)
			assert.Equal(t, "v1.10.0", v.String())
		})

		t.Run("リリースタグ以外の行は無視する", func(t *testing.T) {
			t.Parallel()
			v, ok := latestVersion("v0.1.0\nnightly\nv1.0.0-rc1\nv0.2.0\n")
			require.True(t, ok)
			assert.Equal(t, "v0.2.0", v.String())
		})

		t.Run("major が大きいものを優先する", func(t *testing.T) {
			t.Parallel()
			v, ok := latestVersion("v2.0.0\nv1.99.99\n")
			require.True(t, ok)
			assert.Equal(t, "v2.0.0", v.String())
		})

		// major と minor が並んだ場合の順序が決まらないと、起点を取り違えて既存タグへ
		// 打ち直すか、番号を飛ばした次バージョンになる。
		t.Run("major と minor が同じなら patch が大きいものを優先する", func(t *testing.T) {
			t.Parallel()
			v, ok := latestVersion("v1.2.3\nv1.2.10\nv1.2.4\n")
			require.True(t, ok)
			assert.Equal(t, "v1.2.10", v.String())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("リリースタグが 1 つも無ければ見つからないと返す", func(t *testing.T) {
			t.Parallel()
			_, ok := latestVersion("nightly\nv1.0.0-rc1\n")
			assert.False(t, ok)
		})

		t.Run("出力が空でも見つからないと返す", func(t *testing.T) {
			t.Parallel()
			_, ok := latestVersion("")
			assert.False(t, ok)
		})
	})
}

func Test_bump(t *testing.T) {
	t.Parallel()

	base := version{Major: 1, Minor: 2, Patch: 3}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("patch は最下位だけを進める", func(t *testing.T) {
			t.Parallel()
			v, err := bump(base, "patch")
			require.NoError(t, err)
			assert.Equal(t, "v1.2.4", v.String())
		})

		t.Run("minor は patch を 0 へ戻す", func(t *testing.T) {
			t.Parallel()
			v, err := bump(base, "minor")
			require.NoError(t, err)
			assert.Equal(t, "v1.3.0", v.String())
		})

		t.Run("major は minor と patch を 0 へ戻す", func(t *testing.T) {
			t.Parallel()
			v, err := bump(base, "major")
			require.NoError(t, err)
			assert.Equal(t, "v2.0.0", v.String())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("未知の粒度は拒否する", func(t *testing.T) {
			t.Parallel()
			_, err := bump(base, "hotfix")
			require.ErrorIs(t, err, errUnknownBump)
			assert.Contains(t, err.Error(), "unknown -bump")
		})
	})
}

func Test_syncReleaseBaseSteps(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("基点のブランチを origin の最新へ揃えてからタグを取り直す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{
				"git fetch origin production",
				"git switch production",
				"git reset --hard origin/production",
				"git fetch --tags origin",
			}, commands(syncReleaseBaseSteps("production")))
		})
	})
}

func Test_tagSteps(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("固定した commit へのタグ作成 → push → GitHub Release → 記録の添付の順に並べる", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{
				annotateTagCall,
				tagPushCall,
				releaseCreateCall,
				assetUploadCall,
			}, commands(tagSteps("o/r", "v1.2.4", fakeSHA, notePath("v1.2.4"), "tmp/release/v1.2.4/notes.md", "tmp/release/v1.2.4/release-record.json")))
		})

		t.Run("タグ本文はリリースノート、Release 本文は表を連ねた本文を指す", func(t *testing.T) {
			t.Parallel()
			steps := tagSteps("o/r", "v9.9.9", fakeSHA, notePath("v9.9.9"), "n.md", "r.json")
			assert.Equal(t, ".github/release/v9.9.9.md", steps[0].args[len(steps[0].args)-1])
			assert.Equal(t, "n.md", steps[2].args[len(steps[2].args)-1])
		})

		t.Run("タグ本文はリリースノートを見出しまでそのまま持つ", func(t *testing.T) {
			t.Parallel()
			dir := newRepo(t)
			note := "# v1.2.4\n\n## 変更\n\n- 本文\n"
			require.NoError(t, os.MkdirAll(filepath.Join(dir, releaseNoteDir), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(dir, notePath("v1.2.4")), []byte(note), 0o600))

			gitIn(t, dir, append([]string{"-c", "tag.gpgsign=false"}, tagSteps("o/r", "v1.2.4", "HEAD", notePath("v1.2.4"), "", "")[0].args...)...)
			//nolint:gosec // 引数は本ファイル内のリテラルと t.TempDir のパス
			got, err := exec.CommandContext(t.Context(), "git", "-C", dir, "tag", "-l", "--format=%(contents)", "v1.2.4").Output()
			require.NoError(t, err)
			assert.Equal(t, note, strings.TrimSuffix(string(got), "\n"))
		})
	})
}

func Test_branchSteps(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("base から切って push した後にデフォルトブランチを変える", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{
				"git fetch origin production",
				"git switch -c release/v1.3.0 origin/production",
				"git push origin release/v1.3.0",
				"gh repo edit --default-branch release/v1.3.0",
			}, commands(branchSteps("production", "release/v1.3.0")))
		})

		t.Run("デフォルトブランチの切り替えは push の後に置く", func(t *testing.T) {
			t.Parallel()
			steps := branchSteps("production", "hotfix/v1.2.4")
			assert.Equal(t, "git", steps[2].name)
			assert.Equal(t, "gh", steps[3].name)
		})
	})
}

func Test_notePath(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("リリースノートは .github/release 配下の <version>.md", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, ".github/release/v1.0.0.md", notePath("v1.0.0"))
		})
	})
}

func Test_step_String(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("実行ファイル名と引数を空白で繋ぐ", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "git push origin v1.0.0", step{name: "git", args: []string{"push", "origin", "v1.0.0"}}.String())
		})

		t.Run("引数を持たない手順でも実行ファイル名が分かる", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, step{name: "gh"}.String(), "gh")
		})
	})
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("成功したコマンドはエラーを返さない", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, run(step{name: "git", args: []string{"--version"}}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		// どの手順で落ちたかが分からないと、途中まで進んだ状態から手作業で復旧できない。
		t.Run("失敗したコマンドはどの手順かを含めて返す", func(t *testing.T) {
			t.Parallel()
			err := run(step{name: "git", args: []string{"no-such-subcommand"}})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "failed: git no-such-subcommand")
		})
	})
}

func Test_runner_runAll(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("与えた手順を順に実行する", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			first, second := filepath.Join(dir, "first"), filepath.Join(dir, "second")
			require.NoError(t, hostRunner().runAll([]step{
				{name: "touch", args: []string{first}},
				{name: "touch", args: []string{second}},
			}))
			assert.FileExists(t, first)
			assert.FileExists(t, second)
		})

		t.Run("手順が無ければ何もせず成功する", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, hostRunner().runAll(nil))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		// 手順にはタグの push や Release の作成が並ぶため、失敗を跨いで進むと取り消せない。
		t.Run("失敗した時点で以降の手順を実行しない", func(t *testing.T) {
			t.Parallel()
			skipped := filepath.Join(t.TempDir(), "skipped")
			err := hostRunner().runAll([]step{
				{name: "git", args: []string{"no-such-subcommand"}},
				{name: "touch", args: []string{skipped}},
			})
			require.Error(t, err)
			assert.NoFileExists(t, skipped)
		})
	})
}

//nolint:paralleltest // t.Chdir でプロセスの作業ディレクトリを変えるため並列化不可
func Test_hostRunner(t *testing.T) {
	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("正常系", func(t *testing.T) {
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("run はホストのコマンドを実行する", func(t *testing.T) {
			require.NoError(t, hostRunner().run(step{name: "git", args: []string{"--version"}}))
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("output はホストのコマンドの標準出力を返す", func(t *testing.T) {
			got, err := hostRunner().output("echo", "v1.0.0")
			require.NoError(t, err)
			assert.Equal(t, "v1.0.0\n", got)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("remoteBranchExists はホストの git で origin のブランチを見る", func(t *testing.T) {
			t.Chdir(newRepo(t))

			got, err := hostRunner().remoteBranchExists("production")
			require.NoError(t, err)
			assert.True(t, got)

			missing, err := hostRunner().remoteBranchExists("release/v9.9.9")
			require.NoError(t, err)
			assert.False(t, missing)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("remoteRef はホストの git で origin の ref の commit を読む", func(t *testing.T) {
			dir := newRepo(t)
			t.Chdir(dir)

			got, found, err := hostRunner().remoteRef("refs/heads/production")
			require.NoError(t, err)
			assert.True(t, found)
			assert.Equal(t, gitOut(t, dir, "rev-parse", "HEAD"), got)
		})
	})
}

func Test_output(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		// 出力はタグ一覧と作業ツリーの汚れ判定の入力になるため、加工せずに渡す。
		t.Run("標準出力をそのまま返す", func(t *testing.T) {
			t.Parallel()
			got, err := output("echo", "hello")
			require.NoError(t, err)
			assert.Equal(t, "hello\n", got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("失敗したコマンドは引数まで含めて返す", func(t *testing.T) {
			t.Parallel()
			got, err := output("git", "no-such-subcommand")
			require.Error(t, err)
			assert.Empty(t, got)
			assert.Contains(t, err.Error(), "failed: git no-such-subcommand")
		})

		// `gh api --include` は失敗しても状態行を標準出力に出す。それを読めないと 422 を見分けられない。
		t.Run("失敗しても、それまでの標準出力を誤りと一緒に返し、標準エラー出力は誤りが持つ", func(t *testing.T) {
			t.Parallel()
			got, err := output("sh", "-c", "echo HTTP/2.0 422 x; echo boom >&2; exit 1")
			require.Error(t, err)
			assert.Equal(t, "HTTP/2.0 422 x\n", got)
			assert.Equal(t, "boom\n", exitStderr(err))
		})
	})
}

//nolint:paralleltest // t.Chdir でプロセスの作業ディレクトリを変えるため並列化不可
func Test_remoteBranchExists(t *testing.T) {
	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("正常系", func(t *testing.T) {
		// 既存ブランチを見落とすと、リリースブランチを取り違えたまま push まで進む。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("origin に同名ブランチがあれば真を返す", func(t *testing.T) {
			dir := newRepo(t)
			t.Chdir(dir)
			got, err := remoteBranchExists("production")
			require.NoError(t, err)
			assert.True(t, got)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("origin に無いブランチには偽を返す", func(t *testing.T) {
			dir := newRepo(t)
			t.Chdir(dir)
			got, err := remoteBranchExists("release/v9.9.9")
			require.NoError(t, err)
			assert.False(t, got)
		})
	})

	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("異常系", func(t *testing.T) {
		// **exit code 2 だけが「無い」である。** origin を解決できないときの 128 を
		// 「無い」と読むと、衝突しているブランチへ向かって取り消しの効かない手順が走る。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("origin を解決できなければ偽ではなくエラーを返す", func(t *testing.T) {
			dir := newRepo(t)
			t.Chdir(dir)
			gitIn(t, dir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "no-such-repo"))

			got, err := remoteBranchExists("production")
			require.Error(t, err)
			assert.False(t, got)
		})
	})
}

func Test_listTags(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("タグを取り直してから一覧を返す", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			out, err := listTags(f.runner())
			require.NoError(t, err)
			assert.Equal(t, "v1.2.3\n", out)
			assert.Equal(t, []string{fetchTagsCall, tagListCall}, f.calls)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("タグを取り直せなければ一覧を見ない", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{failOn: fetchTagsCall}

			_, err := listTags(f.runner())
			require.ErrorIs(t, err, errFakeCommand)
			assert.Equal(t, []string{fetchTagsCall}, f.calls)
		})

		t.Run("一覧を取得できなければエラーにする", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{failOn: tagListCall}

			_, err := listTags(f.runner())
			require.ErrorIs(t, err, errFakeCommand)
		})
	})
}

func Test_resolveExplicit(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("タグが 1 つも無ければ形だけを見て受け付ける", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{}

			v, err := resolveExplicit(f.runner(), "v0.1.0")
			require.NoError(t, err)
			assert.Equal(t, "v0.1.0", v.String())
			assert.Equal(t, []string{fetchTagsCall, tagListCall}, f.calls)
		})

		t.Run("最新のタグより patch が 1 つだけ新しい版を受け付ける", func(t *testing.T) {
			t.Parallel()

			v, err := resolveExplicit(taggableRunner().runner(), "v1.2.4")
			require.NoError(t, err)
			assert.Equal(t, "v1.2.4", v.String())
		})

		t.Run("最新のタグより新しい版を受け付ける", func(t *testing.T) {
			t.Parallel()

			v, err := resolveExplicit(taggableRunner().runner(), "v1.3.0")
			require.NoError(t, err)
			assert.Equal(t, "v1.3.0", v.String())
		})

		// 比較を数値で行わないと、v1.10.0 より v1.9.1 を新しいと読む。
		t.Run("最新のタグとの比較は数値で行う", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{outputs: map[string]string{tagListCall: "v1.9.0\n"}}

			_, err := resolveExplicit(f.runner(), "v1.10.0")
			require.NoError(t, err)
		})

		t.Run("リリースタグ以外のタグは比較に使わない", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{outputs: map[string]string{tagListCall: "nightly\nv9.0.0-rc1\n"}}

			_, err := resolveExplicit(f.runner(), "v0.1.0")
			require.NoError(t, err)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("空の版はタグを見ずに拒否する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			_, err := resolveExplicit(f.runner(), "")
			require.ErrorIs(t, err, errVersionFormat)
			assert.Empty(t, f.calls)
		})

		t.Run("接頭辞 v を欠く版は拒否する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			_, err := resolveExplicit(f.runner(), "1.3.0")
			require.ErrorIs(t, err, errVersionFormat)
			assert.Empty(t, f.calls)
		})

		t.Run("プレリリース付きの版は拒否する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			_, err := resolveExplicit(f.runner(), "v1.3.0-rc1")
			require.ErrorIs(t, err, errVersionFormat)
			assert.Empty(t, f.calls)
		})

		t.Run("前後に空白を含む版は拒否する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			_, err := resolveExplicit(f.runner(), " v1.3.0")
			require.ErrorIs(t, err, errVersionFormat)
			assert.Empty(t, f.calls)
		})

		t.Run("先頭に 0 を含む版は拒否する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			_, err := resolveExplicit(f.runner(), "v1.03.0")
			require.ErrorIs(t, err, errVersionFormat)
			assert.Empty(t, f.calls)
		})

		// 桁あふれは Atoi が上限へ丸めるので、丸めた版を受け付けると指定と違うタグ名になる。
		t.Run("int に収まらない桁の版は拒否する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			_, err := resolveExplicit(f.runner(), "v99999999999999999999.0.0")
			require.ErrorIs(t, err, errVersionFormat)
			assert.Empty(t, f.calls)
		})

		t.Run("既に在るタグは拒否する", func(t *testing.T) {
			t.Parallel()

			_, err := resolveExplicit(taggableRunner().runner(), "v1.2.3")
			require.ErrorIs(t, err, errVersionExists)
			assert.Contains(t, err.Error(), "v1.2.3")
		})

		// 先頭に 0 を含む既存のタグは文字列では一致しないので、同じ版を止めるのは順序の検査だけになる。
		t.Run("表記の違う既存のタグと同じ版は最新より新しくないとして拒否する", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{outputs: map[string]string{tagListCall: "v1.02.3\n"}}

			_, err := resolveExplicit(f.runner(), "v1.2.3")
			require.ErrorIs(t, err, errVersionNotNewer)
		})

		// 最新でないタグと同じ版も、最新より古いことより先に「既に在る」として返す。
		t.Run("最新でない既存のタグも既に在るとして拒否する", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{outputs: map[string]string{tagListCall: "v1.0.0\nv1.2.3\n"}}

			_, err := resolveExplicit(f.runner(), "v1.0.0")
			require.ErrorIs(t, err, errVersionExists)
		})

		t.Run("最新のタグより古い版は拒否する", func(t *testing.T) {
			t.Parallel()

			_, err := resolveExplicit(taggableRunner().runner(), "v1.2.2")
			require.ErrorIs(t, err, errVersionNotNewer)
			assert.Contains(t, err.Error(), "v1.2.3")
		})

		t.Run("タグを取り直せなければ一覧を見ずにエラーにする", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{failOn: fetchTagsCall}

			_, err := resolveExplicit(f.runner(), "v0.1.0")
			require.ErrorIs(t, err, errFakeCommand)
			assert.Equal(t, []string{fetchTagsCall}, f.calls)
		})

		t.Run("タグ一覧を取得できなければエラーにする", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{failOn: tagListCall}

			_, err := resolveExplicit(f.runner(), "v0.1.0")
			require.ErrorIs(t, err, errFakeCommand)
		})
	})
}

func Test_flagsSet(t *testing.T) {
	t.Parallel()

	newFlags := func() *flag.FlagSet {
		fs := flag.NewFlagSet("t", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		fs.String("bump", "", "")
		fs.String("version", "", "")

		return fs
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("指定されたフラグだけを返す", func(t *testing.T) {
			t.Parallel()
			fs := newFlags()
			require.NoError(t, fs.Parse([]string{"-version", "v0.1.0"}))

			assert.Equal(t, map[string]bool{"version": true}, flagsSet(fs))
		})

		// 空の -version を「指定なし」と読むと、-bump の経路へ黙って落ちる。
		t.Run("空文字の指定も指定ありに数える", func(t *testing.T) {
			t.Parallel()
			fs := newFlags()
			require.NoError(t, fs.Parse([]string{"-version", ""}))

			assert.Equal(t, map[string]bool{"version": true}, flagsSet(fs))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("何も指定されなければ空を返す", func(t *testing.T) {
			t.Parallel()
			fs := newFlags()
			require.NoError(t, fs.Parse(nil))

			assert.Empty(t, flagsSet(fs))
		})
	})
}

func Test_resolveTagVersion(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("-version が無ければ -bump で最新のタグから決める", func(t *testing.T) {
			t.Parallel()

			v, err := resolveTagVersion(taggableRunner().runner(), map[string]bool{"bump": true}, "minor", "")
			require.NoError(t, err)
			assert.Equal(t, "v1.3.0", v.String())
		})

		t.Run("-version があれば指定の版を返す", func(t *testing.T) {
			t.Parallel()

			v, err := resolveTagVersion((&fakeRunner{}).runner(), map[string]bool{"version": true}, "", "v0.1.0")
			require.NoError(t, err)
			assert.Equal(t, "v0.1.0", v.String())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("-version と -bump を同時に与えるとタグを見ずに拒否する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			_, err := resolveTagVersion(f.runner(), map[string]bool{"bump": true, "version": true}, "patch", "v1.3.0")
			require.ErrorIs(t, err, errVersionWithBump)
			assert.Empty(t, f.calls)
		})

		t.Run("タグが無いのに -bump だけを与えると初回の案内を返す", func(t *testing.T) {
			t.Parallel()

			_, err := resolveTagVersion((&fakeRunner{}).runner(), map[string]bool{"bump": true}, "patch", "")
			require.ErrorIs(t, err, errNoTag)
			assert.Contains(t, err.Error(), "make tag-version VERSION=vX.Y.Z")
		})

		t.Run("-version の検証に落ちればそのエラーを返す", func(t *testing.T) {
			t.Parallel()

			_, err := resolveTagVersion(taggableRunner().runner(), map[string]bool{"version": true}, "", "v1.2.3")
			require.ErrorIs(t, err, errVersionExists)
		})
	})
}

func Test_resolveNext(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		// origin のタグを取り直さずに判定すると、他所で打たれた最新タグを見落として
		// 既存のバージョンへ二重にタグを打つ。
		t.Run("タグを取り直してから最新のタグを起点に次バージョンを決める", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{outputs: map[string]string{tagListCall: "v1.2.3\nv1.10.0\n"}}

			current, next, err := resolveNext(f.runner(), "minor")
			require.NoError(t, err)
			assert.Equal(t, "v1.10.0", current.String())
			assert.Equal(t, "v1.11.0", next.String())
			assert.Equal(t, []string{fetchTagsCall, tagListCall}, f.calls)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("タグを取り直せなければタグ一覧を見ない", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{failOn: fetchTagsCall}

			_, _, err := resolveNext(f.runner(), "patch")
			require.ErrorIs(t, err, errFakeCommand)
			assert.Equal(t, []string{fetchTagsCall}, f.calls)
		})

		t.Run("タグ一覧を取得できなければエラーにする", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{failOn: tagListCall}

			_, _, err := resolveNext(f.runner(), "patch")
			require.ErrorIs(t, err, errFakeCommand)
		})

		t.Run("起点となるタグが無ければ初期タグを促す", func(t *testing.T) {
			t.Parallel()

			_, _, err := resolveNext((&fakeRunner{}).runner(), "patch")
			require.ErrorIs(t, err, errNoTag)
		})

		t.Run("未知の粒度は次バージョンを決めずに返す", func(t *testing.T) {
			t.Parallel()

			_, _, err := resolveNext(taggableRunner().runner(), "hotfix")
			require.ErrorIs(t, err, errUnknownBump)
		})
	})
}

//nolint:paralleltest // t.Chdir でプロセスの作業ディレクトリを変えるため並列化不可
func Test_runTag(t *testing.T) {
	// 作業ディレクトリを移さないので、t.Chdir を使う兄弟が終わった後で並列に走る。
	t.Run("基点のブランチは宣言から読み、そこへ合わせてからノートを見る", func(t *testing.T) {
		t.Parallel()
		f := taggableRunner()

		require.ErrorIs(t, runTag(f.runner(), otherDecl, []string{"-bump", "patch", "-next", "none"}), errNoReleaseNote)
		assert.Contains(t, f.calls, "git switch main")
		assert.Contains(t, f.calls, "git reset --hard origin/main")
		assert.NotContains(t, f.calls, "git switch production")
	})

	t.Run("宣言に基点が無ければ手順を 1 つも実行しない", func(t *testing.T) {
		t.Parallel()
		f := taggableRunner()

		require.ErrorIs(t, runTag(f.runner(), branchdecl.Branches{Lines: testDecl.Lines}, []string{"-bump", "patch", "-next", "none"}), errNoReleaseBase)
		assert.Empty(t, f.calls)
	})

	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("正常系", func(t *testing.T) {
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("production へ合わせ、ノートを確かめてからタグ・push・Release の順に進む", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.NoError(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}))
			assert.Equal(t, []string{
				fetchTagsCall,
				tagListCall,
				statusCall,
				"git fetch origin production",
				"git switch production",
				"git reset --hard origin/production",
				fetchTagsCall,
				recordCall,
				"git fetch origin production",
				tipCall,
				annotateTagCall,
				tagPushCall,
				releaseCreateCall,
				assetUploadCall,
				assetGetCall,
			}, f.calls)
			notes, err := os.ReadFile("tmp/release/v1.2.4/notes.md")
			require.NoError(t, err)
			assert.Equal(t, "note\n\n"+fakeTable, string(notes))
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("タグが無くても -version の版で -bump と同じ順に進む", func(t *testing.T) {
			writeNoteFor(t, "v0.1.0")
			f := &fakeRunner{outputs: map[string]string{tipCall: fakeSHA, "gh release download v0.1.0 --repo o/r --pattern release-record.json --output -": fakeRecord}}

			require.NoError(t, runTag(f.runner(), testDecl, []string{"-version", "v0.1.0", "-next", "none"}))
			assert.Equal(t, []string{
				fetchTagsCall,
				tagListCall,
				statusCall,
				"git fetch origin production",
				"git switch production",
				"git reset --hard origin/production",
				fetchTagsCall,
				"record production v0.1.0",
				"git fetch origin production",
				tipCall,
				"git tag -a v0.1.0 " + fakeSHA + " --cleanup=verbatim -F .github/release/v0.1.0.md",
				"git push origin v0.1.0",
				"gh release create v0.1.0 --repo o/r --verify-tag --title v0.1.0 --notes-file tmp/release/v0.1.0/notes.md",
				"gh release upload v0.1.0 tmp/release/v0.1.0/release-record.json --repo o/r",
				"gh release download v0.1.0 --repo o/r --pattern release-record.json --output -",
			}, f.calls)
		})
	})

	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("異常系", func(t *testing.T) {
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("タグが無いのに -bump だけでは production へ切り替える前に中止する", func(t *testing.T) {
			writeNote(t)
			f := &fakeRunner{}

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errNoTag)
			assert.NotContains(t, f.calls, "git switch production")
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("空の -version では手順を 1 つも実行しない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-version", "", "-next", "none"}), errVersionFormat)
			assert.Empty(t, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("-version と -bump の同時指定では手順を 1 つも実行しない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-version", "v1.2.4", "-next", "none"}), errVersionWithBump)
			assert.Empty(t, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("既に在る版の -version では production へ切り替える前に中止する", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-version", "v1.2.3", "-next", "none"}), errVersionExists)
			assert.NotContains(t, f.calls, "git switch production")
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("最新のタグより古い -version では production へ切り替える前に中止する", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-version", "v1.2.2", "-next", "none"}), errVersionNotNewer)
			assert.Equal(t, []string{fetchTagsCall, tagListCall}, f.calls)
		})

		// 空の -bump も指定に数えないと、-version だけが与えられたものとして黙って進む。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("空の -bump と -version の同時指定でも手順を 1 つも実行しない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "", "-version", "v1.2.4", "-next", "none"}), errVersionWithBump)
			assert.Empty(t, f.calls)
		})

		// 粒度の既定値を置くと、指定し忘れた tag が意図しない版のタグと Release を作る。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("-bump も -version も無ければ production へ切り替える前に中止する", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-next", "none"}), errUnknownBump)
			assert.Equal(t, []string{fetchTagsCall, tagListCall}, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("空の -bump では production へ切り替える前に中止する", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "", "-next", "none"}), errUnknownBump)
			assert.Equal(t, []string{fetchTagsCall, tagListCall}, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("解釈できないフラグでは手順を 1 つも実行しない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			err := runTag(f.runner(), testDecl, []string{"-no-such-flag"})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "failed to parse flags")
			assert.Empty(t, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("未知の粒度では production へ切り替える前に中止する", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "bogus", "-next", "none"}), errUnknownBump)
			assert.NotContains(t, f.calls, "git switch production")
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("production へ合わせられなければノートを見ずにタグを打たない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()
			f.failOn = "git reset --hard origin/production"

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errFakeCommand)
			assert.NotContains(t, f.calls, annotateTagCall)
		})

		// ノートはタグと Release の本文になるので、無いまま進むと本文の無いリリースが残る。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("production にノートが無ければ production へ合わせた後で中止する", func(t *testing.T) {
			t.Chdir(t.TempDir())
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errNoReleaseNote)
			assert.Contains(t, f.calls, "git switch production")
			assert.NotContains(t, f.calls, annotateTagCall)
			assert.NotContains(t, f.calls, tagPushCall)
			assert.NotContains(t, f.calls, releaseCreateCall)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("production のノートが空ならタグも push も Release も作らない", func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(dir, releaseNoteDir), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(dir, notePath("v1.2.4")), nil, 0o600))
			t.Chdir(dir)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errEmptyReleaseNote)
			assert.NotContains(t, f.calls, annotateTagCall)
			assert.NotContains(t, f.calls, tagPushCall)
			assert.NotContains(t, f.calls, releaseCreateCall)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("タグを作れなければ push も Release 作成も行わない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()
			f.failOn = annotateTagCall

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errFakeCommand)
			assert.NotContains(t, f.calls, tagPushCall)
			assert.NotContains(t, f.calls, releaseCreateCall)
		})

		// push できていないタグで Release を作ると、参照先の無いリリースが GitHub に残る。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("タグを push できなければ Release を作らない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()
			f.failOn = tagPushCall

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errFakeCommand)
			assert.NotContains(t, f.calls, releaseCreateCall)
		})

		// ADR-0601 決定25: 記録が未達なら、タグの作成の前に止まる。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("記録が未達ならタグも push も Release も作らない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()
			f.recordErr = errUnmet

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errUnmet)
			assert.Equal(t, []string{
				fetchTagsCall, tagListCall, statusCall,
				"git fetch origin production", "git switch production", "git reset --hard origin/production", fetchTagsCall,
				recordCall,
			}, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("ノートが無ければ記録を作らない", func(t *testing.T) {
			t.Chdir(t.TempDir())
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errNoReleaseNote)
			assert.NotContains(t, f.calls, recordCall)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("記録を作る間に基点の先頭が動いたらタグを打たない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()
			f.outputs[tipCall] = strings.Repeat("2", 40) + "\n"

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errBaseMoved)
			assert.Equal(t, []string{
				fetchTagsCall, tagListCall, statusCall,
				"git fetch origin production", "git switch production", "git reset --hard origin/production", fetchTagsCall,
				recordCall, "git fetch origin production", tipCall,
			}, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("基点の先頭を読めなければタグを打たない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()
			f.failOn = tipCall

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errFakeCommand)
			assert.NotContains(t, f.calls, annotateTagCall)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("Release を作れなければ記録を添えない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()
			f.failOn = releaseCreateCall

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errFakeCommand)
			assert.NotContains(t, f.calls, assetUploadCall)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("添えた記録を読み戻して手元と違えば失敗にする", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()
			f.outputs[assetGetCall] = "{}\n"

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errAssetMismatch)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("同じ版の別の実行がロックを持っていれば記録を作らない", func(t *testing.T) {
			writeNote(t)
			require.NoError(t, os.MkdirAll(recordDir, 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(recordDir, "v1.2.4.lock"), nil, 0o600))
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errLocked)
			assert.NotContains(t, f.calls, recordCall)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("公開の後にロックを解く", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.NoError(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}))
			assert.NoFileExists(t, filepath.Join(recordDir, "v1.2.4.lock"))
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("-resume と -version の同時指定では手順を 1 つも実行しない", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-resume", "v1.2.3", "-version", "v1.2.4"}), errResumeFlags)
			assert.Empty(t, f.calls)
		})
	})

	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("次の線の種別", func(t *testing.T) {
		zeroCalls := map[string]struct {
			args []string
			want error
		}{
			"-next が無い":                    {[]string{"-bump", "patch"}, errNextKind},
			"-next が空":                     {[]string{"-bump", "patch", "-next", ""}, errNextKind},
			"-next が未知の種別":                 {[]string{"-bump", "patch", "-next", "hotfix"}, errNextKind},
			"-version で -next が無い":         {[]string{"-version", "v1.2.4"}, errNextKind},
			"-resume-line で -next が none":  {[]string{"-resume-line", "v1.2.4", "-next", "none"}, errNextKind},
			"-resume-line で -next が無い":     {[]string{"-resume-line", "v1.2.4"}, errNextKind},
			"-resume-line と -bump の同時指定":   {[]string{"-resume-line", "v1.2.4", "-bump", "patch", "-next", "minor"}, errResumeLineFlags},
			"-resume と -next の同時指定":        {[]string{"-resume", "v1.2.4", "-next", "minor"}, errResumeFlags},
			"-resume と -resume-line の同時指定": {[]string{"-resume", "v1.2.4", "-resume-line", "v1.2.4"}, errResumeFlags},
		}
		for name, tc := range zeroCalls {
			//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
			t.Run(name+"なら git にも gh にも触れずに止まる", func(t *testing.T) {
				writeNote(t)
				f := lineRunner()

				require.ErrorIs(t, runTag(f.runner(), testDecl, tc.args), tc.want)
				assert.Empty(t, f.calls)
			})
		}

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("宣言に release の線の接頭辞が無ければ git にも gh にも触れずに止まる", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			decl := testDecl
			decl.Lines = branchdecl.Lines{Hotfix: "hotfix/"}

			require.ErrorIs(t, runTag(f.runner(), decl, []string{"-bump", "patch", "-next", "minor"}), errUnknownLine)
			assert.Empty(t, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("none ならデフォルトブランチを読まず、記録の読み戻しで終わる", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()

			require.NoError(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}))
			assert.Equal(t, assetGetCall, f.calls[len(f.calls)-1])
			assert.NotContains(t, f.calls, defaultReadCall)
			assert.NotContains(t, f.calls, lineCreateCall)
		})
	})

	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("次の線を切る", func(t *testing.T) {
		run := func(f *fakeRunner) error {
			return runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "minor"})
		}
		published := []string{annotateTagCall, tagPushCall, releaseCreateCall, assetUploadCall}

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("起動の前と記録の後に確かめ、タグと Release の後に固定した commit から refs API で線を作り、読み直す", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()

			require.NoError(t, run(f))
			assert.Equal(t, []string{
				fetchTagsCall, tagListCall, statusCall,
				"git fetch origin production", "git switch production", "git reset --hard origin/production", fetchTagsCall,
				ghRepoCall, remoteCall, pushURLCall, defaultReadCall, oldFetchCall, preLogCall, lineExistsCall,
				recordCall, "git fetch origin production", tipCall,
				defaultReadCall, oldFetchCall, logCall, lineExistsCall,
				annotateTagCall, tagPushCall, releaseCreateCall, assetUploadCall, assetGetCall,
				baseRefCall, defaultReadCall, oldFetchCall, logCall, lineExistsCall,
				lineCreateCall, lineDefaultCall,
				defaultReadCall, lineRefCall,
			}, f.calls)
			assert.Equal(t, append(slices.Clone(published), lineCreateCall, lineDefaultCall), writes(f.calls))
		})

		preDispatch := map[string]struct {
			setup func(f *fakeRunner)
			want  error
		}{
			"デフォルトブランチの線に、基点の先頭から届かない commit がある": {func(f *fakeRunner) { f.outputs[preLogCall] = "abc1234 未昇格\n" }, errUnpromoted},
			"origin に次の線が既にある":     {func(f *fakeRunner) { f.remoteBranches = map[string]bool{"release/v1.3.0": true} }, errBranchExists},
			"デフォルトブランチが hotfix の線": {func(f *fakeRunner) { f.outputSeq[defaultReadCall] = []string{"hotfix/v1.2.5\n"} }, errDefaultNotRelease},
			"デフォルトブランチが切る線より新しい線":  {func(f *fakeRunner) { f.outputSeq[defaultReadCall] = []string{"release/v1.4.0\n"} }, errNewerLine},
			"デフォルトブランチを読めない":       {func(f *fakeRunner) { f.outputSeq[defaultReadCall] = []string{"\n"} }, errDefaultBranch},
			"origin へ照会できない":       {func(f *fakeRunner) { f.lsRemoteFails = true }, errLsRemote},
			"origin と gh の対象が違う":   {func(f *fakeRunner) { f.outputs[ghRepoCall] = "other/r\n" }, errRepo},
		}
		for name, tc := range preDispatch {
			//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
			t.Run(name+"なら記録の workflow を起動せず、何も書かずに止まる", func(t *testing.T) {
				writeNote(t)
				f := lineRunner()
				tc.setup(f)

				require.ErrorIs(t, run(f), tc.want)
				assert.NotContains(t, f.calls, recordCall)
				assert.Empty(t, writes(f.calls))
			})
		}

		preTag := map[string]struct {
			setup func(f *fakeRunner)
			want  error
		}{
			"記録の間に、古い線へタグの commit から届かない commit が入った": {func(f *fakeRunner) { f.outputs[logCall] = "abc1234 未昇格\n" }, errUnpromoted},
			"記録の間に origin に次の線が現れた":                   {func(f *fakeRunner) { f.remoteBranchSeq = map[string][]bool{"release/v1.3.0": {false, true}} }, errBranchExists},
			"記録の間にデフォルトブランチが hotfix の線になった":           {func(f *fakeRunner) { f.outputSeq[defaultReadCall] = []string{oldLine + "\n", "hotfix/v1.2.5\n"} }, errDefaultNotRelease},
			"管理者の権限が無い":                               {func(f *fakeRunner) { f.recordErr = errPermission }, errPermission},
			"記録を作る間に基点が動いた":                           {func(f *fakeRunner) { f.outputs[tipCall] = strings.Repeat("2", 40) + "\n" }, errBaseMoved},
		}
		for name, tc := range preTag {
			//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
			t.Run(name+"ならタグを打たず、何も書かない", func(t *testing.T) {
				writeNote(t)
				f := lineRunner()
				tc.setup(f)

				err := run(f)
				require.ErrorIs(t, err, tc.want)
				if xerrors.Is(tc.want, errDefaultNotRelease) {
					assert.Contains(t, err.Error(), "NEXT=none")
				}
				assert.Contains(t, f.calls, recordCall)
				assert.Empty(t, writes(f.calls))
			})
		}

		// NEXT=none の打ち方は公開の前にだけ意味がある。公開の後に示すと、打ち直しを誘う。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("公開の前にデフォルトブランチが hotfix の線なら、NEXT=none の打ち方を示す", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			f.outputSeq[defaultReadCall] = []string{"hotfix/v1.2.5\n"}

			err := run(f)
			require.ErrorIs(t, err, errDefaultNotRelease)
			assert.Contains(t, err.Error(), "NEXT=none")
			assert.Empty(t, writes(f.calls))
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("公開の後にデフォルトブランチが hotfix の線になれば、NEXT=none を示さず branch-<種別> を示す", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			f.outputSeq[defaultReadCall] = []string{oldLine + "\n", oldLine + "\n", "hotfix/v1.2.5\n"}
			delete(f.refs, lineRef)

			err := run(f)
			require.ErrorIs(t, err, errDefaultNotRelease)
			require.ErrorIs(t, err, errLineStale)
			assert.Contains(t, err.Error(), "hotfix/v1.2.5")
			assert.NotContains(t, err.Error(), "NEXT=none")
			assert.Equal(t, published, writes(f.calls))
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("作業ツリーが汚れていれば基点へ合わせる前に止まる", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			f.outputs[statusCall] = " M main.go\n"

			require.ErrorIs(t, run(f), errDirtyWorktree)
			assert.Equal(t, []string{fetchTagsCall, tagListCall, statusCall, "git status --short"}, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("none でも作業ツリーが汚れていれば基点へ合わせる前に止まる", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			f.outputs[statusCall] = "?? x\n"

			require.ErrorIs(t, runTag(f.runner(), testDecl, []string{"-bump", "patch", "-next", "none"}), errDirtyWorktree)
			assert.NotContains(t, f.calls, "git reset --hard origin/production")
		})

		// 公開の段が失敗すれば、線の段へ進まない。
		publishFails := map[string]struct {
			setup  func(f *fakeRunner)
			want   error
			writes []string
		}{
			"Release を作れない":  {func(f *fakeRunner) { f.failOn = releaseCreateCall }, errFakeCommand, published[:3]},
			"記録を添えられない":      {func(f *fakeRunner) { f.failOn = assetUploadCall }, errFakeCommand, published},
			"添えた記録を読み戻せない":   {func(f *fakeRunner) { f.failOn = assetGetCall }, errFakeCommand, published},
			"添えた記録が手元の記録と違う": {func(f *fakeRunner) { f.outputs[assetGetCall] = "{}\n" }, errAssetMismatch, published},
		}
		for name, tc := range publishFails {
			//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
			t.Run(name+"なら線を作らず、デフォルトブランチも切り替えない", func(t *testing.T) {
				writeNote(t)
				f := lineRunner()
				tc.setup(f)

				err := run(f)
				require.ErrorIs(t, err, tc.want)
				require.NotErrorIs(t, err, errLineIncomplete)
				assert.Equal(t, tc.writes, writes(f.calls))
			})
		}

		postTag := map[string]struct {
			setup  func(f *fakeRunner)
			want   error
			last   string
			writes []string
		}{
			"タグの後に古い線を取り直せない":         {func(f *fakeRunner) { f.failOn, f.failSkip = oldFetchCall, 2 }, errFakeCommand, oldFetchCall, published},
			"refs API が 422 でない失敗を返す": {func(f *fakeRunner) { f.errOn = map[string]error{lineCreateCall: errAPI500} }, errAPI500, lineCreateCall, append(slices.Clone(published), lineCreateCall)},
			"デフォルトブランチを切り替えられない":      {func(f *fakeRunner) { f.failOn = lineDefaultCall }, errFakeCommand, lineDefaultCall, append(slices.Clone(published), lineCreateCall, lineDefaultCall)},
			"タグの後に origin に線が現れた":     {func(f *fakeRunner) { f.remoteBranchSeq = map[string][]bool{"release/v1.3.0": {false, false, true}} }, errBranchExists, lineExistsCall, published},
			"読み直したデフォルトブランチが古い線のまま":   {func(f *fakeRunner) { f.outputSeq[defaultReadCall] = []string{oldLine + "\n"} }, errLineMismatch, lineRefCall, append(slices.Clone(published), lineCreateCall, lineDefaultCall)},
			"読み直した線が origin に無い":      {func(f *fakeRunner) { delete(f.refs, lineRef) }, errLineMismatch, lineRefCall, append(slices.Clone(published), lineCreateCall, lineDefaultCall)},
			"読み直す線を origin へ照会できない":   {func(f *fakeRunner) { f.refFailOn = lineRef }, errRemoteRef, lineRefCall, append(slices.Clone(published), lineCreateCall, lineDefaultCall)},
		}
		for name, tc := range postTag {
			//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
			t.Run(name+"なら、タグを打ち直さず tag-line-resume を示して止まる", func(t *testing.T) {
				writeNote(t)
				f := lineRunner()
				tc.setup(f)

				err := run(f)
				require.ErrorIs(t, err, tc.want)
				require.ErrorIs(t, err, errLineIncomplete)
				assert.Contains(t, err.Error(), "make tag-line-resume VERSION=v1.2.4 NEXT=minor")
				assert.Equal(t, tc.writes, writes(f.calls))
				assert.Equal(t, tc.last, f.calls[len(f.calls)-1])
			})
		}

		// 状態は状態行で決める。診断の文に「(HTTP 422)」が混じっていても、作成済みとして読まない。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("refs API の状態が 500 で、診断にだけ (HTTP 422) が混じっていれば、線を照会せず切り替えずにその誤り", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			injected := apiFails(f, http.StatusInternalServerError, "gh: proxy saw (HTTP 422) then failed (HTTP 500)")

			err := run(f)
			require.ErrorIs(t, err, injected)
			require.ErrorIs(t, err, errLineIncomplete)
			assert.Equal(t, append(slices.Clone(published), lineCreateCall), writes(f.calls))
			assert.Equal(t, lineCreateCall, f.calls[len(f.calls)-1])
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("refs API が 422 を返し、線がタグの commit に在れば、作成済みとして切り替えと確かめへ進む", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			_ = apiFails(f, http.StatusUnprocessableEntity, "gh: Reference already exists (HTTP 422)")

			require.NoError(t, run(f))
			assert.Equal(t, []string{lineCreateCall, lineRefCall, lineDefaultCall, defaultReadCall, lineRefCall}, f.calls[len(f.calls)-5:])
			assert.Equal(t, append(slices.Clone(published), lineCreateCall, lineDefaultCall), writes(f.calls))
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("refs API が 422 を返し、線が別の commit なら、切り替えずに人の判断を求める", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			_ = apiFails(f, http.StatusUnprocessableEntity, "gh: Reference already exists (HTTP 422)")
			f.refs[lineRef] = strings.Repeat("2", 40)

			err := run(f)
			require.ErrorIs(t, err, errLineHead)
			require.ErrorIs(t, err, errLineDecision)
			require.NotErrorIs(t, err, errLineStale)
			assert.NotContains(t, err.Error(), "make branch-minor で")
			assert.Contains(t, err.Error(), "観測 "+strings.Repeat("2", 40))
			assert.Equal(t, append(slices.Clone(published), lineCreateCall), writes(f.calls))
		})

		stale := map[string]struct {
			setup func(f *fakeRunner)
			want  error
		}{
			"タグの後に基点が動いた":            {func(f *fakeRunner) { f.refs[baseRef] = strings.Repeat("2", 40) }, errLineBaseMoved},
			"タグの後に古い線へ昇格していない変更が入った": {func(f *fakeRunner) { f.outputSeq[logCall] = []string{"", "abc1234 未昇格\n"} }, errUnpromoted},
		}
		for name, tc := range stale {
			//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
			t.Run(name+"なら、線を切らず branch-<種別> を示して止まる", func(t *testing.T) {
				writeNote(t)
				f := lineRunner()
				tc.setup(f)
				delete(f.refs, lineRef)

				err := run(f)
				require.ErrorIs(t, err, tc.want)
				require.ErrorIs(t, err, errLineStale)
				require.NotErrorIs(t, err, errLineIncomplete)
				assert.Contains(t, err.Error(), "make branch-minor")
				assert.Contains(t, err.Error(), "v1.2.4")
				assert.Equal(t, published, writes(f.calls))
				assert.Equal(t, lineRefCall, f.calls[len(f.calls)-1])
			})
		}

		// branch-* を示す前に予定の線を照会する。線が在れば branch-* は同じ名前の線を作れない。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("タグの後に基点が動き、予定の線が別の commit に在れば、期待と観測を出して人の判断を求め、何も書かない", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			f.refs[baseRef] = strings.Repeat("2", 40)
			f.refs[lineRef] = strings.Repeat("3", 40)

			err := run(f)
			require.ErrorIs(t, err, errLineDecision)
			require.ErrorIs(t, err, errLineHead)
			require.ErrorIs(t, err, errLineBaseMoved)
			require.NotErrorIs(t, err, errLineStale)
			assert.Contains(t, err.Error(), "期待 "+fakeSHA+"・観測 "+strings.Repeat("3", 40))
			assert.Equal(t, published, writes(f.calls))
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("タグの後に基点が動き、予定の線がタグの commit に在れば、デフォルトブランチの状態から切り替えて確かめる", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			f.refs[baseRef] = strings.Repeat("2", 40)
			f.outputs[permCall] = `{"admin":true,"push":true}`

			require.NoError(t, run(f))
			assert.Equal(t, append(slices.Clone(published), lineDefaultCall), writes(f.calls))
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("タグの後に基点が動き、予定の線を照会できなければ、branch-* を示さず tag-line-resume を示す", func(t *testing.T) {
			writeNote(t)
			f := lineRunner()
			f.refs[baseRef] = strings.Repeat("2", 40)
			f.refFailOn = lineRef

			err := run(f)
			require.ErrorIs(t, err, errRemoteRef)
			require.ErrorIs(t, err, errLineIncomplete)
			require.NotErrorIs(t, err, errLineStale)
			assert.Equal(t, published, writes(f.calls))
		})
	})
}

// errAPI500 は、refs API が 422 でない失敗を返したときの誤り。
var errAPI500 = ghExit("gh: Server Error (HTTP 500)")

// readCalls は、外へ書き込まないと分かっている呼び出し（照会と、基点へ合わせる手元の同期）。
var readCalls = []string{
	fetchTagsCall, tagListCall, statusCall, "git status --short",
	"git fetch origin production", "git switch production", "git reset --hard origin/production",
	ghRepoCall, remoteCall, pushURLCall, defaultReadCall, permCall, oldFetchCall, logCall, preLogCall,
	lineExistsCall, baseRefCall, lineRefCall, tagRefCall, recordCall, tipCall, assetGetCall,
	tagCommitCall, tagTreeCall, releaseViewCall,
}

// writes は、calls のうち readCalls に無い呼び出しを、呼ばれた順に返す。書き込みと、知らない呼び出しの両方が残るので、
// 余分な書き込みも見落とさない。
func writes(calls []string) []string {
	got := []string{}

	for _, c := range calls {
		if !slices.Contains(readCalls, c) {
			got = append(got, c)
		}
	}

	return got
}

const (
	oldLine         = "release/v1.2.4"
	baseRef         = "refs/heads/production"
	lineRef         = "refs/heads/release/v1.3.0"
	tagRef          = "refs/tags/v1.2.4"
	baseRefCall     = "ls-remote " + baseRef
	lineRefCall     = "ls-remote " + lineRef
	tagRefCall      = "ls-remote " + tagRef
	defaultReadCall = "gh api repos/o/r --jq .default_branch"
	permCall        = "gh api repos/o/r --jq .permissions"
	oldFetchCall    = "git fetch origin " + oldLine
	logCall         = "git log --format=%h %s " + fakeSHA + "..origin/" + oldLine
	preLogCall      = "git log --format=%h %s origin/production..origin/" + oldLine
	lineCreateCall  = "gh api --include -X POST repos/o/r/git/refs -f ref=refs/heads/release/v1.3.0 -f sha=" + fakeSHA
	lineDefaultCall = "gh repo edit o/r --default-branch release/v1.3.0"
	lineExistsCall  = "git ls-remote --exit-code --heads origin release/v1.3.0"
)

// lineRunner は、v1.2.4 のタグを打って次の線 release/v1.3.0 を切れる状態の runner を返す。デフォルトブランチは
// 古い線 release/v1.2.4 で、線を切った後の読み直しでだけ release/v1.3.0 を返す。
func lineRunner() *fakeRunner {
	f := taggableRunner()
	f.outputSeq = map[string][]string{defaultReadCall: {oldLine + "\n", oldLine + "\n", oldLine + "\n", "release/v1.3.0\n"}}
	f.refs = map[string]string{baseRef: fakeSHA, lineRef: fakeSHA}
	f.outputs[ghRepoCall] = "o/r\n"
	f.outputs[remoteCall] = "git@github.com:o/r.git\n"
	f.outputs[pushURLCall] = "git@github.com:o/r.git\n"

	return f
}

func Test_runBranch(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("衝突も汚れも無ければブランチを切って push しデフォルトブランチを移す", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			require.NoError(t, runBranch(f.runner(), testDecl, []string{"-bump", "minor"}))
			assert.Equal(t, []string{
				fetchTagsCall,
				tagListCall,
				existsCall("release/v1.3.0"),
				"git status --porcelain",
				"git fetch origin production",
				branchCreateCall,
				branchPushCall,
				defaultBranchCall,
			}, f.calls)
		})

		t.Run("線の役割と分岐元はフラグで差し替えられる", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			require.NoError(t, runBranch(f.runner(), testDecl, []string{"-bump", "patch", "-line", "hotfix", "-base", "staging"}))
			assert.Contains(t, f.calls, "git switch -c hotfix/v1.2.4 origin/staging")
			assert.Contains(t, f.calls, "gh repo edit --default-branch hotfix/v1.2.4")
		})

		t.Run("線の接頭辞と既定の分岐元は宣言から読む", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			require.NoError(t, runBranch(f.runner(), otherDecl, []string{"-bump", "patch", "-line", "hotfix"}))
			assert.Contains(t, f.calls, "git switch -c fix/v1.2.4 origin/main")
			assert.Contains(t, f.calls, "gh repo edit --default-branch fix/v1.2.4")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("未知の線の役割では origin へ触れる前に中止する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			err := runBranch(f.runner(), testDecl, []string{"-bump", "patch", "-line", "release/"})
			require.ErrorIs(t, err, errUnknownLine)
			assert.ErrorContains(t, err, "release / hotfix")
			assert.Empty(t, f.calls)
		})

		t.Run("接頭辞を受ける -prefix は無い", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			require.ErrorContains(t, runBranch(f.runner(), testDecl, []string{"-bump", "patch", "-prefix", "hotfix"}), "failed to parse flags")
			assert.Empty(t, f.calls)
		})

		t.Run("接頭辞の無い線の役割では origin へ触れる前に中止する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()
			decl := testDecl
			decl.Lines = branchdecl.Lines{Release: "release/"}

			require.ErrorIs(t, runBranch(f.runner(), decl, []string{"-bump", "patch", "-line", "hotfix"}), errUnknownLine)
			assert.Empty(t, f.calls)
		})

		t.Run("宣言に基点が無ければ手順を 1 つも実行しない", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			require.ErrorIs(t, runBranch(f.runner(), branchdecl.Branches{Lines: testDecl.Lines}, []string{"-bump", "patch"}), errNoReleaseBase)
			assert.Empty(t, f.calls)
		})

		// **「無い」と「確認できなかった」を畳むと、ここが通ってしまう。** 照会に失敗した
		// だけで「衝突なし」と読み、取り消しの効かない手順へ進む。
		t.Run("origin へ照会できなければ手順を 1 つも実行しない", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()
			f.lsRemoteFails = true

			err := runBranch(f.runner(), testDecl, []string{"-bump", "patch"})
			require.ErrorIs(t, err, errLsRemote)
			assert.NotContains(t, f.calls, branchCreateCall)
			assert.NotContains(t, f.calls, branchPushCall)
			assert.NotContains(t, f.calls, defaultBranchCall)
		})

		t.Run("解釈できないフラグでは手順を 1 つも実行しない", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()

			err := runBranch(f.runner(), testDecl, []string{"-no-such-flag"})
			require.Error(t, err)
			assert.Contains(t, err.Error(), "failed to parse flags")
			assert.Empty(t, f.calls)
		})

		// タグ不在は tag 側と原因が同じでも復旧手順が違うため、案内を差し替える。
		t.Run("起点となるタグが無ければ初期タグ作成の案内へ差し替える", func(t *testing.T) {
			t.Parallel()

			err := runBranch((&fakeRunner{}).runner(), testDecl, []string{"-bump", "patch"})
			require.ErrorIs(t, err, errNoTagForBranch)
			require.NotErrorIs(t, err, errNoTag)
			assert.Contains(t, err.Error(), "make tag-version VERSION=vX.Y.Z")
		})

		// 差し替えるのはタグ不在だけ。取得そのものの失敗まで案内へ丸めると原因が消える。
		t.Run("タグの取得に失敗した場合は案内へ差し替えない", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{failOn: tagListCall}

			err := runBranch(f.runner(), testDecl, []string{"-bump", "patch"})
			require.ErrorIs(t, err, errFakeCommand)
			require.NotErrorIs(t, err, errNoTagForBranch)
		})

		t.Run("origin に同名ブランチが既にあればブランチを切らずに中止する", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()
			f.remoteBranches = map[string]bool{"release/v1.3.0": true}

			require.ErrorIs(t, runBranch(f.runner(), testDecl, []string{"-bump", "minor"}), errBranchExists)
			assert.NotContains(t, f.calls, "git status --porcelain")
			assert.NotContains(t, f.calls, branchCreateCall)
		})

		t.Run("作業ツリーの状態を取得できなければブランチを切らない", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()
			f.failOn = "git status --porcelain"

			require.ErrorIs(t, runBranch(f.runner(), testDecl, []string{"-bump", "minor"}), errFakeCommand)
			assert.NotContains(t, f.calls, branchCreateCall)
		})

		// 未コミットの変更を抱えたままブランチを切ると、切り替え先へ変更が付いて回る。
		t.Run("作業ツリーが汚れていれば中止し何が汚れているかを見せる", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()
			f.outputs["git status --porcelain"] = " M main.go\n"

			require.ErrorIs(t, runBranch(f.runner(), testDecl, []string{"-bump", "minor"}), errDirtyWorktree)
			assert.Contains(t, f.calls, "git status --short")
			assert.NotContains(t, f.calls, branchCreateCall)
		})

		t.Run("ブランチを push できなければデフォルトブランチを移さない", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()
			f.failOn = branchPushCall

			require.ErrorIs(t, runBranch(f.runner(), testDecl, []string{"-bump", "minor"}), errFakeCommand)
			assert.NotContains(t, f.calls, defaultBranchCall)
		})
	})
}

func Test_parseFlags(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("フラグを解釈して値を取り込む", func(t *testing.T) {
			t.Parallel()
			fs := flag.NewFlagSet("tag", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			bumpKind := fs.String("bump", "", "")

			require.NoError(t, parseFlags(fs, []string{"-bump", "minor"}))
			assert.Equal(t, "minor", *bumpKind)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ヘルプ要求は通常のエラーと区別して返す", func(t *testing.T) {
			t.Parallel()
			fs := flag.NewFlagSet("tag", flag.ContinueOnError)
			fs.SetOutput(io.Discard)

			err := parseFlags(fs, []string{"-h"})

			require.ErrorIs(t, err, errHelpRequested)
		})

		t.Run("未知のフラグはヘルプ要求と混同せずエラーにする", func(t *testing.T) {
			t.Parallel()
			fs := flag.NewFlagSet("tag", flag.ContinueOnError)
			fs.SetOutput(io.Discard)

			err := parseFlags(fs, []string{"-bogus"})

			require.Error(t, err)
			assert.NotErrorIs(t, err, errHelpRequested)
		})
	})
}

//nolint:paralleltest // t.Chdir を使うため並列化不可
func Test_execute(t *testing.T) {
	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("正常系", func(t *testing.T) {
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("tag はタグ作成の手順へ振り分ける", func(t *testing.T) {
			writeNote(t)
			f := taggableRunner()

			require.NoError(t, execute(f.runner(), testDecl, []string{"tag", "-bump", "patch", "-next", "none"}))
			assert.Contains(t, f.calls, annotateTagCall)
			assert.Contains(t, f.calls, tagPushCall)
			assert.Contains(t, f.calls, releaseCreateCall)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("tag -resume-line は線の再開の手順へ振り分け、タグを打たない", func(t *testing.T) {
			t.Chdir(t.TempDir())
			f := publishedRunner(t)

			require.NoError(t, execute(f.runner(), testDecl, []string{"tag", "-resume-line", "v1.2.4", "-next", "minor"}))
			assert.Contains(t, f.calls, lineDefaultCall)
			assert.NotContains(t, f.calls, annotateTagCall)
			assert.NotContains(t, f.calls, tagPushCall)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("branch はブランチ作成の手順へ振り分ける", func(t *testing.T) {
			f := taggableRunner()

			require.NoError(t, execute(f.runner(), testDecl, []string{"branch", "-bump", "minor"}))
			assert.Contains(t, f.calls, branchCreateCall)
			assert.Contains(t, f.calls, branchPushCall)
			assert.Contains(t, f.calls, defaultBranchCall)
		})

		// ヘルプを異常終了にすると、同じリポジトリの他ツールと終了コードが食い違う。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("tag のヘルプ要求は失敗にせず手順を 1 つも実行しない", func(t *testing.T) {
			f := taggableRunner()

			require.NoError(t, execute(f.runner(), testDecl, []string{"tag", "-h"}))
			assert.Empty(t, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("branch のヘルプ要求は失敗にせず手順を 1 つも実行しない", func(t *testing.T) {
			f := taggableRunner()

			require.NoError(t, execute(f.runner(), testDecl, []string{"branch", "-h"}))
			assert.Empty(t, f.calls)
		})
	})

	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("異常系", func(t *testing.T) {
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("サブコマンドが無ければ使い方を示して手順を 1 つも実行しない", func(t *testing.T) {
			f := taggableRunner()

			require.ErrorIs(t, execute(f.runner(), testDecl, nil), errUsage)
			assert.Empty(t, f.calls)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("未知のサブコマンドでは手順を 1 つも実行しない", func(t *testing.T) {
			f := taggableRunner()

			require.ErrorIs(t, execute(f.runner(), testDecl, []string{"bogus"}), errUnknownSubcommand)
			assert.Empty(t, f.calls)
		})

		// ヘルプ要求だけを飲み込む。失敗まで飲み込むと、タグを打てていないのに 0 で終わる。
		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("tag の失敗はヘルプ要求と区別してそのまま返す", func(t *testing.T) {
			require.ErrorIs(t, execute((&fakeRunner{}).runner(), testDecl, []string{"tag", "-bump", "patch", "-next", "none"}), errNoTag)
		})

		//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
		t.Run("branch の失敗はヘルプ要求と区別してそのまま返す", func(t *testing.T) {
			require.ErrorIs(t, execute((&fakeRunner{}).runner(), testDecl, []string{"branch", "-bump", "patch"}), errNoTagForBranch)
		})
	})
}

func Test_start(t *testing.T) {
	t.Parallel()

	withDecl := func(t *testing.T, body string) func() (string, error) {
		t.Helper()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.Dir(branchdecl.File)), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, branchdecl.File), []byte(body), 0o600))
		return func() (string, error) { return dir, nil }
	}
	same := withDecl(t, `{"deploy": [{"branch": "production", "release_base": true}, {"branch": "staging"}, {"branch": "develop"}], "lines": {"release": "release/", "hotfix": "hotfix/"}, "line_version": "v<major>.<minor>.<patch>", "revert": "revert/"}`)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("直下で宣言を読めれば execute へ進む", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{}

			require.ErrorIs(t, start(f.runner(), nil, same, same), errUsage)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			args []string
			want error
		}{
			"-next が無い":                   {[]string{"tag", "-bump", "patch"}, errNextKind},
			"-next が未知の種別":                {[]string{"tag", "-bump", "patch", "-next", "bogus"}, errNextKind},
			"-resume-line で -next が none": {[]string{"tag", "-resume-line", "v1.2.4", "-next", "none"}, errNextKind},
			"-resume と -next の同時指定":       {[]string{"tag", "-resume", "v1.2.4", "-next", "minor"}, errResumeFlags},
			"-version と -bump の同時指定":      {[]string{"tag", "-version", "v1.2.4", "-bump", "patch", "-next", "none"}, errVersionWithBump},
			"余分な引数の後ろに排他のフラグ":             {[]string{"tag", "-version", "v1.2.4", "-next", "none", "stray", "-resume", "v1.2.3"}, errExtraArgs},
		} {
			t.Run(name+"なら直下を解決する前に止まる", func(t *testing.T) {
				t.Parallel()
				f := &fakeRunner{}
				getwdCalls, toplevelCalls := 0, 0
				getwd := func() (string, error) { getwdCalls++; return same() }
				toplevel := func() (string, error) { toplevelCalls++; return same() }

				require.ErrorIs(t, start(f.runner(), tc.args, getwd, toplevel), tc.want)
				assert.Empty(t, f.calls)
				assert.Zero(t, toplevelCalls)
				assert.Zero(t, getwdCalls)
			})
		}

		t.Run("直下でなければ手順を 1 つも実行しない", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{}
			other := t.TempDir()
			sub := func() (string, error) { return other, nil }

			require.ErrorIs(t, start(f.runner(), []string{"tag", "-bump", "patch", "-next", "none"}, sub, same), reporoot.ErrNotRoot)
			assert.Empty(t, f.calls)
		})

		t.Run("直下の宣言が壊れていれば手順を 1 つも実行しない", func(t *testing.T) {
			t.Parallel()
			f := taggableRunner()
			broken := withDecl(t, `{"lines": ["release/"]}`)

			require.ErrorIs(t, start(f.runner(), []string{"tag", "-bump", "patch", "-next", "none"}, broken, broken), branchdecl.ErrDeclaration)
			assert.Empty(t, f.calls)
		})

		t.Run("直下に宣言が無ければ手順を 1 つも実行しない", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{}
			empty := t.TempDir()
			bare := func() (string, error) { return empty, nil }

			require.ErrorIs(t, start(f.runner(), []string{"tag", "-bump", "patch", "-next", "none"}, bare, bare), os.ErrNotExist)
			assert.Empty(t, f.calls)
		})

		t.Run("直下を解決できなければ手順を 1 つも実行しない", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{}
			unresolved := func() (string, error) { return "", reporoot.ErrNoToplevel }

			require.ErrorIs(t, start(f.runner(), []string{"tag", "-bump", "patch", "-next", "none"}, same, unresolved), reporoot.ErrNoToplevel)
			assert.Empty(t, f.calls)
		})
	})
}

func Test_checkReleaseNote(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, body string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "v1.2.4.md")
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		return path
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("本文のあるノートを受け付ける", func(t *testing.T) {
			t.Parallel()

			require.NoError(t, checkReleaseNote(write(t, "# v1.2.4\n")))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("無ければ errNoReleaseNote を返す", func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "v1.2.4.md")

			err := checkReleaseNote(path)
			require.ErrorIs(t, err, errNoReleaseNote)
			assert.Contains(t, err.Error(), path)
		})

		// git tag -F にディレクトリを渡すと、production へ合わせた後でタグの作成が失敗する。
		t.Run("ディレクトリなら errReleaseNoteNotFile を返す", func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "v1.2.4.md")
			require.NoError(t, os.Mkdir(path, 0o750))

			require.ErrorIs(t, checkReleaseNote(path), errReleaseNoteNotFile)
		})

		// 空のノートでも git tag -F は成功し、本文の無いタグと Release が push される。
		for name, body := range map[string]string{"空": "", "空白だけ": " \n\t\n"} {
			t.Run(name+"なら errEmptyReleaseNote を返す", func(t *testing.T) {
				t.Parallel()

				require.ErrorIs(t, checkReleaseNote(write(t, body)), errEmptyReleaseNote)
			})
		}

		t.Run("読めなければ「無い」と言わずに読めない理由を返す", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "特権実行では権限を落としても読めてしまい、読めないノートを作れない")
			path := write(t, "# v1.2.4\n")
			require.NoError(t, os.Chmod(path, 0o000))

			err := checkReleaseNote(path)
			require.ErrorIs(t, err, os.ErrPermission)
			require.NotErrorIs(t, err, errNoReleaseNote)
		})
	})
}

func writeRootNote(t *testing.T, root, v string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(root, releaseNoteDir), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, notePath(v)), []byte("note\n"), 0o600))
}

// fakeTools は、呼び出しごとに引数を1行ずつ記録する git / gh の偽物を PATH の先頭へ置く環境変数と、記録を読む関数を
// 返す。git の rev-parse だけは本物へ渡す。ほかは何もせず成功する。
func fakeTools(t *testing.T) (string, func() []string) {
	t.Helper()

	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	record := fmt.Sprintf("printf '%%s %%s\\n' \"$(basename \"$0\")\" \"$*\" >> %q\n", log)
	git := "#!/bin/sh\n" + record + fmt.Sprintf("if [ \"$1\" = rev-parse ]; then exec %q \"$@\"; fi\n", realGit)
	fakeexec.Write(t, filepath.Join(bin, "git"), git, 0o700)
	fakeexec.Write(t, filepath.Join(bin, "gh"), "#!/bin/sh\n"+record, 0o700)

	return "PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), func() []string {
		raw, err := os.ReadFile(log)
		if os.IsNotExist(err) {
			return nil
		}
		require.NoError(t, err)
		return strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	}
}

// lines は、記録から rev-parse を除いた呼び出しの並びを返す。rev-parse は直下の確認で、手順ではない。
func lines(calls []string) []string {
	got := make([]string, 0, len(calls))
	for _, c := range calls {
		if !strings.HasPrefix(c, "git rev-parse ") {
			got = append(got, c)
		}
	}
	return got
}

// TestEntryRequiresRepoRoot は、ビルドした release を直下以外で起動したとき、git / gh の手順にもリリースノートの判定にも
// 入らずに止まることを見る。直下の外で起動すると、ノートの相対パスが別の場所を指す。
func TestEntryRequiresRepoRoot(t *testing.T) {
	t.Parallel()

	bin := filepath.Join(t.TempDir(), "release")
	out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".").CombinedOutput()
	require.NoError(t, err, string(out))
	start := func(t *testing.T, dir string, env ...string) (string, []string, error) {
		t.Helper()
		path, calls := fakeTools(t)
		cmd := exec.CommandContext(t.Context(), bin, "tag", "-version", "v0.1.0", "-next", "none")
		cmd.Dir = dir
		cmd.Env = append(append(slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "PATH=") }), path), env...)
		out, err := cmd.CombinedOutput()
		return string(out), calls(), err
	}

	t.Run("直下の下では、そこにノートが在っても手順に入らない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		out, err := exec.CommandContext(t.Context(), "git", "init", "-q", root).CombinedOutput()
		require.NoError(t, err, string(out))
		sub := filepath.Join(root, "scripts")
		writeRootNote(t, sub, "v0.1.0")

		got, calls, err := start(t, sub)
		require.Error(t, err, got)
		assert.Contains(t, got, "はリポジトリの直下ではありません")
		assert.Empty(t, lines(calls))
	})

	t.Run("直下を解決できなければ手順に入らない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeRootNote(t, dir, "v0.1.0")

		got, calls, err := start(t, dir)
		require.Error(t, err, got)
		assert.Contains(t, got, "リポジトリの直下を解決できません")
		assert.Empty(t, lines(calls))
	})

	t.Run("GIT_DIR が立っていれば直下の下からでも手順に入らない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		out, err := exec.CommandContext(t.Context(), "git", "init", "-q", root).CombinedOutput()
		require.NoError(t, err, string(out))
		sub := filepath.Join(root, "scripts")
		writeRootNote(t, sub, "v0.1.0")

		got, calls, err := start(t, sub, "GIT_DIR="+filepath.Join(root, ".git"))
		require.Error(t, err, got)
		assert.Contains(t, got, "GIT_DIR: が環境に立っています")
		assert.Empty(t, lines(calls))
	})
}

func Test_verifyAsset(t *testing.T) {
	t.Parallel()

	t.Run("読み戻した asset が判定した記録と同じなら成功", func(t *testing.T) {
		t.Parallel()
		f := taggableRunner()
		require.NoError(t, verifyAsset(f.runner(), "o/r", "v1.2.4", []byte(fakeRecord)))
		assert.Equal(t, []string{assetGetCall}, f.calls)
	})

	t.Run("読み戻した asset が違えば errAssetMismatch", func(t *testing.T) {
		t.Parallel()
		f := taggableRunner()
		f.outputs[assetGetCall] = ""
		require.ErrorIs(t, verifyAsset(f.runner(), "o/r", "v1.2.4", []byte(fakeRecord)), errAssetMismatch)
	})

	t.Run("読み戻せなければその誤り", func(t *testing.T) {
		t.Parallel()
		f := taggableRunner()
		f.failOn = assetGetCall
		require.ErrorIs(t, verifyAsset(f.runner(), "o/r", "v1.2.4", []byte(fakeRecord)), errFakeCommand)
	})
}

func Test_createStep(t *testing.T) {
	t.Parallel()

	t.Run("対象のリポジトリを名指し、push したタグを確かめて Release を作る", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, releaseCreateCall, createStep("o/r", "v1.2.4", "tmp/release/v1.2.4/notes.md").String())
	})
}

func Test_uploadStep(t *testing.T) {
	t.Parallel()

	t.Run("在る asset を置き換えない", func(t *testing.T) {
		t.Parallel()
		got := uploadStep("o/r", "v1.2.4", "tmp/release/v1.2.4/release-record.json")
		assert.Equal(t, assetUploadCall, got.String())
		assert.NotContains(t, got.args, "--clobber")
	})
}

// resumeTree は、再開のフィクスチャのタグの木。commit（fakeSHA）と違う値にして、取り違えを見分ける。
const resumeTree = "3333333333333333333333333333333333333333"

// metRecord は、版 v1.2.4 の、commit sha に結びつく記録の JSON を返す。met が偽なら行も未達にする。
func metRecord(t *testing.T, met bool, release, sha string) []byte {
	t.Helper()
	return recordWith(t, func(r *releaserecord.Record) {
		r.Release, r.SHA, r.Met = release, sha, met
		r.Usecases[0].Met = met
		if !met {
			r.Usecases[0].Rows[0].Status = releaserecord.Unmet
		}
	})
}

// recordWith は、達成の記録に mutate を当てた JSON を返す。
func recordWith(t *testing.T, mutate func(r *releaserecord.Record)) []byte {
	t.Helper()
	rec := releaserecord.Record{
		Version: 1, Release: "v1.2.4", SHA: fakeSHA, Tree: resumeTree, Met: true, Problems: []string{},
		Verify: releaserecord.Run{ID: 1, Attempt: 1}, Drift: releaserecord.Run{ID: 2, Attempt: 1},
		Usecases: []releaserecord.Usecase{{Name: "finops", Met: true, Rows: []releaserecord.Row{{Check: "drift", Unit: "env/prd", Status: releaserecord.Met}}}},
	}
	mutate(&rec)
	body, err := rec.Marshal()
	require.NoError(t, err)
	return body
}

const (
	remoteCall  = "git remote get-url --all origin"
	pushURLCall = "git remote get-url --push --all origin"
	ghRepoCall  = "gh repo view --json nameWithOwner --jq .nameWithOwner"
)

// resumeFixture は、作業ディレクトリを移し、v1.2.4 の記録 body を置いて、再開の手順の出力を揃えた runner を返す。
func resumeFixture(t *testing.T, body []byte) *fakeRunner {
	t.Helper()
	t.Chdir(t.TempDir())
	dir := filepath.Join(recordDir, "v1.2.4")
	require.NoError(t, os.MkdirAll(dir, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, recordAsset), body, 0o600))
	f := taggableRunner()
	f.outputs[tagListCall] = "v1.2.3\nv1.2.4\n"
	f.outputs["git rev-parse --verify v1.2.4^{commit}"] = fakeSHA + "\n"
	f.outputs["git show "+fakeSHA+":.github/release/v1.2.4.md"] = "note\n"
	f.outputs[remoteCall] = "git@github.com:o/r.git\n"
	f.outputs[pushURLCall] = "git@github.com:o/r.git\n"
	f.outputs["git rev-parse --verify v1.2.4^{tree}"] = resumeTree + "\n"
	f.outputs[ghRepoCall] = "o/r\n"
	f.outputs[assetGetCall] = string(body)
	f.errOn = map[string]error{releaseViewCall: ghNotFound()}
	return f
}

//nolint:paralleltest // 子が t.Chdir を使うため並列化不可
func Test_resumeTag(t *testing.T) {
	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("Release が無ければタグの commit のノートと記録の表で作り、記録を添えて読み戻す。タグは打ち直さない", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		require.NoError(t, resumeTag(f.runner(), "v1.2.4"))
		assert.Contains(t, f.calls, releaseCreateCall)
		assert.Contains(t, f.calls, assetUploadCall)
		assert.Contains(t, f.calls, assetGetCall)
		assert.NotContains(t, f.calls, annotateTagCall)
		assert.NotContains(t, f.calls, tagPushCall)
		notes, err := os.ReadFile(filepath.Join(recordDir, "v1.2.4", "notes.md"))
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(notes), "note\n\n## Release の記録（達成）"))
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("Release と asset が在れば作らず、添えず、読み戻すだけ", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		delete(f.errOn, releaseViewCall)
		f.outputs[releaseViewCall] = releaseViewBody
		require.NoError(t, resumeTag(f.runner(), "v1.2.4"))
		assert.NotContains(t, f.calls, releaseCreateCall)
		assert.NotContains(t, f.calls, assetUploadCall)
		assert.Contains(t, f.calls, assetGetCall)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("在る asset が記録と違えば errAssetMismatch", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		delete(f.errOn, releaseViewCall)
		f.outputs[releaseViewCall] = releaseViewBody
		f.outputs[assetGetCall] = "{}"
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errAssetMismatch)
	})

	mismatch := map[string]func(r *releaserecord.Record){
		"記録の全体だけが未達":     func(r *releaserecord.Record) { r.Met = false },
		"記録の版が違う":        func(r *releaserecord.Record) { r.Release = "v1.2.3" },
		"記録の commit が違う": func(r *releaserecord.Record) { r.SHA = strings.Repeat("2", 40) },
		"記録の木がタグと違う":     func(r *releaserecord.Record) { r.Tree = fakeSHA },
		"記録の行が無い":        func(r *releaserecord.Record) { r.Usecases = nil },
	}
	for name, mutate := range mismatch {
		//nolint:paralleltest // t.Chdir を使うため並列化不可
		t.Run(name+"ならタグにも Release にも asset にも触れない", func(t *testing.T) {
			f := resumeFixture(t, recordWith(t, mutate))
			require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errResumeRecord)
			assert.Equal(t, []string{fetchTagsCall, tagListCall, "git rev-parse --verify v1.2.4^{commit}", "git rev-parse --verify v1.2.4^{tree}"}, f.calls)
		})
	}

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("手元の記録が JSON でなければ errResumeRecord", func(t *testing.T) {
		f := resumeFixture(t, []byte("not json"))
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errResumeRecord)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("達成の記録の後ろに余分な値があれば、照会の前に errResumeRecord", func(t *testing.T) {
		f := resumeFixture(t, append(metRecord(t, true, "v1.2.4", fakeSHA), []byte("{}\n")...))
		err := resumeTag(f.runner(), "v1.2.4")
		require.ErrorIs(t, err, errResumeRecord)
		assert.Contains(t, err.Error(), "余分な値")
		assert.Equal(t, []string{fetchTagsCall, tagListCall, "git rev-parse --verify v1.2.4^{commit}", "git rev-parse --verify v1.2.4^{tree}"}, f.calls)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("Release が在り asset が無ければ、作らずに添えてから読み戻す", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		delete(f.errOn, releaseViewCall)
		f.outputs[releaseViewCall] = `{"tagName":"v1.2.4","isDraft":false,"assets":[]}`
		require.NoError(t, resumeTag(f.runner(), "v1.2.4"))
		assert.NotContains(t, f.calls, releaseCreateCall)
		assert.Equal(t, []string{releaseViewCall, assetUploadCall, assetGetCall}, f.calls[len(f.calls)-3:])
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("Release が下書きなら作らず、添えず、errReleaseDraft で止まる", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		delete(f.errOn, releaseViewCall)
		f.outputs[releaseViewCall] = strings.Replace(releaseViewBody, `"isDraft":false`, `"isDraft":true`, 1)
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errReleaseDraft)
		assert.NotContains(t, f.calls, releaseCreateCall)
		assert.NotContains(t, f.calls, assetUploadCall)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("asset に名前の無いものがあれば、作らず添えずに errReleaseResponse", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		delete(f.errOn, releaseViewCall)
		f.outputs[releaseViewCall] = `{"tagName":"v1.2.4","isDraft":false,"assets":[{"name":""}]}`
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errReleaseResponse)
		assert.NotContains(t, f.calls, releaseCreateCall)
		assert.NotContains(t, f.calls, assetUploadCall)
	})

	for name, stderr := range map[string]string{"前に改行、後に改行2つ": "\nrelease not found\n\n", "前後に空白": " release not found \n"} {
		//nolint:paralleltest // t.Chdir を使うため並列化不可
		t.Run("not found の文言が"+name+"で囲まれていれば、作らず添えずにその誤り", func(t *testing.T) {
			f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
			injected := xerrors.Wrap(&exec.ExitError{Stderr: []byte(stderr)}, "failed: gh release view")
			f.errOn = map[string]error{releaseViewCall: injected}
			require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), injected)
			assert.NotContains(t, f.calls, releaseCreateCall)
			assert.NotContains(t, f.calls, assetUploadCall)
		})
	}

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("not found の文言を含むだけのほかの失敗なら、作らず添えずにその誤り", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		injected := ghExit("error: release not found in cache; HTTP 502")
		f.errOn = map[string]error{releaseViewCall: injected}
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), injected)
		assert.NotContains(t, f.calls, releaseCreateCall)
		assert.NotContains(t, f.calls, assetUploadCall)
	})

	// 読めないことを「無い」と読むと、在る Release に重ねて作ろうとする。
	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("Release を読めなければ作らずにその誤り", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		f.failOn = releaseViewCall
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errFakeCommand)
		assert.NotContains(t, f.calls, releaseCreateCall)
		assert.NotContains(t, f.calls, assetUploadCall)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("Release を作れなければ添えない", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		f.failOn = releaseCreateCall
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errFakeCommand)
		assert.NotContains(t, f.calls, assetUploadCall)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("添えられなければ読み戻さない", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		f.failOn = assetUploadCall
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errFakeCommand)
		assert.NotContains(t, f.calls, assetGetCall)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("origin と gh の対象が違えば Release に触れない", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		f.outputs[ghRepoCall] = "other/r\n"
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errRepo)
		assert.NotContains(t, f.calls, releaseViewCall)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("同じ版の別の実行がロックを持っていれば Release に触れない", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		require.NoError(t, os.WriteFile(filepath.Join(recordDir, "v1.2.4.lock"), nil, 0o600))
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errLocked)
		for _, c := range f.calls {
			assert.False(t, strings.HasPrefix(c, "gh "), c)
		}
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("タグが無ければ errResumeNoTag", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		f.outputs[tagListCall] = "v1.2.3\n"
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errResumeNoTag)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("版の形でなければ手順を 1 つも実行しない", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		require.ErrorIs(t, resumeTag(f.runner(), "v1.02.4"), errVersionFormat)
		assert.Empty(t, f.calls)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("記録が無ければ errResumeRecord", func(t *testing.T) {
		f := resumeFixture(t, metRecord(t, true, "v1.2.4", fakeSHA))
		require.NoError(t, os.Remove(filepath.Join(recordDir, "v1.2.4", recordAsset)))
		require.ErrorIs(t, resumeTag(f.runner(), "v1.2.4"), errResumeRecord)
	})
}

func Test_checkResumeRecord(t *testing.T) {
	t.Parallel()

	good := func() releaserecord.Record {
		var rec releaserecord.Record
		require.NoError(t, json.Unmarshal(metRecord(t, true, "v1.2.4", fakeSHA), &rec))
		return rec
	}

	t.Run("達成で欠けの無い記録なら通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkResumeRecord(good(), "v1.2.4", fakeSHA, resumeTree))
	})

	cases := map[string]func(r *releaserecord.Record){
		"記録の形の版が違う":        func(r *releaserecord.Record) { r.Version = 2 },
		"検査の run が無い":      func(r *releaserecord.Record) { r.Verify.ID = 0 },
		"drift の run が無い":  func(r *releaserecord.Record) { r.Drift.ID = 0 },
		"問題が残っている":         func(r *releaserecord.Record) { r.Problems = []string{"x"} },
		"usecase が無い":      func(r *releaserecord.Record) { r.Usecases = nil },
		"行が未達":             func(r *releaserecord.Record) { r.Usecases[0].Rows[0].Status = releaserecord.Unmet },
		"usecase が未達":      func(r *releaserecord.Record) { r.Usecases[0].Met = false },
		"usecase に行が無い":    func(r *releaserecord.Record) { r.Usecases[0].Rows = nil },
		"検査の run が再実行":     func(r *releaserecord.Record) { r.Verify.Attempt = 2 },
		"drift の run が再実行": func(r *releaserecord.Record) { r.Drift.Attempt = 2 },
		"木がタグと違う":          func(r *releaserecord.Record) { r.Tree = strings.Repeat("9", 40) },
		"行の検査の名前が空":        func(r *releaserecord.Record) { r.Usecases[0].Rows[0].Check = "" },
		"行の単位が空":           func(r *releaserecord.Record) { r.Usecases[0].Rows[0].Unit = "" },
		"usecase の名前が空":    func(r *releaserecord.Record) { r.Usecases[0].Name = "" },
	}
	for name, mutate := range cases {
		t.Run(name+"なら errResumeRecord", func(t *testing.T) {
			t.Parallel()
			rec := good()
			mutate(&rec)
			require.ErrorIs(t, checkResumeRecord(rec, "v1.2.4", fakeSHA, resumeTree), errResumeRecord)
		})
	}
}

func Test_checkNext(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, kind := range []string{"patch", "minor", "major"} {
			t.Run(kind+" は none を許すかに関わらず受け付ける", func(t *testing.T) {
				t.Parallel()
				require.NoError(t, checkNext(testDecl, kind, true))
				require.NoError(t, checkNext(testDecl, kind, false))
			})
		}

		t.Run("none は許すときだけ受け付け、接頭辞の無い宣言でも通す", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkNext(branchdecl.Branches{}, noLine, true))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("none を許さないときの none は errNextKind", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkNext(testDecl, noLine, false), errNextKind)
		})

		for _, kind := range []string{"", "hotfix", "Minor", " patch"} {
			t.Run(strconv.Quote(kind)+" は errNextKind", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, checkNext(testDecl, kind, true), errNextKind)
			})
		}

		t.Run("宣言に release の線の接頭辞が無ければ errUnknownLine", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkNext(branchdecl.Branches{Lines: branchdecl.Lines{Hotfix: "hotfix/"}}, "minor", true), errUnknownLine)
		})
	})
}

func Test_nextLine(t *testing.T) {
	t.Parallel()

	tag := version{Major: 1, Minor: 2, Patch: 4}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for kind, want := range map[string]string{"patch": "release/v1.2.5", "minor": "release/v1.3.0", "major": "release/v2.0.0"} {
			t.Run(kind+" はタグの版を上げた release の線を返す", func(t *testing.T) {
				t.Parallel()
				got, err := nextLine(testDecl, tag, kind)
				require.NoError(t, err)
				assert.Equal(t, want, got)
			})
		}

		t.Run("線の接頭辞は宣言から読む", func(t *testing.T) {
			t.Parallel()
			got, err := nextLine(otherDecl, tag, "minor")
			require.NoError(t, err)
			assert.Equal(t, "rel/v1.3.0", got)
		})

		t.Run("none なら空を返す", func(t *testing.T) {
			t.Parallel()
			got, err := nextLine(testDecl, tag, noLine)
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("未知の種別は errNextKind", func(t *testing.T) {
			t.Parallel()
			_, err := nextLine(testDecl, tag, "hotfix")
			require.ErrorIs(t, err, errNextKind)
		})

		t.Run("宣言に release の線の接頭辞が無ければ errUnknownLine", func(t *testing.T) {
			t.Parallel()
			_, err := nextLine(branchdecl.Branches{}, tag, "minor")
			require.ErrorIs(t, err, errUnknownLine)
		})
	})
}

func Test_checkWorktree(t *testing.T) {
	t.Parallel()

	t.Run("作業ツリーが綺麗なら通す", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{}
		require.NoError(t, checkWorktree(f.runner()))
		assert.Equal(t, []string{statusCall}, f.calls)
	})

	t.Run("汚れていれば何が汚れているかを見せて errDirtyWorktree", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{outputs: map[string]string{statusCall: " M main.go\n"}}
		require.ErrorIs(t, checkWorktree(f.runner()), errDirtyWorktree)
		assert.Equal(t, []string{statusCall, "git status --short"}, f.calls)
	})

	t.Run("状態を読めなければその誤り", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{failOn: statusCall}
		require.ErrorIs(t, checkWorktree(f.runner()), errFakeCommand)
	})
}

func Test_readDefault(t *testing.T) {
	t.Parallel()

	t.Run("照らしたリポジトリのデフォルトブランチの名前を返す", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{outputs: map[string]string{defaultReadCall: oldLine + "\n"}}
		got, err := readDefault(f.runner(), "o/r")
		require.NoError(t, err)
		assert.Equal(t, oldLine, got)
		assert.Equal(t, []string{defaultReadCall}, f.calls)
	})

	for name, out := range map[string]string{"空": "\n", "複数の語": "a b\n"} {
		t.Run(name+"なら errDefaultBranch", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{outputs: map[string]string{defaultReadCall: out}}
			_, err := readDefault(f.runner(), "o/r")
			require.ErrorIs(t, err, errDefaultBranch)
		})
	}

	t.Run("読めなければその誤り", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{failOn: defaultReadCall}
		_, err := readDefault(f.runner(), "o/r")
		require.ErrorIs(t, err, errFakeCommand)
	})
}

func Test_checkBase(t *testing.T) {
	t.Parallel()

	t.Run("origin の基点の先頭がタグの commit なら通す", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		require.NoError(t, checkBase(f.runner(), "production", fakeSHA))
		assert.Equal(t, []string{baseRefCall}, f.calls)
	})

	t.Run("先頭が違えば errLineBaseMoved", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		f.refs[baseRef] = strings.Repeat("2", 40)
		require.ErrorIs(t, checkBase(f.runner(), "production", fakeSHA), errLineBaseMoved)
	})

	t.Run("基点が無ければ errLineBaseMoved", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		delete(f.refs, baseRef)
		require.ErrorIs(t, checkBase(f.runner(), "production", fakeSHA), errLineBaseMoved)
	})

	t.Run("照会できなければ動いたと読まずにその誤り", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		f.refFailOn = baseRef
		err := checkBase(f.runner(), "production", fakeSHA)
		require.ErrorIs(t, err, errRemoteRef)
		require.NotErrorIs(t, err, errLineBaseMoved)
	})
}

func Test_verifyLine(t *testing.T) {
	t.Parallel()

	verified := func() *fakeRunner {
		f := lineRunner()
		f.outputSeq[defaultReadCall] = []string{"release/v1.3.0\n"}

		return f
	}

	t.Run("デフォルトブランチが線で、線の先頭がタグの commit なら通す", func(t *testing.T) {
		t.Parallel()
		f := verified()
		require.NoError(t, verifyLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA))
		assert.Equal(t, []string{defaultReadCall, lineRefCall}, f.calls)
	})

	t.Run("デフォルトブランチが違えば期待と観測を出して errLineMismatch", func(t *testing.T) {
		t.Parallel()
		f := verified()
		f.outputSeq[defaultReadCall] = []string{oldLine + "\n"}
		err := verifyLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA)
		require.ErrorIs(t, err, errLineMismatch)
		assert.Contains(t, err.Error(), "期待 release/v1.3.0・観測 "+oldLine)
	})

	t.Run("線の先頭が違えば errLineMismatch", func(t *testing.T) {
		t.Parallel()
		f := verified()
		f.refs[lineRef] = strings.Repeat("2", 40)
		require.ErrorIs(t, verifyLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA), errLineMismatch)
	})

	t.Run("線が origin に無ければ errLineMismatch", func(t *testing.T) {
		t.Parallel()
		f := verified()
		delete(f.refs, lineRef)
		require.ErrorIs(t, verifyLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA), errLineMismatch)
	})

	t.Run("線を照会できなければ無いと読まずにその誤り", func(t *testing.T) {
		t.Parallel()
		f := verified()
		f.refFailOn = lineRef
		err := verifyLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA)
		require.ErrorIs(t, err, errRemoteRef)
		require.NotErrorIs(t, err, errLineMismatch)
	})

	t.Run("デフォルトブランチを読めなければ線を照会しない", func(t *testing.T) {
		t.Parallel()
		f := verified()
		f.failOn = defaultReadCall
		require.ErrorIs(t, verifyLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA), errFakeCommand)
		assert.NotContains(t, f.calls, lineRefCall)
	})
}

func Test_afterTagError(t *testing.T) {
	t.Parallel()

	for _, stale := range []error{errLineBaseMoved, errUnpromoted, errNewerLine, errDefaultNotRelease} {
		t.Run(stale.Error()+" なら branch-<種別> を示す", func(t *testing.T) {
			t.Parallel()
			err := afterTagError(xerrors.Wrap(stale, "x"), "v1.2.4", "minor")
			require.ErrorIs(t, err, stale)
			require.ErrorIs(t, err, errLineStale)
			require.NotErrorIs(t, err, errLineIncomplete)
			assert.Contains(t, err.Error(), "make branch-minor")
			assert.Contains(t, err.Error(), "v1.2.4")
			assert.NotContains(t, err.Error(), "tag-line-resume")
		})
	}

	// 予定の線が別の commit に在ると、branch-* は同じ名前の線を作れない。
	t.Run("予定の線が見えなくなったなら、同じ名前の線の案内を添えずに人の判断を求める", func(t *testing.T) {
		t.Parallel()
		err := afterTagError(xerrors.Wrap(errLineVanished, "release/v1.3.0"), "v1.2.4", "minor")
		require.ErrorIs(t, err, errLineVanished)
		require.ErrorIs(t, err, errLineDecision)
		assert.Contains(t, err.Error(), "タグ v1.2.4 と Release は公開済みです")
		assert.Contains(t, err.Error(), "線の扱いを人が決めてください")
		assert.NotContains(t, err.Error(), "同じ名前")
		assert.NotContains(t, err.Error(), "tag-line-resume")
	})

	t.Run("予定の線が在れば、make branch-* が同じ名前の線を作れないことを添える", func(t *testing.T) {
		t.Parallel()
		for _, e := range []error{errLineHead, errLineBlocked} {
			err := afterTagError(xerrors.Wrap(e, "x"), "v1.2.4", "minor")
			require.ErrorIs(t, err, errLineDecision)
			assert.Contains(t, err.Error(), "make branch-minor は同じ名前の線を作れません")
		}
	})

	t.Run("予定の線が別の commit に在れば、branch-* も tag-line-resume も示さず人の判断を求める", func(t *testing.T) {
		t.Parallel()
		err := afterTagError(xerrors.Wrap(errLineHead, "期待 a・観測 b"), "v1.2.4", "minor")
		require.ErrorIs(t, err, errLineHead)
		require.ErrorIs(t, err, errLineDecision)
		require.NotErrorIs(t, err, errLineStale)
		require.NotErrorIs(t, err, errLineIncomplete)
		assert.Contains(t, err.Error(), "期待 a・観測 b")
		assert.NotContains(t, err.Error(), "tag-line-resume")
		assert.NotContains(t, err.Error(), "make branch-minor で")
	})

	t.Run("ほかの誤りなら tag-line-resume を示す", func(t *testing.T) {
		t.Parallel()
		err := afterTagError(errFakeCommand, "v1.2.4", "patch")
		require.ErrorIs(t, err, errFakeCommand)
		require.ErrorIs(t, err, errLineIncomplete)
		require.NotErrorIs(t, err, errLineStale)
		assert.Contains(t, err.Error(), "make tag-line-resume VERSION=v1.2.4 NEXT=patch")
		assert.NotContains(t, err.Error(), "make branch-")
	})
}

func Test_checkOldLineName(t *testing.T) {
	t.Parallel()

	t.Run("切る線より古い release の線なら通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkOldLineName(testDecl, oldLine, "release/v1.3.0"))
	})

	for name, old := range map[string]string{"hotfix の線": "hotfix/v1.2.5", "線でない": "production", "版の形でない線": "release/next"} {
		t.Run(name+"なら errDefaultNotRelease", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkOldLineName(testDecl, old, "release/v1.3.0"), errDefaultNotRelease)
		})
	}

	for name, old := range map[string]string{"切る線と同じ": "release/v1.3.0", "切る線より新しい": "release/v1.4.0"} {
		t.Run(name+"なら errNewerLine", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkOldLineName(testDecl, old, "release/v1.3.0"), errNewerLine)
		})
	}
}

func Test_unpromoted(t *testing.T) {
	t.Parallel()

	t.Run("古い線を取り直し、from から届かない commit を短い sha と件名の行で返す", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{outputs: map[string]string{logCall: "abc1234 一つ目\n\ndef5678 二つ目\n"}}
		got, err := unpromoted(f.runner(), oldLine, fakeSHA)
		require.NoError(t, err)
		assert.Equal(t, []string{"abc1234 一つ目", "def5678 二つ目"}, got)
		assert.Equal(t, []string{oldFetchCall, logCall}, f.calls)
	})

	t.Run("届かない commit が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := unpromoted((&fakeRunner{}).runner(), oldLine, fakeSHA)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("古い線を取り直せなければ比べない", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{failOn: oldFetchCall}
		_, err := unpromoted(f.runner(), oldLine, fakeSHA)
		require.ErrorIs(t, err, errFakeCommand)
		assert.NotContains(t, f.calls, logCall)
	})

	t.Run("比べられなければその誤り", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{failOn: logCall}
		_, err := unpromoted(f.runner(), oldLine, fakeSHA)
		require.ErrorIs(t, err, errFakeCommand)
	})
}

func Test_checkOldLine(t *testing.T) {
	t.Parallel()

	t.Run("古い release の線で、from から届かない commit が無ければ通す", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{}
		require.NoError(t, checkOldLine(f.runner(), testDecl, oldLine, fakeSHA, "release/v1.3.0"))
		assert.Equal(t, []string{oldFetchCall, logCall}, f.calls)
	})

	t.Run("release の線でなければ取り直さずに errDefaultNotRelease", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{}
		require.ErrorIs(t, checkOldLine(f.runner(), testDecl, "hotfix/v1.2.5", fakeSHA, "release/v1.3.0"), errDefaultNotRelease)
		assert.Empty(t, f.calls)
	})

	t.Run("届かない commit があれば件数と commit を出して errUnpromoted", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{outputs: map[string]string{logCall: "abc1234 一つ目\ndef5678 二つ目\n"}}
		err := checkOldLine(f.runner(), testDecl, oldLine, fakeSHA, "release/v1.3.0")
		require.ErrorIs(t, err, errUnpromoted)
		assert.Contains(t, err.Error(), "2 件")
		assert.Contains(t, err.Error(), "abc1234 一つ目")
	})

	t.Run("比べられなければその誤り", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{failOn: logCall}
		require.ErrorIs(t, checkOldLine(f.runner(), testDecl, oldLine, fakeSHA, "release/v1.3.0"), errFakeCommand)
	})
}

func Test_checkLineAbsent(t *testing.T) {
	t.Parallel()

	t.Run("origin に無ければ、origin を照会するだけで通す", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{}
		require.NoError(t, checkLineAbsent(f.runner(), "release/v1.3.0"))
		assert.Equal(t, []string{lineExistsCall}, f.calls)
	})

	t.Run("origin に在れば errBranchExists", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{remoteBranches: map[string]bool{"release/v1.3.0": true}}
		require.ErrorIs(t, checkLineAbsent(f.runner(), "release/v1.3.0"), errBranchExists)
	})

	// 照会の失敗を「無い」と読むと、在る線へ向かって push する。
	t.Run("origin へ照会できなければ「無い」と読まずにその誤り", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{lsRemoteFails: true}
		require.ErrorIs(t, checkLineAbsent(f.runner(), "release/v1.3.0"), errLsRemote)
	})
}

func Test_checkLine(t *testing.T) {
	t.Parallel()

	t.Run("デフォルトブランチを読み、古い線と線の不在を確かめる", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		require.NoError(t, checkLine(f.runner(), testDecl, "o/r", fakeSHA, "release/v1.3.0"))
		assert.Equal(t, []string{defaultReadCall, oldFetchCall, logCall, lineExistsCall}, f.calls)
	})

	t.Run("from に origin の ref を渡せば、その先頭から届かない commit を見る", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		require.NoError(t, checkLine(f.runner(), testDecl, "o/r", "origin/production", "release/v1.3.0"))
		assert.Equal(t, []string{defaultReadCall, oldFetchCall, preLogCall, lineExistsCall}, f.calls)
	})

	t.Run("デフォルトブランチを読めなければ先へ進まない", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		f.failOn = defaultReadCall
		require.ErrorIs(t, checkLine(f.runner(), testDecl, "o/r", fakeSHA, "release/v1.3.0"), errFakeCommand)
		assert.Equal(t, []string{defaultReadCall}, f.calls)
	})

	t.Run("古い線に昇格していない変更があれば線の不在を照会しない", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		f.outputs[logCall] = "abc1234 x\n"
		f.lsRemoteFails = true
		err := checkLine(f.runner(), testDecl, "o/r", fakeSHA, "release/v1.3.0")
		require.ErrorIs(t, err, errUnpromoted)
		require.NotErrorIs(t, err, errLsRemote)
		assert.NotContains(t, f.calls, lineExistsCall)
	})
}

func Test_checkWritePermission(t *testing.T) {
	t.Parallel()

	t.Run("push と admin がともに真なら通す", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{outputs: map[string]string{permCall: `{"admin":true,"push":true,"pull":true}` + "\n"}}
		require.NoError(t, checkWritePermission(f.runner(), "o/r"))
		assert.Equal(t, []string{permCall}, f.calls)
	})

	for name, out := range map[string]string{
		"admin が偽":        `{"admin":false,"push":true}`,
		"push が偽":         `{"admin":true,"push":false}`,
		"admin が無い":       `{"push":true}`,
		"permissions が無い": "null",
		"JSON でない":        "not json",
		"空":               "",
	} {
		t.Run(name+"なら errPermission", func(t *testing.T) {
			t.Parallel()
			f := &fakeRunner{outputs: map[string]string{permCall: out}}
			require.ErrorIs(t, checkWritePermission(f.runner(), "o/r"), errPermission)
		})
	}

	t.Run("読めなければその誤り", func(t *testing.T) {
		t.Parallel()
		f := &fakeRunner{failOn: permCall}
		require.ErrorIs(t, checkWritePermission(f.runner(), "o/r"), errFakeCommand)
	})
}

func Test_createLineStep(t *testing.T) {
	t.Parallel()

	t.Run("照らしたリポジトリの refs API に、固定した commit を指す線の ref の作成を求める", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, lineCreateCall, createLineStep("o/r", "release/v1.3.0", fakeSHA).String())
	})

	t.Run("既に在る ref を動かす PATCH や force を使わない", func(t *testing.T) {
		t.Parallel()
		s := createLineStep("o/r", "release/v1.3.0", fakeSHA)
		assert.NotContains(t, s.args, "PATCH")
		for _, a := range s.args {
			assert.NotContains(t, a, "force")
		}
	})
}

func Test_defaultStep(t *testing.T) {
	t.Parallel()

	t.Run("照らしたリポジトリのデフォルトブランチを線へ切り替える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, lineDefaultCall, defaultStep("o/r", "release/v1.3.0").String())
	})
}

// apiFails は、refs API の線の作成が状態 status で失敗する（--include の状態行と header と本文を標準出力に、msg を標準
// エラー出力に出して終わる）ように f を整え、その誤りを返す。
func apiFails(f *fakeRunner, status int, msg string) error {
	err := ghExit(msg)
	if f.errOn == nil {
		f.errOn = map[string]error{}
	}

	f.errOn[lineCreateCall] = err
	f.outputs[lineCreateCall] = fmt.Sprintf("HTTP/2.0 %d %s\nContent-Type: application/json; charset=utf-8\n\n{\"message\":%q}", status, http.StatusText(status), msg)

	return err
}

// ghExit は、gh が stderr に msg を出して終わったときの誤りを返す。
func ghExit(msg string) error {
	return xerrors.Wrap(&exec.ExitError{Stderr: []byte(msg + "\n")}, "failed: gh")
}

func Test_exitStderr(t *testing.T) {
	t.Parallel()

	t.Run("終了したコマンドの誤りなら標準エラー出力を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "gh: x (HTTP 422)\n", exitStderr(ghExit("gh: x (HTTP 422)")))
	})

	t.Run("ほかの誤りなら空を返す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, exitStderr(errFakeCommand))
		assert.Empty(t, exitStderr(nil))
	})
}

func Test_httpStatus(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		out  string
		want int
	}{
		"HTTP/2.0 の状態行": {"HTTP/2.0 422 Unprocessable Entity\nContent-Type: x\n\n{}", 422},
		"HTTP/1.1 の状態行": {"HTTP/1.1 201 Created\r\nX: y\r\n", 201},
		"空":             {"", 0},
		"状態行でない本文":      {`{"message":"(HTTP 422)"}`, 0},
		"番号が3桁でない":      {"HTTP/2.0 4220 x\n", 0},
		"番号が数でない":       {"HTTP/2.0 abc x\n", 0},
		"2行目にだけ状態行がある":  {"x\nHTTP/2.0 422 Unprocessable Entity\n", 0},
	} {
		t.Run(name+"なら "+strconv.Itoa(tc.want), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, httpStatus(tc.out))
		})
	}
}

func Test_createLine(t *testing.T) {
	t.Parallel()

	const exists = "gh: Reference already exists (HTTP 422)"

	t.Run("作成できればそれだけで返る", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		require.NoError(t, createLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA))
		assert.Equal(t, []string{lineCreateCall}, f.calls)
	})

	t.Run("状態 422 で拒まれ、線がタグの commit に在れば作成済みとして続ける", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		_ = apiFails(f, http.StatusUnprocessableEntity, exists)
		require.NoError(t, createLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA))
		assert.Equal(t, []string{lineCreateCall, lineRefCall}, f.calls)
	})

	t.Run("状態 422 で拒まれ、線が別の commit なら期待と観測を出して errLineHead", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		_ = apiFails(f, http.StatusUnprocessableEntity, exists)
		f.refs[lineRef] = strings.Repeat("2", 40)
		err := createLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA)
		require.ErrorIs(t, err, errLineHead)
		assert.Contains(t, err.Error(), "期待 "+fakeSHA+"・観測 "+strings.Repeat("2", 40))
	})

	t.Run("状態 422 で拒まれても線が無ければ、作成済みと読まずにその誤り", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		injected := apiFails(f, http.StatusUnprocessableEntity, "gh: Object does not exist (HTTP 422)")
		delete(f.refs, lineRef)
		err := createLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA)
		require.ErrorIs(t, err, injected)
		require.NotErrorIs(t, err, errLineHead)
		assert.Contains(t, err.Error(), "Object does not exist")
	})

	t.Run("状態 422 の後に線を照会できなければ、その 422 と照会の誤りの両方", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		injected := apiFails(f, http.StatusUnprocessableEntity, exists)
		f.refFailOn = lineRef
		err := createLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA)
		require.ErrorIs(t, err, injected)
		require.ErrorIs(t, err, errRemoteRef)
	})

	t.Run("状態 422 でない失敗は線を照会せずにその誤り", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		injected := apiFails(f, http.StatusForbidden, "gh: Resource not accessible by integration (HTTP 403)")
		err := createLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA)
		require.ErrorIs(t, err, injected)
		assert.Contains(t, err.Error(), "HTTP 403")
		assert.Equal(t, []string{lineCreateCall}, f.calls)
	})

	// 状態は状態行で決める。診断の文に「(HTTP 422)」が混じっていても、作成済みとして読まない。
	t.Run("状態が 500 で、診断にだけ (HTTP 422) が混じっていれば、線を照会せずにその誤り", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		injected := apiFails(f, http.StatusInternalServerError, "gh: upstream said (HTTP 422) but failed (HTTP 500)")
		err := createLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA)
		require.ErrorIs(t, err, injected)
		assert.Equal(t, []string{lineCreateCall}, f.calls)
	})

	t.Run("状態行が無く、診断にだけ (HTTP 422) があれば、線を照会せずにその誤り", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		injected := ghExit(exists)
		f.errOn = map[string]error{lineCreateCall: injected}
		err := createLine(f.runner(), "o/r", "release/v1.3.0", fakeSHA)
		require.ErrorIs(t, err, injected)
		assert.Equal(t, []string{lineCreateCall}, f.calls)
	})
}

func Test_cutLine(t *testing.T) {
	t.Parallel()

	t.Run("基点と古い線と線の不在を確かめ直してから切り、読み直す", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		f.outputSeq[defaultReadCall] = []string{oldLine + "\n", "release/v1.3.0\n"}
		require.NoError(t, cutLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0"))
		assert.Equal(t, []string{
			baseRefCall, defaultReadCall, oldFetchCall, logCall, lineExistsCall,
			lineCreateCall, lineDefaultCall, defaultReadCall, lineRefCall,
		}, f.calls)
	})

	t.Run("基点が動いていれば何も確かめず何も作らない", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		f.refs[baseRef] = strings.Repeat("2", 40)
		require.ErrorIs(t, cutLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0"), errLineBaseMoved)
		assert.Equal(t, []string{baseRefCall}, f.calls)
	})

	t.Run("線を push できなければ切り替えず読み直さない", func(t *testing.T) {
		t.Parallel()
		f := lineRunner()
		f.failOn = lineCreateCall
		require.ErrorIs(t, cutLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0"), errFakeCommand)
		assert.Equal(t, lineCreateCall, f.calls[len(f.calls)-1])
	})
}

func Test_parseLsRemote(t *testing.T) {
	t.Parallel()

	two := strings.Repeat("2", 40)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("名前がちょうど ref の行の commit を返す", func(t *testing.T) {
			t.Parallel()
			got, found, err := parseLsRemote(fakeSHA+"\t"+lineRef+"\n", lineRef)
			require.NoError(t, err)
			assert.True(t, found)
			assert.Equal(t, fakeSHA, got)
		})

		t.Run("annotated tag は剥がす前の行と剥がした行から commit を返す", func(t *testing.T) {
			t.Parallel()
			got, found, err := parseLsRemote(two+"\t"+tagRef+"\n"+fakeSHA+"\t"+tagRef+"^{}\n", tagRef)
			require.NoError(t, err)
			assert.True(t, found)
			assert.Equal(t, fakeSHA, got)
		})

		t.Run("同じ ref が同じ commit で繰り返しても受け付ける", func(t *testing.T) {
			t.Parallel()
			got, _, err := parseLsRemote(fakeSHA+"\t"+lineRef+"\n"+fakeSHA+"\t"+lineRef+"\n", lineRef)
			require.NoError(t, err)
			assert.Equal(t, fakeSHA, got)
		})

		t.Run("空の出力なら無いと返す", func(t *testing.T) {
			t.Parallel()
			_, found, err := parseLsRemote("", lineRef)
			require.NoError(t, err)
			assert.False(t, found)
		})

		t.Run("形の正しい別の ref だけなら無いと返す", func(t *testing.T) {
			t.Parallel()
			_, found, err := parseLsRemote(fakeSHA+"\trefs/heads/x/refs/heads/release/v1.3.0\n", lineRef)
			require.NoError(t, err)
			assert.False(t, found)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, out := range map[string]string{
			"改行だけ":                  "\n",
			"空白だけの行":                " \n",
			"タブだけの行":                "\t\n",
			"途中の空行":                 fakeSHA + "\t" + lineRef + "\n\n",
			"commit の形でない値":         "abc\t" + lineRef + "\n",
			"タブの無い行":                fakeSHA + " " + lineRef + "\n",
			"名前の無い行":                fakeSHA + "\t\n",
			"名前の末尾に CR":             fakeSHA + "\t" + lineRef + "\r\n",
			"名前の末尾に空白":              fakeSHA + "\t" + lineRef + " \n",
			"関係の無い ref の名前の末尾に CR":  fakeSHA + "\trefs/heads/other\r\n" + fakeSHA + "\t" + lineRef + "\n",
			"関係の無い ref の壊れた行":       "zzz\trefs/heads/other\n" + fakeSHA + "\t" + lineRef + "\n",
			"同じ ref が違う commit で2つ": fakeSHA + "\t" + lineRef + "\n" + two + "\t" + lineRef + "\n",
			"剥がした行が違う commit で2つ":   two + "\t" + tagRef + "\n" + fakeSHA + "\t" + tagRef + "^{}\n" + two + "\t" + tagRef + "^{}\n",
			"剥がす前の行の無い剥がした行":        fakeSHA + "\t" + tagRef + "^{}\n",
		} {
			t.Run(name+"なら errRemoteRef", func(t *testing.T) {
				t.Parallel()
				ref := lineRef
				if strings.Contains(out, tagRef) {
					ref = tagRef
				}
				_, _, err := parseLsRemote(out, ref)
				require.ErrorIs(t, err, errRemoteRef)
			})
		}
	})
}

// gitOut は、一時リポジトリに対して git を実行し、標準出力の前後の空白を除いて返します。
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()

	//nolint:gosec // 引数は本ファイル内のリテラルと t.TempDir のパス
	out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...).Output()
	require.NoError(t, err)

	return strings.TrimSpace(string(out))
}

//nolint:paralleltest // t.Chdir でプロセスの作業ディレクトリを変えるため並列化不可
func Test_remoteRef(t *testing.T) {
	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("origin のブランチの先頭を返す", func(t *testing.T) {
		dir := newRepo(t)
		t.Chdir(dir)
		got, found, err := remoteRef("refs/heads/production")
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, gitOut(t, dir, "rev-parse", "HEAD"), got)
	})

	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("annotated tag は commit まで剥がして返す", func(t *testing.T) {
		dir := newRepo(t)
		gitIn(t, dir, "-c", "tag.gpgsign=false", "tag", "-a", "v9.9.9", "-m", "x")
		t.Chdir(dir)
		got, found, err := remoteRef("refs/tags/v9.9.9")
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, gitOut(t, dir, "rev-parse", "HEAD"), got)
	})

	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("無い ref は誤りでなく無いと返す", func(t *testing.T) {
		t.Chdir(newRepo(t))
		_, found, err := remoteRef("refs/heads/release/v9.9.9")
		require.NoError(t, err)
		assert.False(t, found)
	})

	// **exit code 2 だけが「無い」である。** 照会の失敗を「無い」と読むと、在る線へ向かって進む。
	//nolint:paralleltest // 親が t.Chdir を使うため並列化不可
	t.Run("origin を解決できなければ無いと読まずに errRemoteRef", func(t *testing.T) {
		dir := newRepo(t)
		t.Chdir(dir)
		gitIn(t, dir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "no-such-repo"))
		_, found, err := remoteRef("refs/heads/production")
		require.ErrorIs(t, err, errRemoteRef)
		assert.False(t, found)
	})
}

const (
	tagCommitCall   = "git rev-parse --verify v1.2.4^{commit}"
	tagTreeCall     = "git rev-parse --verify v1.2.4^{tree}"
	releaseViewCall = "gh release view v1.2.4 --repo o/r --json tagName,isDraft,assets"
	releaseViewBody = `{"tagName":"v1.2.4","isDraft":false,"assets":[{"name":"release-record.json"}]}`
)

// publishedRunner は、v1.2.4 が origin に在り、公開済みの Release に達成の記録が添えてあり、次の線 release/v1.3.0 が
// まだ無く、token が push と管理者の権限を持つ状態の runner を返す。線は作った後の読み直しで現れる。
func publishedRunner(t *testing.T) *fakeRunner {
	t.Helper()

	f := lineRunner()
	f.outputSeq[defaultReadCall] = []string{oldLine + "\n", "release/v1.3.0\n"}
	f.refs[tagRef] = fakeSHA
	f.refSeq = map[string][]string{lineRef: {"", fakeSHA}}
	f.outputs[tagCommitCall] = fakeSHA + "\n"
	f.outputs[tagTreeCall] = resumeTree + "\n"
	f.outputs[releaseViewCall] = releaseViewBody
	f.outputs[assetGetCall] = string(metRecord(t, true, "v1.2.4", fakeSHA))
	f.outputs[permCall] = `{"admin":true,"push":true}`

	return f
}

// ghNotFound は、gh が Release を見つけられずに終わったときの誤りを返す。
func ghNotFound() error {
	return xerrors.Wrap(&exec.ExitError{Stderr: []byte("release not found\n")}, "failed: gh release view")
}

func Test_releaseNotFound(t *testing.T) {
	t.Parallel()

	t.Run("gh が release not found と答えて終わったなら真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, releaseNotFound(ghNotFound()))
	})

	for name, stderr := range map[string]string{"末尾の改行が CRLF": "release not found\r\n", "末尾に改行が無い": "release not found"} {
		t.Run(name+"でも真", func(t *testing.T) {
			t.Parallel()
			assert.True(t, releaseNotFound(&exec.ExitError{Stderr: []byte(stderr)}))
		})
	}

	t.Run("ほかの stderr で終わったなら偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, releaseNotFound(&exec.ExitError{Stderr: []byte("HTTP 502\n")}))
	})

	// 文言を含むだけのほかの失敗を「無い」と読むと、在る Release に重ねて作ろうとする。
	for name, stderr := range map[string]string{
		"文言の前に別の文":        "error: release not found in cache; HTTP 502\n",
		"文言の後に別の行":        "release not found\nHTTP 502\n",
		"別の名前の not found": "asset release not found\n",
		"前に改行、後に改行2つ":     "\nrelease not found\n\n",
		"前後に空白":           " release not found \n",
		"改行の無い文言の後に空白":    "release not found ",
		"後に改行2つ":          "release not found\n\n",
	} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()
			assert.False(t, releaseNotFound(&exec.ExitError{Stderr: []byte(stderr)}))
		})
	}

	t.Run("終了の誤りでなければ偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, releaseNotFound(errFakeCommand))
		assert.False(t, releaseNotFound(nil))
	})
}

func Test_lookupRelease(t *testing.T) {
	t.Parallel()

	t.Run("公開済みの Release なら在ると返し、asset の名前を返す", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		found, assets, err := lookupRelease(f.runner(), "o/r", "v1.2.4")
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, []string{recordAsset}, assets)
		assert.Equal(t, []string{releaseViewCall}, f.calls)
	})

	t.Run("gh が Release を見つけられなければ、誤りでなく無いと返す", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.errOn = map[string]error{releaseViewCall: ghNotFound()}
		found, _, err := lookupRelease(f.runner(), "o/r", "v1.2.4")
		require.NoError(t, err)
		assert.False(t, found)
	})

	t.Run("下書きなら errReleaseDraft", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.outputs[releaseViewCall] = `{"tagName":"v1.2.4","isDraft":true,"assets":[{"name":"release-record.json"}]}`
		_, _, err := lookupRelease(f.runner(), "o/r", "v1.2.4")
		require.ErrorIs(t, err, errReleaseDraft)
	})

	for name, body := range map[string]string{
		"タグが違う":           `{"tagName":"v1.2.3","isDraft":false,"assets":[{"name":"release-record.json"}]}`,
		"assets が無い":      `{"tagName":"v1.2.4","isDraft":false}`,
		"isDraft が無い":     `{"tagName":"v1.2.4","assets":[{"name":"release-record.json"}]}`,
		"tagName が無い":     `{"isDraft":false,"assets":[{"name":"release-record.json"}]}`,
		"名前の無い asset":     `{"tagName":"v1.2.4","isDraft":false,"assets":[{"name":"release-record.json"},{"name":""}]}`,
		"name の欠けた asset": `{"tagName":"v1.2.4","isDraft":false,"assets":[{"name":"release-record.json"},{}]}`,
		"JSON でない":        "not json",
	} {
		t.Run(name+"なら errReleaseResponse", func(t *testing.T) {
			t.Parallel()
			f := publishedRunner(t)
			f.outputs[releaseViewCall] = body
			_, _, err := lookupRelease(f.runner(), "o/r", "v1.2.4")
			require.ErrorIs(t, err, errReleaseResponse)
		})
	}

	// 読めないことを「無い」と読むと、在る Release に重ねて作ろうとする。
	t.Run("ほかの理由で読めなければ無いと読まずにその誤り", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.errOn = map[string]error{releaseViewCall: ghExit("HTTP 502")}
		found, _, err := lookupRelease(f.runner(), "o/r", "v1.2.4")
		require.Error(t, err)
		assert.False(t, found)
	})
}

func Test_checkRelease(t *testing.T) {
	t.Parallel()

	t.Run("そのタグの公開済みの Release に記録の asset があれば通す", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		require.NoError(t, checkRelease(f.runner(), "o/r", "v1.2.4"))
		assert.Equal(t, []string{releaseViewCall}, f.calls)
	})

	t.Run("記録の asset が無ければ errResumeLineRelease", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.outputs[releaseViewCall] = `{"tagName":"v1.2.4","isDraft":false,"assets":[{"name":"other.json"}]}`
		require.ErrorIs(t, checkRelease(f.runner(), "o/r", "v1.2.4"), errResumeLineRelease)
	})

	t.Run("Release が無ければ errResumeLineRelease", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.errOn = map[string]error{releaseViewCall: ghNotFound()}
		require.ErrorIs(t, checkRelease(f.runner(), "o/r", "v1.2.4"), errResumeLineRelease)
	})

	t.Run("下書きなら errReleaseDraft", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.outputs[releaseViewCall] = `{"tagName":"v1.2.4","isDraft":true,"assets":[{"name":"release-record.json"}]}`
		err := checkRelease(f.runner(), "o/r", "v1.2.4")
		require.ErrorIs(t, err, errReleaseDraft)
		require.NotErrorIs(t, err, errResumeLineRelease)
	})

	t.Run("isDraft だけが欠けた応答なら errReleaseResponse", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.outputs[releaseViewCall] = `{"tagName":"v1.2.4","assets":[{"name":"release-record.json"}]}`
		require.ErrorIs(t, checkRelease(f.runner(), "o/r", "v1.2.4"), errReleaseResponse)
	})

	// 読めないことを「無い」と読むと、tag-resume へ誤って案内する。
	t.Run("Release を読めなければ無いと読まずにその誤り", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.failOn = releaseViewCall
		err := checkRelease(f.runner(), "o/r", "v1.2.4")
		require.ErrorIs(t, err, errFakeCommand)
		require.NotErrorIs(t, err, errResumeLineRelease)
	})
}

func Test_checkPublished(t *testing.T) {
	t.Parallel()

	t.Run("origin のタグと公開済みの Release の達成の記録を確かめ、リポジトリとタグの commit を返す", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		repo, sha, err := checkPublished(f.runner(), "v1.2.4")
		require.NoError(t, err)
		assert.Equal(t, "o/r", repo)
		assert.Equal(t, fakeSHA, sha)
		assert.Equal(t, []string{
			ghRepoCall, remoteCall, pushURLCall, tagRefCall, fetchTagsCall, tagCommitCall, tagTreeCall,
			releaseViewCall, assetGetCall,
		}, f.calls)
	})

	cases := map[string]struct {
		setup func(f *fakeRunner)
		want  error
	}{
		"origin にタグが無い":         {func(f *fakeRunner) { delete(f.refs, tagRef) }, errResumeNoTag},
		"origin のタグを照会できない":     {func(f *fakeRunner) { f.refFailOn = tagRef }, errRemoteRef},
		"手元のタグが origin と違う":     {func(f *fakeRunner) { f.outputs[tagCommitCall] = resumeTree + "\n" }, errResumeNoTag},
		"Release が無い":           {func(f *fakeRunner) { f.errOn = map[string]error{releaseViewCall: ghNotFound()} }, errResumeLineRelease},
		"Release が下書き":          {func(f *fakeRunner) { f.outputs[releaseViewCall] = strings.Replace(releaseViewBody, "false", "true", 1) }, errReleaseDraft},
		"origin と gh の対象が違う":    {func(f *fakeRunner) { f.outputs[ghRepoCall] = "other/r\n" }, errRepo},
		"Release の記録が JSON でない": {func(f *fakeRunner) { f.outputs[assetGetCall] = "not json" }, errResumeRecord},
	}
	for name, tc := range cases {
		t.Run(name+"なら止まる", func(t *testing.T) {
			t.Parallel()
			f := publishedRunner(t)
			tc.setup(f)
			_, _, err := checkPublished(f.runner(), "v1.2.4")
			require.ErrorIs(t, err, tc.want)
		})
	}

	t.Run("Release の記録が未達なら errResumeRecord", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.outputs[assetGetCall] = string(metRecord(t, false, "v1.2.4", fakeSHA))
		_, _, err := checkPublished(f.runner(), "v1.2.4")
		require.ErrorIs(t, err, errResumeRecord)
	})
}

func Test_advanceLine(t *testing.T) {
	t.Parallel()

	t.Run("線が無ければ、基点と古い線と権限を確かめてから作成・切り替え・読み直しの順に進む", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		require.NoError(t, advanceLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0", true))
		assert.Equal(t, []string{
			lineRefCall, defaultReadCall, baseRefCall, oldFetchCall, logCall, permCall,
			lineCreateCall, lineDefaultCall, defaultReadCall, lineRefCall,
		}, f.calls)
	})

	t.Run("線がタグの commit に在れば、基点を見ずに権限を確かめて切り替えだけを行う", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.refSeq = nil
		require.NoError(t, advanceLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0", true))
		assert.Equal(t, []string{
			lineRefCall, defaultReadCall, oldFetchCall, logCall, permCall, lineDefaultCall, defaultReadCall, lineRefCall,
		}, f.calls)
	})

	t.Run("権限が無ければ書き込まない", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.outputs[permCall] = `{"admin":false,"push":true}`
		require.ErrorIs(t, advanceLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0", true), errPermission)
		assert.NotContains(t, f.calls, lineCreateCall)
		assert.NotContains(t, f.calls, lineDefaultCall)
	})

	// 在ると確かめた後の段では線を作らない。作れる状態でも、見えなくなった線を作り直すかは人が決める。
	t.Run("線を作らない段で線が無ければ、基点も古い線も権限も作れる状態でも何も書かずに errLineVanished", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		err := advanceLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0", false)
		require.ErrorIs(t, err, errLineVanished)
		assert.Empty(t, writes(f.calls))
		assert.NotContains(t, f.calls, permCall)
	})

	t.Run("線を照会できなければ何もしない", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.refFailOn = lineRef
		require.ErrorIs(t, advanceLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0", true), errRemoteRef)
		assert.Equal(t, []string{lineRefCall}, f.calls)
	})

	t.Run("デフォルトブランチを読めなければ何もしない", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.failOn = defaultReadCall
		require.ErrorIs(t, advanceLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0", true), errFakeCommand)
		assert.Equal(t, []string{lineRefCall, defaultReadCall}, f.calls)
	})
}

//nolint:paralleltest // t.Chdir でプロセスの作業ディレクトリを変えるため並列化不可
func Test_resumeLine(t *testing.T) {
	// fixture は、作業ディレクトリを移して、公開済みで線の無い状態の runner を返す。
	fixture := func(t *testing.T) *fakeRunner {
		t.Helper()
		t.Chdir(t.TempDir())

		return publishedRunner(t)
	}
	// lineExists は、線がタグの commit で origin に在る状態にする。
	lineExists := func(f *fakeRunner) {
		f.refSeq = nil
		f.refs[lineRef] = fakeSHA
	}
	noRewrite := func(t *testing.T, f *fakeRunner) {
		t.Helper()
		for _, c := range []string{annotateTagCall, tagPushCall, releaseCreateCall, assetUploadCall} {
			assert.NotContains(t, f.calls, c)
		}
	}

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線が無く基点がタグの commit のままなら、作成・切り替え・確かめを行う", func(t *testing.T) {
		f := fixture(t)
		require.NoError(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"))
		assert.Equal(t, []string{
			statusCall, ghRepoCall, remoteCall, pushURLCall, tagRefCall, fetchTagsCall, tagCommitCall, tagTreeCall,
			releaseViewCall, assetGetCall,
			lineRefCall, defaultReadCall, baseRefCall, oldFetchCall, logCall, permCall,
			lineCreateCall, lineDefaultCall, defaultReadCall, lineRefCall,
		}, f.calls)
		noRewrite(t, f)
		assert.NoFileExists(t, filepath.Join(recordDir, "v1.2.4.lock"))
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線がタグの commit に在りデフォルトブランチが古い線なら、切り替えと確かめだけを行う", func(t *testing.T) {
		f := fixture(t)
		lineExists(f)
		require.NoError(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"))
		assert.Equal(t, []string{
			statusCall, ghRepoCall, remoteCall, pushURLCall, tagRefCall, fetchTagsCall, tagCommitCall, tagTreeCall,
			releaseViewCall, assetGetCall,
			lineRefCall, defaultReadCall, oldFetchCall, logCall, permCall,
			lineDefaultCall, defaultReadCall, lineRefCall,
		}, f.calls)
		noRewrite(t, f)
	})

	// 線が在ると branch-* は線を切れないので、基点が動いたことで止まると戻る道が無い。
	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線がタグの commit に在れば、基点が動いていても切り替える", func(t *testing.T) {
		f := fixture(t)
		lineExists(f)
		f.refs[baseRef] = strings.Repeat("2", 40)
		require.NoError(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"))
		assert.NotContains(t, f.calls, baseRefCall)
		assert.Contains(t, f.calls, lineDefaultCall)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線がタグの commit に在り古い線に届かない commit があれば、運ぶべきものとして出したうえで切り替える", func(t *testing.T) {
		f := fixture(t)
		lineExists(f)
		f.outputs[logCall] = "abc1234 未昇格の変更\n"
		var buf strings.Builder
		log.SetOutput(&buf)
		t.Cleanup(func() { log.SetOutput(os.Stderr) })

		require.NoError(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"))
		assert.Contains(t, f.calls, lineDefaultCall)
		assert.Contains(t, buf.String(), "1 件")
		assert.Contains(t, buf.String(), "abc1234 未昇格の変更")
		assert.Contains(t, buf.String(), "Pull Request")
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線がタグの commit に在りデフォルトブランチも線なら、権限を見ずに確かめだけを行う", func(t *testing.T) {
		f := fixture(t)
		lineExists(f)
		f.outputSeq[defaultReadCall] = []string{"release/v1.3.0\n"}
		f.outputs[permCall] = `{"admin":false,"push":false}`
		require.NoError(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"))
		assert.Equal(t, []string{
			statusCall, ghRepoCall, remoteCall, pushURLCall, tagRefCall, fetchTagsCall, tagCommitCall, tagTreeCall,
			releaseViewCall, assetGetCall,
			lineRefCall, defaultReadCall, defaultReadCall, lineRefCall,
		}, f.calls)
	})

	// 線が在ると branch-* は同じ名前の線を作れないので、branch-* を示さない。
	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線の先頭がタグの commit と違えば、何も書かずに期待と観測を出して人の判断を求める", func(t *testing.T) {
		f := fixture(t)
		f.refSeq = nil
		f.refs[lineRef] = strings.Repeat("2", 40)
		err := resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor")
		require.ErrorIs(t, err, errLineHead)
		require.ErrorIs(t, err, errLineDecision)
		require.NotErrorIs(t, err, errLineStale)
		require.NotErrorIs(t, err, errLineIncomplete)
		assert.Contains(t, err.Error(), "期待 "+fakeSHA+"・観測 "+strings.Repeat("2", 40))
		assert.NotContains(t, err.Error(), "make branch-minor で")
		assert.Empty(t, writes(f.calls))
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線を作る段で refs API が 422 を返し、線がタグの commit に在れば、切り替えと確かめへ進む", func(t *testing.T) {
		f := fixture(t)
		_ = apiFails(f, http.StatusUnprocessableEntity, "gh: Reference already exists (HTTP 422)")
		f.refSeq = map[string][]string{lineRef: {"", fakeSHA}}
		require.NoError(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"))
		assert.Equal(t, []string{lineCreateCall, lineRefCall, lineDefaultCall, defaultReadCall, lineRefCall}, f.calls[len(f.calls)-5:])
		assert.Equal(t, []string{lineCreateCall, lineDefaultCall}, writes(f.calls))
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線を作る段で refs API が 422 を返し、線が別の commit なら、切り替えずに人の判断を求める", func(t *testing.T) {
		f := fixture(t)
		_ = apiFails(f, http.StatusUnprocessableEntity, "gh: Reference already exists (HTTP 422)")
		f.refSeq = map[string][]string{lineRef: {"", strings.Repeat("2", 40)}}
		err := resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor")
		require.ErrorIs(t, err, errLineDecision)
		assert.Equal(t, []string{lineCreateCall}, writes(f.calls))
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線を作る段で refs API が 422 でない失敗を返せば、切り替えずに tag-line-resume を示す", func(t *testing.T) {
		f := fixture(t)
		f.errOn = map[string]error{lineCreateCall: errAPI500}
		err := resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor")
		require.ErrorIs(t, err, errAPI500)
		require.ErrorIs(t, err, errLineIncomplete)
		assert.Equal(t, []string{lineCreateCall}, writes(f.calls))
	})

	for name, setup := range map[string]func(f *fakeRunner){
		"線が無い": func(_ *fakeRunner) {},
		"線がタグの commit に在り、デフォルトブランチが古い線": func(f *fakeRunner) { lineExists(f) },
	} {
		//nolint:paralleltest // t.Chdir を使うため並列化不可
		t.Run(name+"とき、管理者の権限が無ければ書き込まずに止まる", func(t *testing.T) {
			f := fixture(t)
			setup(f)
			f.outputs[permCall] = `{"admin":false,"push":true}`
			err := resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor")
			require.ErrorIs(t, err, errPermission)
			require.ErrorIs(t, err, errLineIncomplete)
			assert.NotContains(t, f.calls, lineCreateCall)
			assert.NotContains(t, f.calls, lineDefaultCall)
		})
	}

	stale := map[string]struct {
		setup func(f *fakeRunner)
		want  error
	}{
		"線が無く、基点が動いた":              {func(f *fakeRunner) { f.refs[baseRef] = strings.Repeat("2", 40) }, errLineBaseMoved},
		"タグより新しい release の線がデフォルト": {func(f *fakeRunner) { f.outputSeq[defaultReadCall] = []string{"release/v1.4.0\n"} }, errNewerLine},
		"線が無く、古い線に昇格していない変更がある":    {func(f *fakeRunner) { f.outputs[logCall] = "abc1234 x\n" }, errUnpromoted},
		"デフォルトブランチが hotfix の線":     {func(f *fakeRunner) { f.outputSeq[defaultReadCall] = []string{"hotfix/v1.2.5\n"} }, errDefaultNotRelease},
	}
	for name, tc := range stale {
		//nolint:paralleltest // t.Chdir を使うため並列化不可
		t.Run(name+"なら何も作らず branch-<種別> を示す", func(t *testing.T) {
			f := fixture(t)
			f.refSeq = map[string][]string{lineRef: {""}}
			tc.setup(f)
			err := resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor")
			require.ErrorIs(t, err, tc.want)
			require.ErrorIs(t, err, errLineStale)
			assert.Contains(t, err.Error(), "make branch-minor")
			assert.NotContains(t, f.calls, lineCreateCall)
			assert.NotContains(t, f.calls, lineDefaultCall)
			noRewrite(t, f)
		})
	}

	// 線がタグの commit に在ると branch-* は同じ名前の線を作れず、切り替えも戻しになるので、人の判断を求める。
	for name, def := range map[string]string{"切る線より新しい release の線": "release/v1.4.0", "hotfix の線": "hotfix/v1.2.5"} {
		//nolint:paralleltest // t.Chdir を使うため並列化不可
		t.Run("線がタグの commit に在り、デフォルトブランチが"+name+"なら、何も書かずに人の判断を求める", func(t *testing.T) {
			f := fixture(t)
			lineExists(f)
			f.outputSeq[defaultReadCall] = []string{def + "\n"}
			err := resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor")
			require.ErrorIs(t, err, errLineBlocked)
			require.ErrorIs(t, err, errLineDecision)
			require.NotErrorIs(t, err, errLineStale)
			assert.NotContains(t, err.Error(), "make branch-minor で")
			assert.Contains(t, err.Error(), def)
			assert.Contains(t, err.Error(), "release/v1.3.0 は既にタグの commit "+fakeSHA+" に在ります")
			assert.Contains(t, err.Error(), "人の判断が要ります")
			assert.NotContains(t, err.Error(), "別の commit")
			assert.NotContains(t, err.Error(), "NEXT=none")
			assert.Empty(t, writes(f.calls))
		})
	}

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("線が無いと読んだ後に基点が動き、その間に線がタグの commit に作られていれば、切り替えて確かめる", func(t *testing.T) {
		f := fixture(t)
		f.refs[baseRef] = strings.Repeat("2", 40)
		f.refSeq = map[string][]string{lineRef: {"", fakeSHA}}
		f.outputSeq[defaultReadCall] = []string{oldLine + "\n", oldLine + "\n", "release/v1.3.0\n"}
		require.NoError(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"))
		assert.Equal(t, []string{lineDefaultCall}, writes(f.calls))
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("Release か記録が揃っていなければ線に触れない", func(t *testing.T) {
		f := fixture(t)
		f.errOn = map[string]error{releaseViewCall: ghNotFound()}
		require.ErrorIs(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"), errResumeLineRelease)
		assert.NotContains(t, f.calls, lineRefCall)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("作業ツリーが汚れていれば origin を照会しない", func(t *testing.T) {
		f := fixture(t)
		f.outputs[statusCall] = " M x\n"
		require.ErrorIs(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"), errDirtyWorktree)
		assert.Equal(t, []string{statusCall, "git status --short"}, f.calls)
	})

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("同じ版の別の実行がロックを持っていれば何もしない", func(t *testing.T) {
		f := fixture(t)
		require.NoError(t, os.MkdirAll(recordDir, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(recordDir, "v1.2.4.lock"), nil, 0o600))
		require.ErrorIs(t, resumeLine(f.runner(), testDecl, "production", "v1.2.4", "minor"), errLocked)
		assert.Empty(t, f.calls)
	})

	for name, tc := range map[string]struct {
		tag, kind string
		want      error
	}{
		"版の形でない":   {"v1.02.4", "minor", errVersionFormat},
		"種別が none": {"v1.2.4", noLine, errNextKind},
		"種別が未知":    {"v1.2.4", "hotfix", errNextKind},
	} {
		//nolint:paralleltest // t.Chdir を使うため並列化不可
		t.Run(name+"なら手順を 1 つも実行しない", func(t *testing.T) {
			f := fixture(t)
			require.ErrorIs(t, resumeLine(f.runner(), testDecl, "production", tc.tag, tc.kind), tc.want)
			assert.Empty(t, f.calls)
			assert.NoDirExists(t, recordDir)
		})
	}
}

func Test_checkNextKind(t *testing.T) {
	t.Parallel()

	for _, kind := range []string{"patch", "minor", "major"} {
		t.Run(kind+" は none を許すかに関わらず受け付ける", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkNextKind(kind, true))
			require.NoError(t, checkNextKind(kind, false))
		})
	}

	t.Run("none は許すときだけ受け付ける", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkNextKind(noLine, true))
		require.ErrorIs(t, checkNextKind(noLine, false), errNextKind)
	})

	for _, kind := range []string{"", "hotfix", "Minor", "minor "} {
		t.Run(strconv.Quote(kind)+" は errNextKind", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkNextKind(kind, true), errNextKind)
		})
	}
}

func Test_parseTagFlags(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("フラグの値と、明示されたフラグの名前を返す", func(t *testing.T) {
			t.Parallel()
			a, err := parseTagFlags([]string{"-bump", "minor", "-next", "patch"}, io.Discard)
			require.NoError(t, err)
			assert.Equal(t, "minor", a.bump)
			assert.Equal(t, "patch", a.next)
			assert.Equal(t, map[string]bool{"bump": true, "next": true}, a.set)
		})

		t.Run("-resume は -next を求めない", func(t *testing.T) {
			t.Parallel()
			a, err := parseTagFlags([]string{"-resume", "v1.2.4"}, io.Discard)
			require.NoError(t, err)
			assert.Equal(t, "v1.2.4", a.resume)
		})

		t.Run("-resume-line は線を切る種別を受ける", func(t *testing.T) {
			t.Parallel()
			a, err := parseTagFlags([]string{"-resume-line", "v1.2.4", "-next", "major"}, io.Discard)
			require.NoError(t, err)
			assert.Equal(t, "v1.2.4", a.resumeLine)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			args []string
			want error
		}{
			"-next が無い":                     {[]string{"-bump", "patch"}, errNextKind},
			"-next が未知":                     {[]string{"-version", "v1.2.4", "-next", "x"}, errNextKind},
			"-version と -bump の同時指定":        {[]string{"-version", "v1.2.4", "-bump", "patch", "-next", "none"}, errVersionWithBump},
			"-resume と -bump の同時指定":         {[]string{"-resume", "v1.2.4", "-bump", "patch"}, errResumeFlags},
			"-resume-line と -version の同時指定": {[]string{"-resume-line", "v1.2.4", "-version", "v1.2.4", "-next", "minor"}, errResumeLineFlags},
			"-resume-line で none":           {[]string{"-resume-line", "v1.2.4", "-next", "none"}, errNextKind},
			"ヘルプ要求":                         {[]string{"-h"}, errHelpRequested},
			"フラグの後の余分な引数":                   {[]string{"-version", "v1.2.4", "-next", "none", "stray", "-resume", "v1.2.3"}, errExtraArgs},
		} {
			t.Run(name+"なら止まる", func(t *testing.T) {
				t.Parallel()
				_, err := parseTagFlags(tc.args, io.Discard)
				require.ErrorIs(t, err, tc.want)
			})
		}

		t.Run("解釈できないフラグは誤り", func(t *testing.T) {
			t.Parallel()
			_, err := parseTagFlags([]string{"-bogus"}, io.Discard)
			require.ErrorContains(t, err, "failed to parse flags")
		})
	})
}

func Test_checkArgs(t *testing.T) {
	t.Parallel()

	t.Run("tag の -next の誤りを返す", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkArgs([]string{"tag", "-bump", "patch"}), errNextKind)
	})

	t.Run("tag のヘルプ要求は誤りにしない", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkArgs([]string{"tag", "-h"}))
	})

	t.Run("正しい tag の引数は通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkArgs([]string{"tag", "-bump", "patch", "-next", "minor"}))
	})

	for name, args := range map[string][]string{"空": nil, "branch": {"branch", "-bump", "minor"}, "未知のサブコマンド": {"bogus"}} {
		t.Run(name+"は見ずに通す（execute が扱う）", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkArgs(args))
		})
	}
}

func Test_isStale(t *testing.T) {
	t.Parallel()

	for _, stale := range []error{errLineBaseMoved, errUnpromoted, errNewerLine, errDefaultNotRelease} {
		t.Run(stale.Error()+" は真", func(t *testing.T) {
			t.Parallel()
			assert.True(t, isStale(xerrors.Wrap(stale, "x")))
		})
	}

	for _, other := range []error{errLineHead, errLineBlocked, errRemoteRef, errFakeCommand} {
		t.Run(other.Error()+" は偽", func(t *testing.T) {
			t.Parallel()
			assert.False(t, isStale(other))
		})
	}
}

func Test_incompleteError(t *testing.T) {
	t.Parallel()

	t.Run("元の誤りに tag-line-resume の案内を添える", func(t *testing.T) {
		t.Parallel()
		err := incompleteError(errFakeCommand, "v1.2.4", "minor")
		require.ErrorIs(t, err, errFakeCommand)
		require.ErrorIs(t, err, errLineIncomplete)
		assert.Contains(t, err.Error(), "make tag-line-resume VERSION=v1.2.4 NEXT=minor")
	})
}

func Test_settleLine(t *testing.T) {
	t.Parallel()

	settle := func(f *fakeRunner, cause error) error {
		return settleLine(f.runner(), testDecl, "o/r", "production", fakeSHA, "release/v1.3.0", "v1.2.4", "minor", cause)
	}

	t.Run("線を切れない状態で予定の線が無ければ branch-<種別> を示す", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		delete(f.refs, lineRef)
		f.refSeq = nil
		err := settle(f, errLineBaseMoved)
		require.ErrorIs(t, err, errLineStale)
		assert.Contains(t, err.Error(), "make branch-minor")
		assert.Equal(t, []string{lineRefCall}, f.calls)
	})

	t.Run("線を切れない状態で予定の線が別の commit なら、期待と観測を出して人の判断を求める", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.refSeq = nil
		f.refs[lineRef] = strings.Repeat("2", 40)
		err := settle(f, errUnpromoted)
		require.ErrorIs(t, err, errLineDecision)
		require.ErrorIs(t, err, errLineHead)
		require.ErrorIs(t, err, errUnpromoted)
		require.NotErrorIs(t, err, errLineStale)
		assert.Contains(t, err.Error(), "期待 "+fakeSHA+"・観測 "+strings.Repeat("2", 40))
		assert.Empty(t, writes(f.calls))
	})

	t.Run("タグの commit に在ると確かめた線が、続く照会で無くなっていれば、作らずに人の判断を求める", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.refSeq = map[string][]string{lineRef: {fakeSHA, ""}}
		err := settle(f, errLineBaseMoved)
		require.ErrorIs(t, err, errLineVanished)
		require.ErrorIs(t, err, errLineDecision)
		require.NotErrorIs(t, err, errLineStale)
		require.NotErrorIs(t, err, errLineIncomplete)
		assert.Empty(t, writes(f.calls))
	})

	// 線が見えなくなったことは、デフォルトブランチを読めなくても変わらない。
	t.Run("在ると確かめた線が無くなっていれば、デフォルトブランチを読めなくても、2回の照会だけで人の判断を求める", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.refSeq = map[string][]string{lineRef: {fakeSHA, ""}}
		f.failOn = defaultReadCall
		err := settle(f, errLineBaseMoved)
		require.ErrorIs(t, err, errLineVanished)
		require.ErrorIs(t, err, errLineDecision)
		require.NotErrorIs(t, err, errLineIncomplete)
		require.NotErrorIs(t, err, errFakeCommand)
		assert.Equal(t, []string{lineRefCall, lineRefCall}, f.calls)
		assert.NotContains(t, err.Error(), "tag-line-resume")
		assert.NotContains(t, err.Error(), "同じ名前")
		assert.Empty(t, writes(f.calls))
	})

	t.Run("線を切れない状態で予定の線がタグの commit に在れば、デフォルトブランチの状態から切り替えて確かめる", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.refSeq = nil
		require.NoError(t, settle(f, errLineBaseMoved))
		assert.Equal(t, []string{lineDefaultCall}, writes(f.calls))
	})

	t.Run("予定の線を照会できなければ branch-* を示さず tag-line-resume を示す", func(t *testing.T) {
		t.Parallel()
		f := publishedRunner(t)
		f.refFailOn = lineRef
		err := settle(f, errLineBaseMoved)
		require.ErrorIs(t, err, errRemoteRef)
		require.ErrorIs(t, err, errLineBaseMoved)
		require.ErrorIs(t, err, errLineIncomplete)
		require.NotErrorIs(t, err, errLineStale)
	})

	for name, cause := range map[string]error{"線を切れない状態でない誤り": errFakeCommand, "errLineHead": errLineHead, "errLineBlocked": errLineBlocked} {
		t.Run(name+"なら線を照会せずに案内を添える", func(t *testing.T) {
			t.Parallel()
			f := publishedRunner(t)
			require.Error(t, settle(f, cause))
			assert.Empty(t, f.calls)
		})
	}
}

func Test_prePublishHint(t *testing.T) {
	t.Parallel()

	t.Run("release の線でないデフォルトブランチには、NEXT=none の打ち方を添える", func(t *testing.T) {
		t.Parallel()
		err := prePublishHint(xerrors.Wrap(errDefaultNotRelease, "hotfix/v1.2.5"))
		require.ErrorIs(t, err, errDefaultNotRelease)
		assert.Contains(t, err.Error(), "NEXT=none")
	})

	t.Run("ほかの誤りはそのまま返す", func(t *testing.T) {
		t.Parallel()
		err := prePublishHint(errUnpromoted)
		require.ErrorIs(t, err, errUnpromoted)
		assert.NotContains(t, err.Error(), "NEXT=none")
	})
}

func Test_needsDecision(t *testing.T) {
	t.Parallel()

	for _, e := range []error{errLineHead, errLineBlocked, errLineVanished} {
		t.Run(e.Error()+" は真", func(t *testing.T) {
			t.Parallel()
			assert.True(t, needsDecision(xerrors.Wrap(e, "x")))
		})
	}

	for _, e := range []error{errLineBaseMoved, errUnpromoted, errDefaultNotRelease, errFakeCommand} {
		t.Run(e.Error()+" は偽", func(t *testing.T) {
			t.Parallel()
			assert.False(t, needsDecision(e))
		})
	}
}
