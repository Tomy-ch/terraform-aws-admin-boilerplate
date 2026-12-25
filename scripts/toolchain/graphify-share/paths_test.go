package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_checkMachinePaths(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"相対パスだけ":            `{"nodes":[{"id":"a","source_file":"env/dev/main.tf"}]}`,
		"AWS の側の / で始まる名前":  `{"nodes":[{"id":"a","name":"/tabp/account-baseline/x"}]}`,
		"相対パスの途中の users":    `{"nodes":[{"id":"a","source_file":"modules/users/main.tf"}]}`,
		"式の後ろの users":       `{"nodes":[{"id":"a","source":"${path.module}/users/main.tf"}]}`,
		"グロブの後ろの users":     `{"nodes":[{"id":"a","glob":"modules/*/users/main.tf"}]}`,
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
		"/ 区切りのドライブ名の元ファイル":  {`{"nodes":[{"source_file":"D:/secret-name/main.tf"}]}`, "source_file が 1 件（最初は nodes[0].source_file）"},
		"小文字のドライブ名の元ファイル":    {`{"nodes":[{"source_file":"d:\\secret-name\\main.tf"}]}`, "source_file が 1 件（最初は nodes[0].source_file）"},
		"UNC の元ファイル":         {`{"nodes":[{"source_file":"\\\\secret-name\\share\\main.tf"}]}`, "source_file が 1 件（最初は nodes[0].source_file）"},
		"別の場所に載せたホーム":        {`{"a":"/mnt/c/Users/secret-name/x"}`, "a が 1 件（最初は a）"},
		"代入の右辺のホーム":          {`{"a":"HOME=/home/secret-name/x"}`, "a が 1 件（最初は a）"},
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
			assert.Equal(t, tc.want+": "+errMachinePath.Error(), err.Error())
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

	// 公開の workflow は道具の出力をログへ出さず、この形の行だけを拾う。本文の全体で照らさないと、出力がログへ漏れる変更も、
	// 落ちた step が成功する変更も通る。
	t.Run("公開の workflow が、落ちた理由の行だけをログへ出して落ちる", func(t *testing.T) {
		t.Parallel()

		step := publishStep(t, readWorkflow(t), func(s workflowStep) bool { return strings.Contains(s.Run, "graphify-publish") })
		pattern := `([^/\\ ]+ が [0-9]+ 件（最初は [^/\\ ]+）)+: ` + errMachinePath.Error()
		assert.Equal(t, strings.Join([]string{
			"if ! make graphify-publish RUNNER_MODE=host > /tmp/graphify.log 2>&1; then",
			"  grep -axE '" + pattern + "' /tmp/graphify.log || true",
			`  echo "::error::make graphify-publish failed; the tool output is kept off the public log"`,
			"  exit 1",
			"fi",
			"",
		}, "\n"), step.Run)

		line := regexp.MustCompile("^(?:" + pattern + ")$")
		err := checkMachinePaths([]byte(`{"nodes":[{"l":"/home/secret-name/1","/home/secret-name/2":"x","m":"/home/secret-name/3"}]}`))
		require.ErrorIs(t, err, errMachinePath)
		assert.Regexp(t, line, err.Error())
		assert.NotRegexp(t, line, "/home/secret-name/x: "+errMachinePath.Error(), "パスを含む別の行")
		assert.NotRegexp(t, line, "secret-name: "+errMachinePath.Error(), "欄と件数と位置の形でない行")
		assert.NotRegexp(t, line, `C:\secret-name: `+errMachinePath.Error(), "パスを含む別の行")
		assert.NotRegexp(t, line, "x: "+errMachinePath.Error()+": secret-name", "後ろに続きがある行")
	})
}

func Test_checkUniqueKeys(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"別のオブジェクトの同じキー": `[{"a":1},{"a":{"a":2}}]`,
		"値だけ":    `"a"`,
		"空":      `{}`,
		"同じ値の並び": `["a","a"]`,
	} {
		t.Run(name+"は通す", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkUniqueKeys([]byte(body)))
		})
	}

	for name, body := range map[string]string{
		"直下の重なり":     `{"a":1,"a":2}`,
		"入れ子の重なり":    `{"nodes":[{"s":"/home/secret-name/x","t":[1],"s":"y"}]}`,
		"字面の違う同じキー":  `{"a":1,"\u0061":2}`,
		"値が入れ子でも重なり": `{"a":{"b":1},"a":[]}`,
	} {
		t.Run(name+"は、値を出さずに落とす", func(t *testing.T) {
			t.Parallel()

			err := checkUniqueKeys([]byte(body))
			require.ErrorIs(t, err, errDuplicateKey)
			assert.NotContains(t, err.Error(), "secret-name")
		})
	}

	for _, body := range []string{``, `{`, `{"a"`, `{"a":`, `[1`} {
		t.Run("途中で終わる "+body+" は落とす", func(t *testing.T) {
			t.Parallel()
			require.Error(t, checkUniqueKeys([]byte(body)))
		})
	}
}

func Test_uniqueKeys(t *testing.T) {
	t.Parallel()

	t.Run("次の値を1つだけ読み切る", func(t *testing.T) {
		t.Parallel()

		dec := json.NewDecoder(strings.NewReader(`{"a":[1]} 2`))
		require.NoError(t, uniqueKeys(dec))

		tok, err := dec.Token()
		require.NoError(t, err)
		assert.InDelta(t, 2.0, tok, 0)
	})
}

func Test_checkSourceFiles(t *testing.T) {
	t.Parallel()

	t.Run("空の欄を持つ node があっても、空でないものが在れば通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkSourceFiles([]byte(`{"nodes":[{"source_file":""},{"source_file":"main.tf"}]}`)))
	})

	for name, body := range map[string]string{
		"1つの node だけが欄を持たない": `{"nodes":[{"source_file":"main.tf"},{"id":"b","file":"/work/x/main.tf"}]}`,
		"欄が文字列でない":           `{"nodes":[{"source_file":["/work/x/main.tf"]}]}`,
		"欄が null":            `{"nodes":[{"source_file":null}]}`,
		"どの欄も空":              `{"nodes":[{"source_file":""}]}`,
		"大文字小文字だけが違うキーが欄を持つ": `{"nodes":[{"file":"/work/x"}],"Nodes":[{"source_file":"main.tf"}]}`,
		"node が無い":           `{"nodes":[]}`,
	} {
		t.Run(name+"なら、調べられないとして落とす", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkSourceFiles([]byte(body)), errNoSourceFile)
		})
	}

	t.Run("nodes がオブジェクトの配列でなければ落とす", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkSourceFiles([]byte(`{"nodes":["/work/x"]}`)), errBadGraph)
	})
}

func Test_hasHomePath(t *testing.T) {
	t.Parallel()

	for _, v := range []string{
		"/home/x/a", "/Volumes/Macintosh HD/Users/x/a", "/mnt/o'brien/home/x/a", "-I/home/x/a", "-v/home/x:/x", `a\n/home/x/a`,
		"\x1b[0m/home/x/a", "file:///home/x/a", "a,/home/x/a", "x>/home/x/a", "see modules/users/a", "modules/users/a /home/x/a",
		"https://example.com/users/x", `C:\Users\x`, "a/c:/users/x",
		"(/home/x/a)", "[/home/x/a]", "`/home/x/a`", "{/home/x/a}", "file(/home/x/a)", "[log](/Users/x/a)", "$(/home/x/bin/t)", "@/home/x/a", "#/home/x/a",
		"（/Users/x/a）", "例、/Users/x/a", "\u3000/Users/x/a", "\u00a0/Users/x/a", "手元の/Users/x/a", "modules/共通/users/a", "${path.module} /home/x/a", "a//home/x/a",
	} {
		t.Run("「"+v+"」は含む", func(t *testing.T) {
			t.Parallel()
			assert.True(t, hasHomePath(v))
		})
	}

	for _, v := range []string{
		"modules/users/main.tf", "modules/users/main.tf:12", "a/users/b/home/c", "${path.module}/users/a", "a-b/${var.x}-c/users/a", "../users/a", "modules/*/users/a", "home/x/a", "/homepage/a", "",
	} {
		t.Run("「"+v+"」は含まない", func(t *testing.T) {
			t.Parallel()
			assert.False(t, hasHomePath(v))
		})
	}
}

func Test_absolutePath(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]bool{
		"/a": true, `\\srv\share`: true, `\a`: true, "C:/a": true, `c:\a`: true, "a/b": false, "": false, "c:a": false, "ab:/c": false,
	} {
		t.Run("「"+path+"」を判じる", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, absolutePath(path))
		})
	}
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
