package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runScriptLine は、runner.mk の RUN_SCRIPT_HOST が展開する形の行です（自分の一時ディレクトリへビルドして起動する）。
const runScriptLine = `sh -c 'set -eu; export GOWORK=off; mkdir -p tmp/bin; d=$(mktemp -d "$PWD/tmp/bin/.run.tf-policy.tmp.XXXXXX"); ` +
	`(go -C scripts build -o "$d/tf-policy" ./g/tf-policy) || { rc=$?; rmdir "$d" || true; exit $rc; }; ` +
	`if id=$( (go tool buildid "$d/tf-policy")) && id=$(printf "%s" "$id" | sed "s|/|_|g") && [ -n "$id" ]; then t="$PWD/tmp/bin/.run.tf-policy.$id"; ` +
	`if mkdir "$t" 2>/dev/null; then if mv -f "$d/tf-policy" "$t/tf-policy"; then rmdir "$d" || true; d="$t"; fi; ` +
	`elif touch -c "$t" 2>/dev/null || true; [ -x "$t/tf-policy" ]; then rm -rf "$d" || true; d="$t"; fi; fi; ` +
	`find "$PWD/tmp/bin" -maxdepth 1 -type d -name ".run.tf-policy.*" ! -path "$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; ` +
	`exec "$d/tf-policy" plan -base "." -out "$x"'`

// buildScriptLine は、runner.mk の BUILD_SCRIPT_HOST が展開する形の行です（一時ディレクトリへビルドして tmp/bin へ置き換える）。
const buildScriptLine = `sh -c 'set -eu; export GOWORK=off; mkdir -p tmp/bin; d=$(mktemp -d "$PWD/tmp/bin/.build.XXXXXX"); ` +
	`(go -C scripts build -o "$d/provider-schema" ./g/provider-schema) || { rc=$?; rmdir "$d" || true; exit $rc; }; ` +
	`mv -f "$d/provider-schema" "$PWD/tmp/bin/provider-schema"; rmdir "$d"'`

func Test_newNeeds(t *testing.T) {
	t.Parallel()
	n := newNeeds()
	assert.NotNil(t, n.Names)
	assert.NotNil(t, n.Built)
	assert.NotNil(t, n.staged)
}

func Test_collectLine(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		require.NoError(t, collectLine(runScriptLine, n))
		assert.Equal(t, map[string]bool{"sh": true, "mkdir": true, "find": true, "mktemp": true, "go": true, "rmdir": true, "rm": true, "sed": true, "mv": true, "touch": true}, n.Names)
		assert.Empty(t, n.Built, "自分の一時ディレクトリの binary を起動する形は tmp/bin へ置かない")
		require.Len(t, n.Tools, 1)
		assert.Equal(t, "tf-policy", n.Tools[0].Tool)
		assert.Equal(t, []string{"plan", "-base", ".", "-out", ""}, n.Tools[0].Args, "字面で決まらない引数は空")
	})

	t.Run("token の代入を前に置いた GitHub 用の前置きの起動を読む", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		line := `sh -c 'set -eu; d=$(mktemp -d "$PWD/tmp/bin/.run.x.tmp.XXXXXX"); ` +
			`(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$d/x" ./g/x) || exit 1; ` +
			`trap '"'"'curl -s x || true'"'"' EXIT; ` +
			`GH_TOKEN="${GH_TOKEN:-$(gh auth token 2>/dev/null || true)}" exec "$d/x" "$@"' x run -a`
		require.NoError(t, collectLine(line, n))
		require.Len(t, n.Tools, 1)
		assert.Equal(t, "x", n.Tools[0].Tool)
		assert.Equal(t, []string{"run", "-a"}, n.Tools[0].Args, "\"$@\" を外側の引数に束ねる")
		assert.True(t, n.Names["gh"], "代入の中のコマンド置換の起動")
		assert.True(t, n.Names["curl"], "連結の引用で書いた trap の本文の起動")
	})

	t.Run("ビルドだけの前置きは tmp/bin へ置いた道具に数える", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		require.NoError(t, collectLine(buildScriptLine, n))
		assert.Equal(t, map[string]bool{"provider-schema": true}, n.Built)
		assert.Empty(t, n.Tools)
	})

	t.Run("ビルドしていない一時ディレクトリの binary の起動は読めない", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, collectLine(`exec "$d/tf-policy" plan`, newNeeds()), errCollect)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		cases := map[string]string{
			"shell として読めない":    "sh -c 'x",
			"名前が字面で決まらない":      `"$tool" --version`,
			"eval は読めない":       "eval make x",
			"sh -c の本文が決まらない":  `sh -c "$body"`,
			"tmp/bin の外のパス":    "./bin/x run",
			"サブコマンドが決まらない":     `./tmp/bin/t "$sub"`,
			"env の読めない option": "env -u X terraform",
			"env の変数の語":        `env "$tool"`,
			"env のほかのコマンド置換":   "env $(printf typos)",
		}
		for name, line := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, collectLine(line, newNeeds()), errCollect)
			})
		}
	})
	t.Run("ビルドと置き換えの組", func(t *testing.T) {
		t.Parallel()

		t.Run("ビルドだけで置き換えなければ、ビルドしたものに数えない", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			require.NoError(t, collectLine(`go -C scripts build -o "$d/x" ./g/x`, n))
			assert.Empty(t, n.Built)
		})

		t.Run("ビルドの無い置き換えは、ビルドしたものに数えない", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			require.NoError(t, collectLine(`mv -f "$d/x" "$PWD/tmp/bin/x"`, n))
			assert.Empty(t, n.Built)
		})

		t.Run("別の道具の置き換えは、ビルドしたものに数えない", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			require.NoError(t, collectLine(`go -C scripts build -o "$d/x" ./g/x; mv -f "$d/y" "$PWD/tmp/bin/y"`, n))
			assert.Empty(t, n.Built)
		})

		t.Run("同じ道具でも、置き換える元がビルドの出力と違えば数えない", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			require.NoError(t, collectLine(`go -C scripts build -o "$d/x" ./g/x; mv -f "$d/y" "$PWD/tmp/bin/x"`, n))
			assert.Empty(t, n.Built)
		})

		t.Run("recipe の別の行のビルドとは組にしない", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			require.NoError(t, collectLine(`go -C scripts build -o "$d/x" ./g/x`, n))
			require.NoError(t, collectLine(`mv -f "$d/x" "$PWD/tmp/bin/x"`, n))
			assert.Empty(t, n.Built)
		})

		t.Run("sh -c の本文の外のビルドとは組にしない", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			require.NoError(t, collectLine(`go -C scripts build -o "$d/x" ./g/x; sh -c 'mv -f "$d/x" "$PWD/tmp/bin/x"'`, n))
			assert.Empty(t, n.Built)
		})

		t.Run("sh -c の本文の中で組になれば、外でもビルドしたものに数える", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			require.NoError(t, collectLine(`sh -c 'go -C scripts build -o "$d/x" ./g/x; mv -f "$d/x" "$PWD/tmp/bin/x"'; true`, n))
			assert.Equal(t, map[string]bool{"x": true}, n.Built)
			assert.Empty(t, n.staged, "本文のビルドを外へ持ち出さない")
		})

		t.Run("同じ出力へ別の道具をビルドし直したら、前の組だけを外す", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			calls, err := parseCalls(`go -C scripts build -o "$d/z" ./g/z; go -C scripts build -o "$d/t" ./g/x; go -C scripts build -o "$d/t" ./g/y`)
			require.NoError(t, err)
			require.NoError(t, collectCalls(calls, nil, n))
			assert.Equal(t, map[string]string{"z": `"$d/z"`, "y": `"$d/t"`}, n.staged)
		})

		t.Run("ビルドの後の置き換えで数える", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			require.NoError(t, collectLine(`go -C scripts build -o "$d/x" ./g/x; mv -f "$d/x" "$PWD/tmp/bin/x"`, n))
			assert.Equal(t, map[string]bool{"x": true}, n.Built)
		})
	})
}

func Test_collectCalls(t *testing.T) {
	t.Parallel()
	calls, err := parseCalls(`exec "$0" "$@"`)
	require.NoError(t, err)
	n := newNeeds()
	pos := &positional{zero: "./tmp/bin/secret-scan", args: []string{"gitleaks-range", "-from", ""}, lit: []bool{true, true, false}, pathBin: true}
	require.NoError(t, collectCalls(calls, pos, n))
	require.Len(t, n.Tools, 1)
	assert.Equal(t, toolRun{Tool: "secret-scan", Args: []string{"gitleaks-range", "-from", ""}, PathBin: true, Built: map[string]bool{}}, n.Tools[0],
		"$0 と \"$@\" を外側の引数に束ね、PATH を引き継ぐ")
}

func Test_pathHasBin(t *testing.T) {
	t.Parallel()
	call := func(src string) shCall {
		cs, err := parseCalls(src)
		require.NoError(t, err)
		return cs[0]
	}
	assert.True(t, pathHasBin(call(`PATH="/r/tmp/bin:$PATH" x`)))
	assert.True(t, pathHasBin(call(`PATH=/r/tmp/bin x`)))
	assert.False(t, pathHasBin(call(`PATH="$PATH:/r/tmp/bin" x`)), "先頭でなければ探す順で負ける")
	assert.False(t, pathHasBin(call(`PATH="$d" x`)), "先頭が字面で決まらない")
	assert.False(t, pathHasBin(call(`x`)))
}

func Test_collectCall(t *testing.T) {
	t.Parallel()
	collect := func(t *testing.T, src string) *needs {
		t.Helper()
		n := newNeeds()
		require.NoError(t, collectLine(src, n))
		return n
	}

	t.Run("組み込みは数えない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, collect(t, "set -eu; export A=1; cd x; test -f y; trap 'rm -f z' EXIT").Names["set"])
		assert.True(t, collect(t, "trap 'rm -f z' EXIT; true").Names["rm"], "trap の本文は後で実行される")
		require.ErrorIs(t, collectLine(`trap "$cleanup" EXIT`, newNeeds()), errCollect, "trap の本文が字面で決まらない")
	})

	t.Run("exec の後ろを起動として読む", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[string]bool{"opa": true}, collect(t, "exec opa test").Names)
	})

	t.Run("env の代入と字面で決まらない option の後ろを読む", func(t *testing.T) {
		t.Parallel()
		n := collect(t, `env $(env | sed -n 's/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p') -i A=1 B="$c" GOWORK=off go -C scripts test ./...`)
		assert.True(t, n.Names["go"])
		assert.True(t, n.Names["env"])
		assert.True(t, n.Names["sed"], "置換の中の起動")
		assert.True(t, n.GoTest)
	})

	t.Run("command の後ろを起動として読み、command -v は問い合わせ", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[string]bool{"typos": true}, collect(t, "command typos").Names)
		assert.Equal(t, map[string]bool{"typos": true}, collect(t, "command -- typos").Names, "-- の後ろも起動する")
		assert.Empty(t, collect(t, "command -v typos").Names)
		assert.Empty(t, collect(t, "command -p -v typos").Names, "-p の後ろの -v も問い合わせ")
	})

	t.Run("env だけでもよい", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[string]bool{"env": true}, collect(t, "env").Names)
	})

	t.Run("go test を印す", func(t *testing.T) {
		t.Parallel()
		assert.True(t, collect(t, "go -C scripts test ./...").GoTest)
		assert.False(t, collect(t, "go -C scripts vet ./...").GoTest)
	})
}

func Test_goBuild(t *testing.T) {
	t.Parallel()
	call := func(src string) shCall {
		cs, err := parseCalls(src)
		require.NoError(t, err)
		return cs[0]
	}
	for name, src := range map[string]string{
		"build でない": `go -C scripts test ./x`,
		"tmp/bin へ直に書く形は一時ディレクトリへのビルドでない": `go -C scripts build -o "$PWD/tmp/bin/x" ./g/x`,
		"字面で決まる出力":      `go -C scripts build -o out/x ./g/x`,
		"道具が ./ で始まらない": `go -C scripts build -o "$d/x" x`,
		"go でない":        `gox -C scripts build -o "$d/x" ./g/x`,
		"区分の無い置き場":      `go -C scripts build -o "$d/x" ./x`,
		"3段の置き場":        `go -C scripts build -o "$d/x" ./g/h/x`,
	} {
		t.Run("読まない: "+name, func(t *testing.T) {
			t.Parallel()
			_, _, ok := goBuild(call(src))
			assert.False(t, ok)
		})
	}

	t.Run("読まない: 出力の原文が無い", func(t *testing.T) {
		t.Parallel()
		c := call(`go -C scripts build -o "$d/x" ./g/x`)
		c.Raw = nil
		_, _, ok := goBuild(c)
		assert.False(t, ok)
	})

	t.Run("読まない: 出力の原文だけが空", func(t *testing.T) {
		t.Parallel()
		c := call(`go -C scripts build -o "$d/x" ./g/x`)
		c.Raw[5] = ""
		_, _, ok := goBuild(c)
		assert.False(t, ok)
	})

	t.Run("道具の名前と出力の原文を返す", func(t *testing.T) {
		t.Parallel()
		tool, out, ok := goBuild(call(`go -C scripts build -o "$d/x" ./g/x`))
		require.True(t, ok)
		assert.Equal(t, "x", tool)
		assert.Equal(t, `"$d/x"`, out)
	})
}

func Test_installBin(t *testing.T) {
	t.Parallel()
	call := func(src string) shCall {
		cs, err := parseCalls(src)
		require.NoError(t, err)
		return cs[0]
	}
	for name, src := range map[string]string{
		"mv でない": `cp -f "$d/x" "$PWD/tmp/bin/x"`,
		"-f が無い": `mv "$d/x" "$PWD/tmp/bin/x"`,
		"置き換える元が字面で決まる":   `mv -f out/x "$PWD/tmp/bin/x"`,
		"先が字面で決まらない":      `mv -f "$d/x" "$PWD/tmp/bin/$t"`,
		"先が tmp/bin の外":   `mv -f "$d/x" "$PWD/out/x"`,
		"先が tmp/bin の下の下": `mv -f "$d/x" "$PWD/tmp/bin/a/x"`,
		"語が多い":            `mv -f "$d/x" "$d/y" "$PWD/tmp/bin/x"`,
	} {
		t.Run("読まない: "+name, func(t *testing.T) {
			t.Parallel()
			_, _, ok := installBin(call(src))
			assert.False(t, ok)
		})
	}

	t.Run("読まない: 置き換える元の原文が無い", func(t *testing.T) {
		t.Parallel()
		c := call(`mv -f "$d/x" "$PWD/tmp/bin/x"`)
		c.Raw = nil
		_, _, ok := installBin(c)
		assert.False(t, ok)
	})

	t.Run("読まない: 置き換える元の原文だけが空", func(t *testing.T) {
		t.Parallel()
		c := call(`mv -f "$d/x" "$PWD/tmp/bin/x"`)
		c.Raw[2] = ""
		_, _, ok := installBin(c)
		assert.False(t, ok)
	})

	t.Run("一時の出力から tmp/bin/<道具> への置き換えを読む", func(t *testing.T) {
		t.Parallel()
		tool, src, ok := installBin(call(`mv -f "$d/x" "$PWD/tmp/bin/x"`))
		require.True(t, ok)
		assert.Equal(t, "x", tool)
		assert.Equal(t, `"$d/x"`, src)
	})
}

func Test_collectShC(t *testing.T) {
	t.Parallel()
	n := newNeeds()
	require.NoError(t, collectLine(`sh -c 'exec ./tmp/bin/node-tools "$@"' node-tools exec -dir /a commitlint`, n))
	require.Len(t, n.Tools, 1)
	assert.Equal(t, []string{"exec", "-dir", "/a", "commitlint"}, n.Tools[0].Args)
	assert.True(t, n.Names["sh"])
	require.ErrorIs(t, collectLine("sh x.sh", newNeeds()), errCollect, "-c でない sh は読めない")
}

func Test_collectPathRun(t *testing.T) {
	t.Parallel()
	n := newNeeds()
	n.Built["provider-schema"] = true
	require.NoError(t, collectLine(`PATH="/r/tmp/bin:$PATH" "$PWD/tmp/bin/tf-policy" plan`, n))
	require.Len(t, n.Tools, 1)
	assert.True(t, n.Tools[0].PathBin)
	assert.Equal(t, map[string]bool{"provider-schema": true}, n.Tools[0].Built, "この起動より前にビルドしたもの")
	n.Built["later"] = true
	assert.False(t, n.Tools[0].Built["later"], "後のビルドは、この起動の供給にならない")
}

func Test_builtRunTool(t *testing.T) {
	t.Parallel()
	call := func(src string) shCall {
		cs, err := parseCalls(src)
		require.NoError(t, err)
		return cs[0]
	}
	staged := func() *needs {
		n := newNeeds()
		n.staged["x"] = `"$d/x"`
		return n
	}

	t.Run("読まない: ビルドしていない", func(t *testing.T) {
		t.Parallel()
		_, ok := builtRunTool(call(`"$d/x" run`), newNeeds())
		assert.False(t, ok)
	})

	t.Run("読まない: 出力の原文と違う", func(t *testing.T) {
		t.Parallel()
		_, ok := builtRunTool(call(`"$d/y" run`), staged())
		assert.False(t, ok)
	})

	t.Run("読まない: 原文が出力と同じでも字面で決まる名前", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		n.staged["x"] = "x"
		_, ok := builtRunTool(call(`x run`), n)
		assert.False(t, ok)
	})

	t.Run("読まない: 原文が無い", func(t *testing.T) {
		t.Parallel()
		c := call(`"$d/x" run`)
		c.Raw = nil
		_, ok := builtRunTool(c, staged())
		assert.False(t, ok)
	})

	t.Run("読まない: 起動の名前の原文だけが空", func(t *testing.T) {
		t.Parallel()
		c := call(`"$d/x" run`)
		c.Raw[0] = ""
		n := newNeeds()
		n.staged["x"] = ""
		_, ok := builtRunTool(c, n)
		assert.False(t, ok)
	})

	t.Run("同じ shell でビルドした出力の起動を、その道具の起動として読む", func(t *testing.T) {
		t.Parallel()
		got, ok := builtRunTool(call(`"$d/x" run`), staged())
		require.True(t, ok)
		assert.Equal(t, "x", got)
	})
}

func Test_collectToolRun(t *testing.T) {
	t.Parallel()

	t.Run("サブコマンドが字面で決まらなければ読めない", func(t *testing.T) {
		t.Parallel()
		cs, err := parseCalls(`"$d/x" "$sub"`)
		require.NoError(t, err)
		require.ErrorIs(t, collectToolRun(cs[0], newNeeds(), false, "x"), errCollect)
	})

	t.Run("道具の名前と引数を足し、その時点のビルドを写す", func(t *testing.T) {
		t.Parallel()
		cs, err := parseCalls(`"$d/x" run -a "$v"`)
		require.NoError(t, err)
		n := newNeeds()
		n.Built["p"] = true
		require.NoError(t, collectToolRun(cs[0], n, true, "x"))
		require.Len(t, n.Tools, 1)
		assert.Equal(t, toolRun{Tool: "x", Args: []string{"run", "-a", ""}, PathBin: true, Built: map[string]bool{"p": true}}, n.Tools[0])
	})
}

func Test_positional_bind(t *testing.T) {
	t.Parallel()
	cs, err := parseCalls(`x "$0" "$1" "$2" "$@" y`)
	require.NoError(t, err)
	var nilPos *positional
	assert.Equal(t, cs[0], nilPos.bind(cs[0]), "外側が無ければそのまま")
	got := (&positional{zero: "z", args: []string{"a"}, lit: []bool{true}}).bind(cs[0])
	assert.Equal(t, []string{"x", "z", "a", "", "a", "y"}, got.Words, "足りない位置引数は空")
	assert.Equal(t, cs[0].Raw[0], got.Raw[0], "置き換えない語は原文を保つ")
	assert.Empty(t, got.Raw[1], "外側の引数に置き換えた語の原文は空")
}

func Test_shCall_add(t *testing.T) {
	t.Parallel()
	var c shCall
	c.add("a", true, "", "'a'")
	c.add("", false, "@", "")
	assert.Equal(t, []string{"a", ""}, c.Words)
	assert.Equal(t, []string{"'a'", ""}, c.Raw)
	assert.Equal(t, []bool{true, false}, c.Literal)
	assert.Equal(t, []string{"a", ""}, c.Prefix)
	assert.Equal(t, []string{"", "@"}, c.Params)
}

func Test_collectTrap(t *testing.T) {
	t.Parallel()

	t.Run("字面で決まる本文を起動として読む", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		require.NoError(t, collectTrap(call0(t, "trap 'rm -f z' EXIT"), n))
		assert.Equal(t, map[string]bool{"rm": true}, n.Names)
	})

	for name, src := range map[string]string{"本文の無い形": "trap", "- の形": "trap - EXIT", "option の形": "trap -p"} {
		t.Run(name+"は読まない", func(t *testing.T) {
			t.Parallel()
			n := newNeeds()
			require.NoError(t, collectTrap(call0(t, src), n))
			assert.Empty(t, n.Names)
		})
	}

	t.Run("本文が字面で決まらなければ誤り", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, collectTrap(call0(t, `trap "$cleanup" EXIT`), newNeeds()), errCollect)
	})

	t.Run("本文を読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, collectTrap(call0(t, `trap 'if' EXIT`), newNeeds()), errCollect)
	})
}

func Test_stageBuild(t *testing.T) {
	t.Parallel()

	t.Run("一時の出力へのビルドと、その出力の置き換えを組にする", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		stageBuild(call0(t, `go -C scripts build -o "$d/x" ./g/x`), n)
		assert.Equal(t, map[string]string{"x": `"$d/x"`}, n.staged)
		stageBuild(call0(t, `mv -f "$d/x" tmp/bin/x`), n)
		assert.Equal(t, map[string]bool{"x": true}, n.Built)
	})

	t.Run("同じ出力へ別の道具をビルドし直せば、前の道具の組を外す", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		stageBuild(call0(t, `go -C scripts build -o "$d/out" ./g/x`), n)
		stageBuild(call0(t, `go -C scripts build -o "$d/out" ./g/y`), n)
		assert.Equal(t, map[string]string{"y": `"$d/out"`}, n.staged)
		stageBuild(call0(t, `mv -f "$d/out" tmp/bin/x`), n)
		assert.Empty(t, n.Built, "x の出力ではない")
	})

	t.Run("ビルドの出力と違う元の置き換えは組にしない", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		stageBuild(call0(t, `go -C scripts build -o "$d/x" ./g/x`), n)
		stageBuild(call0(t, `mv -f "$e/x" tmp/bin/x`), n)
		assert.Empty(t, n.Built)
	})

	t.Run("ほかの起動は何も変えない", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		stageBuild(call0(t, "opa test"), n)
		assert.Empty(t, n.staged)
		assert.Empty(t, n.Built)
	})
}
