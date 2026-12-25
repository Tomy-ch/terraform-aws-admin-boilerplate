package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_checkMachinePaths(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"相対パスだけ":            `{"nodes":[{"id":"a","source_file":"env/dev/main.tf"}]}`,
		"AWS の側の / で始まる名前":  `{"nodes":[{"id":"a","name":"/tabp/account-baseline/x"}]}`,
		"ホームに似た別の名前のディレクトリ": `{"nodes":[{"id":"a","source_file":"modules/homepage/users.tf"}]}`,
	} {
		t.Run(name+"なら通す", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkMachinePaths([]byte(body)))
		})
	}

	for name, tc := range map[string]struct{ body, want string }{
		"macOS のホーム":         {`{"nodes":[{"id":"a"},{"id":"b","label":"/Users/secret-name/x"}]}`, "label が 1 件（最初は nodes[1].label）"},
		"Linux のホーム":         {`{"graph":{"root":"/home/secret-name/x"}}`, "root が 1 件（最初は graph.root）"},
		"root のホーム":          {`{"a":"/root/secret-name"}`, "a が 1 件（最初は a）"},
		"Windows のホーム":       {`{"a":"C:\\Users\\secret-name"}`, "a が 1 件（最初は a）"},
		"区切りが / の Windows":   {`{"a":"c:/users/secret-name"}`, "a が 1 件（最初は a）"},
		"小文字のホーム":            {`{"a":"/users/secret-name/x"}`, "a が 1 件（最初は a）"},
		"文の途中のホーム":           {`{"a":"see file:///home/secret-name/x"}`, "a が 1 件（最初は a）"},
		"配列の中の文字列":           {`{"a":[["x","/home/secret-name/x"]]}`, "a が 1 件（最初は a[0][1]）"},
		"ホームの外の絶対パスの元ファイル":   {`{"nodes":[{"source_file":"/secret-name/main.tf"}]}`, "source_file が 1 件（最初は nodes[0].source_file）"},
		"ドライブ名で始まる元ファイル":     {`{"nodes":[{"source_file":"D:\\secret-name\\main.tf"}]}`, "source_file が 1 件（最初は nodes[0].source_file）"},
		"キーの字面のホーム":          {`{"m":{"/home/secret-name/x":1}}`, "(識別子でないキー) が 1 件（最初は m.(識別子でないキー)）"},
		"パスのキーの下の値":          {`{"m":{"/secret-name":{"k":"/home/secret-name/x"}}}`, "k が 1 件（最初は m.(識別子でないキー).k）"},
		"同じ欄の2件は数えて最初の位置を出す": {`{"nodes":[{"l":"/home/secret-name/1"},{"l":"/home/secret-name/2"}]}`, "l が 2 件（最初は nodes[0].l）"},
		"欄が2つなら名前の順に並べる":     {`{"b":"/home/secret-name/1","a":"/home/secret-name/2"}`, "a が 1 件（最初は a）、b が 1 件（最初は b）"},
	} {
		t.Run(name+"は、値を出さずに落とす", func(t *testing.T) {
			t.Parallel()

			err := checkMachinePaths([]byte(tc.body))
			require.ErrorIs(t, err, errMachinePath)
			assert.Contains(t, err.Error(), tc.want)
			assert.NotContains(t, err.Error(), "secret-name")
		})
	}

	for name, body := range map[string]string{
		"空のオブジェクト": `{}`,
		"空の配列":     `[]`,
		"数だけの配列":   `[1,2]`,
		"null":     `null`,
	} {
		t.Run(name+"は、調べる文字列が0件として落とす", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkMachinePaths([]byte(body)), errNothingInspected)
		})
	}

	t.Run("JSON でなければ落とす", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkMachinePaths([]byte(`{`)), errBadGraph)
	})

	// 公開の workflow は道具の出力をログへ出さず、この文の行だけを拾う。文が食い違うと、落ちた理由がどこにも出ない。
	t.Run("公開の workflow が同じ文の行を拾う", func(t *testing.T) {
		t.Parallel()

		wf, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "workflows", workflowFile))
		require.NoError(t, err)
		assert.Contains(t, string(wf), "grep -F '"+errMachinePath.Error()+"' /tmp/graphify.log || true\n")
	})
}

func Test_pathScan_walk(t *testing.T) {
	t.Parallel()

	t.Run("値とキーの文字列を数え、文字列でない値は数えない", func(t *testing.T) {
		t.Parallel()

		s := pathScan{counts: map[string]int{}, first: map[string]string{}}
		s.walk(map[string]any{"a": []any{"x", 1.0, true, nil}, "b": map[string]any{"c": "y"}}, "", "")
		assert.Equal(t, 5, s.inspected, "キーの a・b・c と、値の x・y")
		assert.Empty(t, s.counts)
	})
}

func Test_pathScan_add(t *testing.T) {
	t.Parallel()

	t.Run("欄ごとに数え、最初の位置を保つ", func(t *testing.T) {
		t.Parallel()

		s := pathScan{counts: map[string]int{}, first: map[string]string{}}
		s.add("a", "x[0].a")
		s.add("a", "x[1].a")
		s.add("b", "b")
		assert.Equal(t, map[string]int{"a": 2, "b": 1}, s.counts)
		assert.Equal(t, map[string]string{"a": "x[0].a", "b": "b"}, s.first)
	})
}
