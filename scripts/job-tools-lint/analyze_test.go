package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fixtureMakefile は、ci.mk と同じ形（target ごとの変数と foreach/call の追加の段）、子の make、検査の組の入口を持ちます。
const fixtureMakefile = `define STAGE_OPA
@opa version
endef
apply: AFTER = STAGE_OPA
apply:
	@terraform plan
	$(foreach m,$(AFTER),$(call $(m)))
parent:
	@mkdir -p out
	@$(MAKE) --no-print-directory child V=$(V)
child:
	@tflint --version $(V)
iac-scan:
	@sh -c 'exec ./tmp/bin/check-set "$$@"' check-set run -set $@ -make "$(MAKE)"
check-set-passed/%:
	@$(MAKE) --no-print-directory $*
checkov kics semgrep:
	@docker compose run $@
trivy-config:
	@trivy config .
compound:
	@$(MAKE) --no-print-directory child && typos
prefixed:
	@MODE=full $(MAKE) --no-print-directory modal
modal:
	@$(if $(filter full,$(MODE)),typos,true) --version
badchild:
	@$(MAKE) child PATH:=/x
cleared:
	@env -i $(MAKE) child
unset:
	@env $$(env | sed -n 's/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p') $(MAKE) child
appended:
	@MODE+=full $(MAKE) --no-print-directory modal
reservedprefix:
	@env PATH=/x $(MAKE) child
loop:
	@$(MAKE) loop
echo-make:
	@echo $(MAKE)
query:
	@echo $(shell date)
`

func fixtureAnalyzer(t *testing.T) *analyzer {
	t.Helper()
	return newAnalyzer(testExpander(t, writeMakefile(t, fixtureMakefile)))
}

func Test_newAnalyzer(t *testing.T) {
	t.Parallel()
	e := &expander{}
	a := newAnalyzer(e)
	assert.Same(t, e, a.exp)
	assert.NotNil(t, a.memo)
}

func Test_invKey(t *testing.T) {
	t.Parallel()
	a := invKey(makeInvocation{Args: []string{"x"}, Env: map[string]string{"B": "2", "A": "1"}})
	b := invKey(makeInvocation{Args: []string{"x"}, Env: map[string]string{"A": "1", "B": "2"}})
	assert.Equal(t, a, b, "env の順に依らない")
	assert.NotEqual(t, a, invKey(makeInvocation{Args: []string{"x", "y"}, Env: map[string]string{"A": "1", "B": "2"}}))
}

func Test_analyzer_needsOf(t *testing.T) {
	t.Parallel()
	n, err := fixtureAnalyzer(t).needsOf(context.Background(), makeInvocation{Args: []string{"apply"}})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"terraform": true, "opa": true}, n.Names, "target ごとの変数が選ぶ追加の段まで")
}

func Test_analyzer_walk(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("子の make を、親の変数を引き継いで辿る", func(t *testing.T) {
		t.Parallel()
		n, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"parent", "V=x"}}, 0)
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"mkdir": true, "tflint": true}, n.Names)
	})

	t.Run("同じ起動は1回だけ展開する", func(t *testing.T) {
		t.Parallel()
		a := fixtureAnalyzer(t)
		first, err := a.walk(ctx, makeInvocation{Args: []string{"child"}}, 0)
		require.NoError(t, err)
		second, err := a.walk(ctx, makeInvocation{Args: []string{"child"}}, 0)
		require.NoError(t, err)
		assert.Same(t, first, second)
	})

	t.Run("循環は深さの上限で落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"loop"}}, 0)
		require.ErrorIs(t, err, errCollect)
	})

	t.Run("一覧の外の $(shell) は落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"query"}}, 0)
		require.ErrorIs(t, err, errCollect)
	})
}

func Test_analyzer_recursiveLine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("検査の組の子の make を、組の全部の検査で1回に展開する", func(t *testing.T) {
		t.Parallel()
		n, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"iac-scan"}}, 0)
		require.NoError(t, err)
		assert.True(t, n.Names["docker"])
		assert.True(t, n.Names["trivy"], "組の検査の1つだけが使う道具も")
		require.Len(t, n.Tools, 1)
		assert.Equal(t, "check-set", n.Tools[0].Tool)
	})

	t.Run("子の make と同じ行の、ほかの起動も数える", func(t *testing.T) {
		t.Parallel()
		n, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"compound"}}, 0)
		require.NoError(t, err)
		assert.True(t, n.Names["tflint"], "子の make の要求")
		assert.True(t, n.Names["typos"], "同じ行の後ろの起動")
	})

	t.Run("子の make の前置きの代入は、子の make の env になる", func(t *testing.T) {
		t.Parallel()
		n, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"prefixed"}}, 0)
		require.NoError(t, err)
		assert.True(t, n.Names["typos"], "MODE=full のときだけ要る道具")
	})

	t.Run("子の make の読めない代入の形は落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"badchild"}}, 0)
		require.ErrorIs(t, err, errCollect, "PATH:= は展開を制御する変数の検査を通り抜ける")
	})

	t.Run("env を写せない形の後ろの子の make は落ちる", func(t *testing.T) {
		t.Parallel()
		for _, goal := range []string{"cleared", "unset", "appended"} {
			_, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{goal}}, 0)
			require.ErrorIs(t, err, errCollect, goal)
		}
		// 親に値があっても、追記の代入の実値は写せない（上書きとして読まない）。
		_, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"appended"}, Env: map[string]string{"MODE": "base"}}, 0)
		require.ErrorIs(t, err, errCollect)
	})

	t.Run("子の make の前置きの予約の変数は、make を起動する前に落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"reservedprefix"}}, 0)
		require.ErrorIs(t, err, errExpand)
	})

	t.Run("子の make も check-set も起動しない行は落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := fixtureAnalyzer(t).walk(ctx, makeInvocation{Args: []string{"echo-make"}}, 0)
		require.ErrorIs(t, err, errCollect)
	})

	t.Run("組が無い check-set は落ちる", func(t *testing.T) {
		t.Parallel()
		a := fixtureAnalyzer(t)
		_, err := a.recursiveLine(ctx, makeInvocation{}, `./tmp/bin/check-set run -set no-such-set -make /m`, newNeeds(), 0)
		require.ErrorIs(t, err, errCollect)
	})

	t.Run("子の make の引数が決まらなければ落ちる", func(t *testing.T) {
		t.Parallel()
		a := fixtureAnalyzer(t)
		_, err := a.recursiveLine(ctx, makeInvocation{}, `/usr/bin/make "$t"`, newNeeds(), 0)
		require.ErrorIs(t, err, errCollect)
	})
}

func Test_childInvocation(t *testing.T) {
	t.Parallel()
	got := childInvocation(makeInvocation{Args: []string{"-k", "a", "V=1", "RUNNER_MODE=host"}, Env: map[string]string{"E": "e"}}, []string{"b"})
	assert.Equal(t, []string{"V=1", "RUNNER_MODE=host", "b"}, got.Args, "親の変数の代入だけを引き継ぐ")
	assert.Equal(t, map[string]string{"E": "e"}, got.Env)
}

func Test_flagValue(t *testing.T) {
	t.Parallel()
	v, ok := flagValue([]string{"run", "-set", "x"}, "-set")
	assert.True(t, ok)
	assert.Equal(t, "x", v)
	_, ok = flagValue([]string{"run", "-set"}, "-set")
	assert.False(t, ok, "値が無い")
}

func Test_collectQuery(t *testing.T) {
	t.Parallel()
	n := newNeeds()
	require.NoError(t, collectQuery("mise where github:a/b 2>/dev/null", n))
	require.NoError(t, collectQuery("git symbolic-ref --quiet --short refs/remotes/origin/HEAD", n))
	require.NoError(t, collectQuery("gh repo view --json nameWithOwner -q .nameWithOwner 2>/dev/null", n))
	assert.Equal(t, map[string]bool{"mise": true, "git": true, "gh": true}, n.Names)
	assert.Equal(t, []string{"github:a/b"}, n.MiseWhere)
	require.ErrorIs(t, collectQuery("date", n), errCollect)
	require.ErrorIs(t, collectQuery("mise where a | tee x", n), errCollect, "パイプの右辺の起動を隠さない")
	require.ErrorIs(t, collectQuery("git symbolic-ref HEAD --output=x", n), errCollect, "許した引数の列の外")
	require.ErrorIs(t, collectQuery("gh repo view --web", n), errCollect, "許した引数の列の外")
}

func Test_needs_merge(t *testing.T) {
	t.Parallel()
	n := newNeeds()
	n.merge(nil)
	o := newNeeds()
	o.Names["a"] = true
	o.Built["b"] = true
	o.Tools = []toolRun{{Tool: "t"}}
	o.MiseWhere = []string{"m"}
	o.GoTest = true
	n.merge(o)
	assert.True(t, n.Names["a"])
	assert.True(t, n.Built["b"])
	assert.Len(t, n.Tools, 1)
	assert.Equal(t, []string{"m"}, n.MiseWhere)
	assert.True(t, n.GoTest)
}

func Test_childMakeInvocation(t *testing.T) {
	t.Parallel()
	parent := makeInvocation{Args: []string{"p", "V=1"}, Env: map[string]string{"E": "e"}}

	t.Run("引数と親の変数と、前置きの代入の env を組む", func(t *testing.T) {
		t.Parallel()
		inv, err := childMakeInvocation(parent, call0(t, "A=2 make --no-print-directory child"), "l")
		require.NoError(t, err)
		assert.Equal(t, []string{"V=1", "--no-print-directory", "child"}, inv.Args)
		assert.Equal(t, map[string]string{"E": "e", "A": "2"}, inv.Env)
		assert.Equal(t, map[string]string{"E": "e"}, parent.Env, "親の env は書き換えない")
	})

	t.Run("前置きの代入が無ければ親の env のまま", func(t *testing.T) {
		t.Parallel()
		inv, err := childMakeInvocation(parent, call0(t, "make child"), "l")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"E": "e"}, inv.Env)
	})

	t.Run("読めない形は落ちる", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{`make "$t"`, "make child PATH:=/x", `A="$y" make child`} {
			_, err := childMakeInvocation(parent, call0(t, src), "l")
			require.ErrorIs(t, err, errCollect, src)
		}
	})
}

func Test_analyzer_checkSetChildren(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("check-set の起動が無ければ nil", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		n.Tools = append(n.Tools, toolRun{Tool: "x"})
		got, err := fixtureAnalyzer(t).checkSetChildren(ctx, makeInvocation{}, n, "l", 0)
		require.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("読めない check-set の起動は落ちる", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		n.Tools = append(n.Tools, toolRun{Tool: "check-set", Args: []string{"list"}})
		_, err := fixtureAnalyzer(t).checkSetChildren(ctx, makeInvocation{}, n, "l", 0)
		require.ErrorIs(t, err, errCollect)
	})

	t.Run("通常の道具の後ろの読めない check-set の起動も落ちる", func(t *testing.T) {
		t.Parallel()
		n := newNeeds()
		n.Tools = append(n.Tools, toolRun{Tool: "x"}, toolRun{Tool: "check-set", Args: []string{"list"}})
		got, err := fixtureAnalyzer(t).checkSetChildren(ctx, makeInvocation{}, n, "line-7", 0)
		require.ErrorIs(t, err, errCollect)
		assert.Nil(t, got)
		assert.Contains(t, err.Error(), "check-set の起動を読めません: line-7")
	})
}

func Test_analyzer_childMake(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("子の make を、親の変数を引き継いで辿る", func(t *testing.T) {
		t.Parallel()
		n, err := fixtureAnalyzer(t).childMake(ctx, makeInvocation{Args: []string{"V=x"}}, call0(t, "make child"), false, "l", 0)
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"tflint": true}, n.Names)
	})

	t.Run("親の変数で、子の到達する道具が変わる", func(t *testing.T) {
		t.Parallel()
		n, err := fixtureAnalyzer(t).childMake(ctx, makeInvocation{Args: []string{"MODE=full"}}, call0(t, "make modal"), false, "l", 0)
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"typos": true}, n.Names, "変数あり")
		n, err = fixtureAnalyzer(t).childMake(ctx, makeInvocation{}, call0(t, "make modal"), false, "l", 0)
		require.NoError(t, err)
		assert.Empty(t, n.Names, "変数なし")
	})

	t.Run("env を写せない形の後ろは落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := fixtureAnalyzer(t).childMake(ctx, makeInvocation{}, call0(t, "make child"), true, "l", 0)
		require.ErrorIs(t, err, errCollect)
	})
}

func Test_analyzer_lineCall(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	t.Run("子の make は辿り直し、env の前置きは行の要求に足す", func(t *testing.T) {
		t.Parallel()
		own := newNeeds()
		n, isMake, err := fixtureAnalyzer(t).lineCall(ctx, makeInvocation{}, call0(t, "env A=1 /usr/bin/make child"), "l", own, 0)
		require.NoError(t, err)
		assert.True(t, isMake)
		assert.True(t, n.Names["tflint"])
		assert.True(t, own.Names["env"])
	})

	t.Run("ほかの起動は行の要求に足す", func(t *testing.T) {
		t.Parallel()
		own := newNeeds()
		n, isMake, err := fixtureAnalyzer(t).lineCall(ctx, makeInvocation{}, call0(t, "typos --version"), "l", own, 0)
		require.NoError(t, err)
		assert.False(t, isMake)
		assert.Nil(t, n)
		assert.True(t, own.Names["typos"])
	})

	t.Run("前置きを読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, _, err := fixtureAnalyzer(t).lineCall(ctx, makeInvocation{}, call0(t, `env "$x" make child`), "l", newNeeds(), 0)
		require.ErrorIs(t, err, errCollect)
	})
}
