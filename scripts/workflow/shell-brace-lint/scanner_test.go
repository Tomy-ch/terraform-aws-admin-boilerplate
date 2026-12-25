package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// scannerAt は、text の i を語の頭として読む scanner を作ります。
func scannerAt(text string, k kind, i int) *scanner {
	return &scanner{text: text, k: k, i: i, stack: []frame{{}}, wordStart: true}
}

func Test_stepLists(t *testing.T) {
	t.Parallel()

	t.Run("workflow なら job ごとの列と、job か workflow の既定の shell を返す", func(t *testing.T) {
		t.Parallel()
		root := value(parse(t, "defaults:\n  run:\n    shell: sh\njobs:\n  a:\n    steps: []\n  b:\n    defaults:\n      run:\n        shell: pwsh\n    steps: []\n").Content[0])
		lists := stepLists(root, true)
		require.Len(t, lists, 2)
		assert.Equal(t, "sh", lists[0].shell)
		assert.Equal(t, "pwsh", lists[1].shell)
		assert.Equal(t, yaml.SequenceNode, lists[0].steps.Kind)
	})
	t.Run("workflow の jobs が対応表でなければ何も返さない", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, stepLists(value(parse(t, "jobs: []\n").Content[0]), true))
	})
	t.Run("action なら runs.steps を bash で返す", func(t *testing.T) {
		t.Parallel()
		lists := stepLists(value(parse(t, "runs:\n  steps: []\n").Content[0]), false)
		require.Len(t, lists, 1)
		assert.Equal(t, "bash", lists[0].shell)
		assert.NotNil(t, lists[0].steps)
	})
}

func Test_listSteps(t *testing.T) {
	t.Parallel()

	t.Run("run を持つ step だけを返す", func(t *testing.T) {
		t.Parallel()
		seq := value(parse(t, "- run: a\n- uses: x\n- run: b\n  shell: sh\n").Content[0])
		got, err := listSteps("t", stepList{seq, "bash"})
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, "bash", got[0].shell)
		assert.Equal(t, "sh", got[1].shell)
	})
	t.Run("列でなければ何も返さない", func(t *testing.T) {
		t.Parallel()
		got, err := listSteps("t", stepList{value(parse(t, "a: b\n").Content[0]), "bash"})
		require.NoError(t, err)
		assert.Nil(t, got)
	})
	t.Run("step の誤りで止まる", func(t *testing.T) {
		t.Parallel()
		_, err := listSteps("t", stepList{value(parse(t, "- run: [a]\n").Content[0]), "bash"})
		require.ErrorIs(t, err, errRunNotString)
	})
}

func Test_runStep(t *testing.T) {
	t.Parallel()

	item := func(body string) *yaml.Node {
		return parse(t, body).Content[0]
	}
	t.Run("run を持てば step を返し、shell が無ければ fallback を使う", func(t *testing.T) {
		t.Parallel()
		s, ok, err := runStep("t", item("run: echo\n"), "sh")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "echo", s.run.Value)
		assert.Equal(t, "sh", s.shell)
	})
	t.Run("step の shell を優先する", func(t *testing.T) {
		t.Parallel()
		s, ok, err := runStep("t", item("run: echo\nshell: pwsh\n"), "sh")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "pwsh", s.shell)
	})
	t.Run("run が無ければ偽", func(t *testing.T) {
		t.Parallel()
		_, ok, err := runStep("t", item("uses: x\n"), "sh")
		require.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("文字列でない run は誤り", func(t *testing.T) {
		t.Parallel()
		_, _, err := runStep("t", item("run: 1\n"), "sh")
		require.ErrorIs(t, err, errRunNotString)
	})
	t.Run("折り畳みの run は誤り", func(t *testing.T) {
		t.Parallel()
		_, _, err := runStep("t", item("run: >\n  a\n"), "sh")
		require.ErrorIs(t, err, errFoldedRun)
	})
}

func Test_scanner_step(t *testing.T) {
	t.Parallel()

	t.Run("シングルクォートの中は閉じる引用符のほかを読まない", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("$a（'", kindShell, 0)
		s.stack[0].single = true
		assert.True(t, s.step())
		assert.Empty(t, s.refs)
		assert.False(t, s.wordStart)
		s.i = len("$a（")
		assert.True(t, s.step())
		assert.False(t, s.stack[0].single)
	})
	t.Run("区切りの文字は二重引用の外でだけ語の頭にする", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("x;", kindShell, 1)
		s.wordStart = false
		s.step()
		assert.True(t, s.wordStart)
		s = scannerAt("x;", kindShell, 1)
		s.stack[0].double = true
		s.step()
		assert.False(t, s.wordStart)
	})
	t.Run("二重引用の外の ( はサブシェルを開く", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("(", kindShell, 0)
		s.step()
		assert.Equal(t, 1, s.stack[0].depth)
		assert.True(t, s.wordStart)
	})
	t.Run("二重引用の外の ' はシングルクォートを開く", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("'", kindShell, 0)
		s.step()
		assert.True(t, s.stack[0].single)
	})
	t.Run("行末の無いコメントで読み終える", func(t *testing.T) {
		t.Parallel()
		assert.False(t, scannerAt("# $a（", kindShell, 0).step())
	})
	t.Run("ふつうの文字は語の頭でなくする", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("x", kindShell, 0)
		assert.True(t, s.step())
		assert.False(t, s.wordStart)
	})
}

func Test_scanner_newline(t *testing.T) {
	t.Parallel()

	t.Run("make では行の継続でなければ引用の状態を捨てる", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("'\n", kindMake, 1)
		s.stack[0].single = true
		s.wordStart = false
		s.newline()
		assert.False(t, s.stack[0].single)
		assert.True(t, s.wordStart)
		assert.Equal(t, 1, s.line)
	})
	t.Run("make の行の継続では引用の状態を持ち越す", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("'\\\n", kindMake, 2)
		s.stack[0].single = true
		s.newline()
		assert.True(t, s.stack[0].single)
	})
	t.Run("シェルでは宣言したヒアドキュメントの本文を読み、違反を集める", func(t *testing.T) {
		t.Parallel()
		text := "x\n$a（\nE\nz"
		s := scannerAt(text, kindShell, 1)
		s.stack[0].pending = []heredoc{{delim: "E"}}
		s.newline()
		assert.Equal(t, []ref{{line: 1, name: "a"}}, s.refs)
		assert.Nil(t, s.stack[0].pending)
		assert.Equal(t, 3, s.line)
		assert.Equal(t, len("x\n$a（\nE\n")-1, s.i)
	})
	t.Run("引用の中の改行では本文を読まない", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("x\n$a（\nE\n", kindShell, 1)
		s.stack[0].pending = []heredoc{{delim: "E"}}
		s.stack[0].double = true
		s.newline()
		assert.Empty(t, s.refs)
		assert.Len(t, s.stack[0].pending, 1)
	})
}

func Test_scanner_backslash(t *testing.T) {
	t.Parallel()

	t.Run("次の1文字を外す", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("\\$a", kindShell, 0)
		s.backslash()
		assert.Equal(t, 1, s.i)
		assert.False(t, s.wordStart)
	})
	t.Run("行の継続は行を進め、語の頭を持ち越す", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("\\\nx", kindShell, 0)
		s.backslash()
		assert.Equal(t, 1, s.i)
		assert.Equal(t, 1, s.line)
		assert.True(t, s.wordStart)
	})
}

func Test_scanner_comment(t *testing.T) {
	t.Parallel()

	t.Run("語の頭ならコメントとして改行の手前まで読み飛ばす", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("# x\ny", kindShell, 0)
		assert.True(t, s.comment(&s.stack[0]))
		assert.Equal(t, 2, s.i)
	})
	t.Run("語の途中ならコメントではない", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("a#x\n", kindShell, 1)
		s.wordStart = false
		assert.True(t, s.comment(&s.stack[0]))
		assert.Equal(t, 1, s.i)
	})
	t.Run("二重引用の中ならコメントではない", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("#x\n", kindShell, 0)
		s.stack[0].double = true
		assert.True(t, s.comment(&s.stack[0]))
		assert.Zero(t, s.i)
		assert.False(t, s.wordStart)
	})
	t.Run("行末が無ければ偽", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("# x", kindShell, 0)
		assert.False(t, s.comment(&s.stack[0]))
	})
}

func Test_scanner_closeParen(t *testing.T) {
	t.Parallel()

	t.Run("開いたサブシェルを先に閉じる", func(t *testing.T) {
		t.Parallel()
		s := scannerAt(")", kindShell, 0)
		s.stack = append(s.stack, frame{depth: 1})
		s.closeParen(&s.stack[1])
		assert.Len(t, s.stack, 2)
		assert.Zero(t, s.stack[1].depth)
	})
	t.Run("サブシェルが無ければ $( のフレームを閉じる", func(t *testing.T) {
		t.Parallel()
		s := scannerAt(")", kindShell, 0)
		s.stack = append(s.stack, frame{})
		s.closeParen(&s.stack[1])
		assert.Len(t, s.stack, 1)
		assert.Zero(t, s.i)
	})
	t.Run("算術は )) を一組で閉じる", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("))", kindShell, 0)
		s.stack = append(s.stack, frame{arith: true})
		s.closeParen(&s.stack[1])
		assert.Len(t, s.stack, 1)
		assert.Equal(t, 1, s.i)
	})
	t.Run("一番外のフレームは閉じない", func(t *testing.T) {
		t.Parallel()
		s := scannerAt(")", kindShell, 0)
		s.closeParen(&s.stack[0])
		assert.Len(t, s.stack, 1)
	})
	t.Run("二重引用の中では何もしない", func(t *testing.T) {
		t.Parallel()
		s := scannerAt(")", kindShell, 0)
		s.stack = append(s.stack, frame{double: true})
		s.closeParen(&s.stack[1])
		assert.Len(t, s.stack, 2)
		assert.False(t, s.wordStart)
	})
}

func Test_scanner_redirect(t *testing.T) {
	t.Parallel()

	t.Run("here-string を読み飛ばす", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("<<< x", kindShell, 0)
		s.redirect(&s.stack[0])
		assert.Equal(t, 2, s.i)
		assert.Empty(t, s.stack[0].pending)
	})
	t.Run("ヒアドキュメントの宣言を積み、区切り語の後へ進む", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("<<EOF\n", kindShell, 0)
		s.redirect(&s.stack[0])
		assert.Equal(t, []heredoc{{delim: "EOF"}}, s.stack[0].pending)
		assert.Equal(t, 4, s.i)
	})
	t.Run("区切り語が無ければ積まずに << の後へ進む", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("<< ;", kindShell, 0)
		s.redirect(&s.stack[0])
		assert.Empty(t, s.stack[0].pending)
		assert.Equal(t, 1, s.i)
	})
	t.Run("make と算術と二重引用ではヒアドキュメントと読まない", func(t *testing.T) {
		t.Parallel()
		m := scannerAt("<<E\n", kindMake, 0)
		m.redirect(&m.stack[0])
		a := scannerAt("<<E\n", kindShell, 0)
		a.stack[0].arith = true
		a.redirect(&a.stack[0])
		d := scannerAt("<<E\n", kindShell, 0)
		d.stack[0].double = true
		d.redirect(&d.stack[0])
		for _, s := range []*scanner{m, a, d} {
			assert.Empty(t, s.stack[0].pending)
			assert.Zero(t, s.i)
		}
	})
}

func Test_scanner_dollar(t *testing.T) {
	t.Parallel()

	t.Run("直後が ASCII の外の参照を集める", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("$ab（", kindShell, 0)
		s.dollar()
		assert.Equal(t, []ref{{line: 0, name: "ab"}}, s.refs)
		assert.Equal(t, 2, s.i)
		assert.False(t, s.wordStart)
	})
	t.Run("直後が ASCII の参照は集めない", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("$ab-", kindShell, 0)
		s.dollar()
		assert.Empty(t, s.refs)
		assert.Equal(t, 2, s.i)
	})
	t.Run("$( はフレームを積む", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("$(x)", kindShell, 0)
		s.dollar()
		assert.Len(t, s.stack, 2)
		assert.True(t, s.wordStart)
	})
	t.Run("make の $ 1つは make の参照として読み飛ばす", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("$a（", kindMake, 0)
		s.dollar()
		assert.Empty(t, s.refs)
		assert.Equal(t, 1, s.i)
	})
	t.Run("make の $$ はシェルの $ と読む", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("$$a（", kindMake, 0)
		s.dollar()
		assert.Equal(t, []ref{{line: 0, name: "a"}}, s.refs)
	})
	t.Run("名前で始まらなければ特殊な $ として読む", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("$$x", kindShell, 0)
		s.dollar()
		assert.Empty(t, s.refs)
		assert.Equal(t, 1, s.i)
	})
}

func Test_scanner_shellDollar(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text   string
		k      kind
		start  int
		ok     bool
		wantAt int
	}{
		"シェルの $ はその直後":             {"$a", kindShell, 1, true, 0},
		"make の $$ は2つ目の直後":        {"$$a", kindMake, 2, true, 0},
		"make の $ 1つは次の1文字まで読み飛ばす": {"$(X)", kindMake, 0, false, 1},
		"make の行末の $ は読み飛ばさない":     {"$\n", kindMake, 0, false, 0},
		"make の末尾の $ は読み飛ばさない":     {"$", kindMake, 0, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := scannerAt(c.text, c.k, 0)
			start, ok := s.shellDollar()
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.start, start)
			assert.Equal(t, c.wantAt, s.i)
		})
	}
}

func Test_scanner_openSubst(t *testing.T) {
	t.Parallel()

	t.Run("$( は算術でないフレームを積み ( に進む", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("$(x)", kindShell, 0)
		s.wordStart = false
		s.openSubst(1)
		assert.Equal(t, []frame{{}, {}}, s.stack)
		assert.Equal(t, 1, s.i)
		assert.True(t, s.wordStart)
	})
	t.Run("$(( は算術のフレームを積み2つ目の ( に進む", func(t *testing.T) {
		t.Parallel()
		s := scannerAt("$((1))", kindShell, 0)
		s.openSubst(1)
		assert.Equal(t, []frame{{}, {arith: true}}, s.stack)
		assert.Equal(t, 2, s.i)
	})
}

func Test_scanner_skipSpecial(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text  string
		k     kind
		start int
		want  int
	}{
		"シェルの $$ は2つ目の $ まで":     {"$$", kindShell, 1, 1},
		"make の $$$$ は4つ目の $ まで": {"$$$$", kindMake, 2, 3},
		"make の $$$ は3つ目の $ まで":  {"$$$", kindMake, 2, 2},
		"$ の後が名前でも $ でもなければ進まない": {"$-", kindShell, 1, 0},
		"末尾の $ は進まない":            {"$", kindShell, 1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := scannerAt(c.text, c.k, 0)
			s.skipSpecial(c.start)
			assert.Equal(t, c.want, s.i)
		})
	}
}

func Test_nonASCIIAt(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		at   int
		want bool
	}{
		"全角の文字は真":  {"a（", 1, true},
		"ASCII は偽": {"a-", 1, false},
		"末尾は偽":     {"a", 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, nonASCIIAt(c.text, c.at))
		})
	}
}

func Test_heredocWord(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text   string
		word   string
		quoted bool
		end    int
		ok     bool
	}{
		"引用の無い語は区切りの文字で止まる": {"EOF;x", "EOF", false, 3, true},
		"引用を外し、引用を含んだと返す":   {"'E'O\"F\" x", "EOF", true, 7, true},
		"\\ で外した文字も引用として扱う": {"\\EOF\n", "EOF", true, 4, true},
		"閉じない引用符は偽":         {"'EOF", "", true, 0, false},
		"区切りの文字で始まれば空の語":    {" EOF", "", false, 0, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			word, quoted, end, ok := heredocWord(c.text, 0)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.word, word)
			assert.Equal(t, c.quoted, quoted)
			assert.Equal(t, c.end, end)
		})
	}
}

func Test_heredocBody(t *testing.T) {
	t.Parallel()

	t.Run("区切り語の行の後の位置と行を返し、本文の違反を集める", func(t *testing.T) {
		t.Parallel()
		text := "$a（\nE\nrest"
		i, line, refs := heredocBody(text, 0, 5, heredoc{delim: "E"})
		assert.Equal(t, len("$a（\nE\n"), i)
		assert.Equal(t, 7, line)
		assert.Equal(t, []ref{{line: 5, name: "a"}}, refs)
	})
	t.Run("引用符のある区切り語の本文は見ない", func(t *testing.T) {
		t.Parallel()
		_, _, refs := heredocBody("$a（\nE\n", 0, 0, heredoc{delim: "E", quoted: true})
		assert.Empty(t, refs)
	})
	t.Run("<<- は区切り語の行の先頭のタブを外して比べる", func(t *testing.T) {
		t.Parallel()
		_, line, _ := heredocBody("x\n\t\tE\n", 0, 0, heredoc{delim: "E", stripTabs: true})
		assert.Equal(t, 2, line)
	})
	t.Run("区切り語の行が無ければ末尾まで読む", func(t *testing.T) {
		t.Parallel()
		i, line, _ := heredocBody("x\ny", 0, 0, heredoc{delim: "E"})
		assert.Equal(t, 4, i)
		assert.Equal(t, 2, line)
	})
}

func Test_literalRefAt(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		body string
		name string
		last int
	}{
		"直後が ASCII の外の参照は名前を返す": {"$ab（", "ab", 2},
		"直後が ASCII の参照は空":       {"$ab-", "", 2},
		"$$ は2つ目の $ まで読む":       {"$$a（", "", 1},
		"名前で始まらなければ進まない":        {"$-", "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, last := literalRefAt(c.body, 0)
			assert.Equal(t, c.name, got)
			assert.Equal(t, c.last, last)
		})
	}
}
