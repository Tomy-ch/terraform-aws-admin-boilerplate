package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dirEntry は、dir の下のただ1つの項目を返します。
func dirEntry(t *testing.T, dir string) os.DirEntry {
	t.Helper()
	es, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, es, 1)

	return es[0]
}

func Test_treeBlobs(t *testing.T) {
	t.Parallel()

	t.Run("通常のファイルの blob の項目を、path ごとの mode とハッシュにする", func(t *testing.T) {
		t.Parallel()
		raw := "100644 blob aaaa\ta/b.go\x00100755 blob bbbb\tx.sh\x00"
		got, err := treeBlobs("T", []byte(raw))
		require.NoError(t, err)
		assert.Equal(t, map[string][2]string{"a/b.go": {"100644", "aaaa"}, "x.sh": {"100755", "bbbb"}}, got)
	})

	t.Run("blob でない項目、通常のファイルでない mode、読めない項目は errGit を返す", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{"040000 tree aaaa\tdir\x00", "120000 blob aaaa\tlink\x00", "100644 blob aaaa a\x00", ""} {
			_, err := treeBlobs("T", []byte(raw))
			require.ErrorIs(t, err, errGit, raw)
		}
	})
}

func Test_matchBlob(t *testing.T) {
	t.Parallel()

	out := t.TempDir()
	p := filepath.Join(out, "a.txt")
	require.NoError(t, os.WriteFile(p, []byte("x\n"), 0o600))
	e := dirEntry(t, out)

	t.Run("一覧に在り、mode とハッシュが一致すれば誤りなし", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, matchBlob("T", out, p, e, map[string][2]string{"a.txt": {"100644", blobHash([]byte("x\n"))}}))
	})

	t.Run("一覧に無いか、mode かハッシュが違えば errGit を返す", func(t *testing.T) {
		t.Parallel()
		for _, want := range []map[string][2]string{
			{},
			{"a.txt": {"100755", blobHash([]byte("x\n"))}},
			{"a.txt": {"100644", blobHash([]byte("y\n"))}},
		} {
			require.ErrorIs(t, matchBlob("T", out, p, e, want), errGit)
		}
	})
}

func Test_jobMakeReasons(t *testing.T) {
	t.Parallel()

	checkout := wfStep{Uses: "actions/checkout@abc", With: map[string]string{"ref": "${{ github.event.pull_request.base.sha }}"}}

	t.Run("base の commit を checkout した後に宣言の在る入口を呼べば、理由なしで checkout を報せる", func(t *testing.T) {
		t.Parallel()
		got, sawBase := jobMakeReasons("f", "j", wfJob{Steps: []wfStep{checkout, {Run: "make a"}}}, map[string]bool{"a": true})
		assert.Empty(t, got)
		assert.True(t, sawBase)
	})

	t.Run("base の commit を checkout して make を呼ばなければ理由にする", func(t *testing.T) {
		t.Parallel()
		got, sawBase := jobMakeReasons("f", "j", wfJob{Steps: []wfStep{checkout, {Run: "echo"}}}, nil)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "job j は base の commit を checkout するのに")
		assert.True(t, sawBase)
	})

	t.Run("base の commit を checkout しない job は理由なしで、checkout を報せない", func(t *testing.T) {
		t.Parallel()
		got, sawBase := jobMakeReasons("f", "j", wfJob{Steps: []wfStep{{Run: "make b"}}}, nil)
		assert.Empty(t, got)
		assert.False(t, sawBase)
	})
}

func Test_jobScan_step(t *testing.T) {
	t.Parallel()

	t.Run("base の木で working-directory を持って make を呼ぶ step を理由にする", func(t *testing.T) {
		t.Parallel()
		j := jobScan{file: "f", id: "j", based: true, declared: map[string]bool{"a": true}}
		j.step(1, wfStep{WorkingDirectory: "sub", Run: "make a"})
		require.Len(t, j.reasons, 1)
		assert.Contains(t, j.reasons[0], "step 2 が working-directory で make を呼び")
		assert.Equal(t, 1, j.calls)
	})

	t.Run("base の木でなければ make の呼び出しを数えない", func(t *testing.T) {
		t.Parallel()
		j := jobScan{file: "f", id: "j"}
		j.step(0, wfStep{Run: "make x"})
		assert.Empty(t, j.reasons)
		assert.Zero(t, j.calls)
	})

	t.Run("checkout の step で直下の木を判定し直す", func(t *testing.T) {
		t.Parallel()
		j := jobScan{file: "f", id: "j", based: true}
		j.step(0, wfStep{Uses: "actions/checkout@abc"})
		assert.False(t, j.based)
	})
}

func Test_jobScan_checkout(t *testing.T) {
	t.Parallel()

	t.Run("base の commit の ref なら直下の木を base にする", func(t *testing.T) {
		t.Parallel()
		j := jobScan{file: "f", id: "j"}
		j.checkout(wfStep{With: map[string]string{"ref": "${{ github.event.pull_request.base.sha }}", "path": "./"}})
		assert.True(t, j.based)
		assert.True(t, j.sawBase)
		assert.Empty(t, j.reasons)
	})

	t.Run("base を含むが base の commit と読めない ref は理由にする", func(t *testing.T) {
		t.Parallel()
		j := jobScan{file: "f", id: "j", sawBase: true}
		j.checkout(wfStep{With: map[string]string{"ref": "${{ github.base_ref }}"}})
		assert.False(t, j.based)
		assert.True(t, j.sawBase, "前に見た base の checkout を忘れない")
		require.Len(t, j.reasons, 1)
		assert.Contains(t, j.reasons[0], "base の commit かどうか読めません")
	})

	t.Run("別の path への checkout は直下の木を変えず、base の commit なら理由にする", func(t *testing.T) {
		t.Parallel()
		j := jobScan{file: "f", id: "j", based: true}
		j.checkout(wfStep{With: map[string]string{"ref": "${{ github.event.pull_request.base.sha }}", "path": "base/"}})
		assert.True(t, j.based)
		require.Len(t, j.reasons, 1)
		assert.Contains(t, j.reasons[0], `path "base/" に checkout し`)

		k := jobScan{file: "f", id: "j"}
		k.checkout(wfStep{With: map[string]string{"ref": "main", "path": "other"}})
		assert.Empty(t, k.reasons)
	})
}

func Test_jobScan_makeCalls(t *testing.T) {
	t.Parallel()

	t.Run("入口を数え、宣言に無い入口を理由にする", func(t *testing.T) {
		t.Parallel()
		j := jobScan{file: "f", id: "j", declared: map[string]bool{"a": true}}
		j.makeCalls(0, "make a b")
		assert.Equal(t, 2, j.calls)
		require.Len(t, j.reasons, 1)
		assert.Contains(t, j.reasons[0], "make の入口 b")
	})

	t.Run("読めない呼び出しを理由にする", func(t *testing.T) {
		t.Parallel()
		j := jobScan{file: "f", id: "j"}
		j.makeCalls(2, `make "a"`)
		assert.Zero(t, j.calls)
		require.Len(t, j.reasons, 1)
		assert.Contains(t, j.reasons[0], "step 3 の make の呼び出しを読めません")
	})
}

func Test_commandTargets(t *testing.T) {
	t.Parallel()

	t.Run("代入と env を除いた実行語が make なら、flag と変数でない語を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "b"}, commandTargets(" X=1 env make -k a V=2 b"))
	})

	t.Run("実行語が make でないか、実行語が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, commandTargets("echo make a"))
		assert.Empty(t, commandTargets("X=1 env"))
		assert.Empty(t, commandTargets(""))
	})
}

func Test_lockDecl_add(t *testing.T) {
	t.Parallel()

	newDecl := func() lockDecl {
		return lockDecl{outputs: map[string][]string{}, jobs: map[string][]string{}, artifacts: map[string][2]string{}}
	}
	f := wfFile{RunName: "rn", Jobs: map[string]wfJob{"g": {}}, names: map[string]string{"g": "g"}}

	t.Run("job・artifact・output の行を workflow ごとに集める", func(t *testing.T) {
		t.Parallel()
		c := newDecl()
		assert.Empty(t, c.add("job", "w", "g", f))
		assert.Empty(t, c.add("artifact-name", "w", "n", f))
		assert.Empty(t, c.add("artifact-file", "w", "x.json", f))
		assert.Empty(t, c.add("output", "w", "k", f))
		assert.Empty(t, c.add("run-name", "w", "rn", f))
		assert.Equal(t, []string{"g"}, c.jobs["w"])
		assert.Equal(t, [2]string{"n", "x.json"}, c.artifacts["w"])
		assert.Equal(t, []string{"k"}, c.outputs["w"])
	})

	t.Run("無い job、違う run-name、知らない種類を理由にする", func(t *testing.T) {
		t.Parallel()
		c := newDecl()
		assert.Contains(t, strings.Join(c.add("job", "w", "none", f), ""), "job none がありません")
		assert.Contains(t, strings.Join(c.add("run-name", "w", "other", f), ""), "run-name")
		assert.Contains(t, strings.Join(c.add("x", "w", "v", f), ""), "知りません")
	})
}

func Test_lockDecl_artifactReasons(t *testing.T) {
	t.Parallel()

	t.Run("名前とファイルの片方だけの artifact を理由にし、両方あれば workflow と照らす", func(t *testing.T) {
		t.Parallel()
		c := lockDecl{artifacts: map[string][2]string{"deploy-gate-admin.yaml": {"", "promotion-lock.json"}}}
		got := c.artifactReasons(wfOf(okFiles()))
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "片方しか持ちません")

		ok := lockDecl{artifacts: map[string][2]string{"deploy-gate-admin.yaml": {"promotion-lock-${{ github.run_attempt }}", "promotion-lock.json"}}}
		assert.Empty(t, ok.artifactReasons(wfOf(okFiles())))
	})
}

func Test_lockDecl_outputReasons(t *testing.T) {
	t.Parallel()

	const gate = "deploy-gate-admin.yaml"
	f, err := wfOf(okFiles()).get(gate)
	require.NoError(t, err)
	jid, _, err := f.gateStep(gate)
	require.NoError(t, err)

	t.Run("鍵が受付の書く output で、受付の job が確かめる job なら理由なし", func(t *testing.T) {
		t.Parallel()
		c := lockDecl{outputs: map[string][]string{gate: {"pr", "mode"}}, jobs: map[string][]string{gate: {f.names[jid]}}}
		assert.Empty(t, c.outputReasons(wfOf(okFiles())))
	})

	t.Run("受付を走らせる job が確かめる job でなければ理由にする", func(t *testing.T) {
		t.Parallel()
		c := lockDecl{outputs: map[string][]string{gate: {"pr", "mode"}}, jobs: map[string][]string{gate: {"other"}}}
		assert.Contains(t, strings.Join(c.outputReasons(wfOf(okFiles())), "\n"), "受付が成功を確かめる job")
	})
}

func Test_wfJob_exprSources(t *testing.T) {
	t.Parallel()

	t.Run("outputs の値と、各 step の式を持ちうる欄を、名指しを添えて返す", func(t *testing.T) {
		t.Parallel()
		j := wfJob{Outputs: map[string]string{"o": "v"}, Steps: []wfStep{{Run: "r", If: "i"}}}
		assert.ElementsMatch(t, []exprSource{{where: "output o", text: "v"}, {where: "step 1", text: "r"}, {where: "step 1", text: "i"}}, j.exprSources())
	})
}
