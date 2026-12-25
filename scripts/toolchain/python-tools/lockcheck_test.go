package main

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checkFiles は .in と lockfile を一時ディレクトリへ置き、そのパスを返します。
func checkFiles(t *testing.T, in, lock string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	inPath, lockPath := filepath.Join(dir, "graphify.in"), filepath.Join(dir, "pylock.graphify.toml")
	require.NoError(t, os.WriteFile(inPath, []byte(in), 0o600))
	require.NoError(t, os.WriteFile(lockPath, []byte(lock), 0o600))

	return inPath, lockPath
}

func Test_runLockCheck(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, in, lock string) (string, error) {
		t.Helper()
		inPath, lockPath := checkFiles(t, in, lock)
		var stderr bytes.Buffer
		f := &fakeTools{}
		err := runLockCheck([]string{"-in", inPath, "-lockfile", lockPath}, testDeps(f, &stderr))
		assert.Empty(t, f.called())

		return stderr.String(), err
	}
	t.Run("canary が通った後に照合し、件数を報告する", func(t *testing.T) {
		t.Parallel()
		stderr, err := check(t, fixtureIn, fixtureLock)
		require.NoError(t, err)
		assert.Contains(t, stderr, "✅ python-tools canary")
		assert.Contains(t, stderr, "の 3 件のパッケージは wheel だけ")
		assert.Less(t, strings.Index(stderr, "canary"), strings.Index(stderr, "py-lock-check"))
	})
	t.Run("canary は通るが lockfile に違反があれば、canary の後の照合で落ちる", func(t *testing.T) {
		t.Parallel()
		lock := replaceOnce(t, fixtureLock, "version = \"3.7\"\n", "version = \"3.7\"\n"+canarySdist+"\n")
		stderr, err := check(t, fixtureIn, lock)
		require.ErrorIs(t, err, errNotWheel)
		assert.Equal(t, 1, exitCode(err))
		assert.Contains(t, stderr, "✅ python-tools canary")
		assert.NotContains(t, stderr, "py-lock-check")
	})
	t.Run("推移的な依存が窓の内なら落ちる", func(t *testing.T) {
		t.Parallel()
		lock := replaceOnce(t, fixtureLock, "upload-time = 2026-09-21T16:45:14Z", "upload-time = 2026-12-20T00:00:00Z")
		_, err := check(t, fixtureIn, lock)
		require.ErrorIs(t, err, errTooNew)
	})
	t.Run("直接の依存の版が .in とずれていれば落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := check(t, "graphifyy==0.9.131\n", fixtureLock)
		require.ErrorIs(t, err, errLockDrift)
	})
	t.Run("パッケージが0件なら canary の前に落ちる", func(t *testing.T) {
		t.Parallel()
		stderr, err := check(t, fixtureIn, "lock-version = \"1.0\"\ncreated-by = \"uv\"\nrequires-python = \">=3.14\"\npackages = []\n")
		require.ErrorIs(t, err, errNoPackages)
		assert.Equal(t, 2, exitCode(err))
		assert.NotContains(t, stderr, "canary")
	})
	for name, lock := range map[string]string{
		"requirements の行の無い lockfile":   fixtureBody,
		"requirements の行が重複した lockfile": requirementsLine(fixtureRequirements) + "\n" + fixtureLock,
	} {
		t.Run(name+"は canary の前に requirements のずれ（1）として落ちる", func(t *testing.T) {
			t.Parallel()
			stderr, err := check(t, fixtureIn, lock)
			require.ErrorIs(t, err, errRequirementsDrift)
			assert.Equal(t, 1, exitCode(err))
			assert.Contains(t, err.Error(), "make py-lock")
			assert.NotContains(t, stderr, "canary")
		})
	}
	t.Run("解釈できない行があれば canary の前に落ちる", func(t *testing.T) {
		t.Parallel()
		stderr, err := check(t, fixtureIn, fixtureLock+"unknown = 1\n")
		require.ErrorIs(t, err, errLockLine)
		assert.NotContains(t, stderr, "canary")
	})
	t.Run("空の lockfile は落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := check(t, fixtureIn, "")
		require.ErrorIs(t, err, errLockLine)
	})
	t.Run(".in に宣言が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := check(t, "# only comments\n", fixtureLock)
		require.ErrorIs(t, err, errNoDirect)
	})
	t.Run("推移的な依存の無い lockfile は canary の書き換えが当たらず落ちる", func(t *testing.T) {
		t.Parallel()
		lock := fixtureLock[:strings.Index(fixtureLock, "\n[[packages]]\nname = \"networkx\"")+1]
		_, err := check(t, fixtureIn, lock)
		require.ErrorIs(t, err, errCanaryShape)
		assert.Contains(t, err.Error(), "too-new")
	})
	t.Run("lockfile を読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		inPath, _ := checkFiles(t, fixtureIn, fixtureLock)
		err := runLockCheck([]string{"-in", inPath, "-lockfile", filepath.Join(t.TempDir(), "pylock.toml")}, testDeps(&fakeTools{}, io.Discard))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run(".in を読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		_, lockPath := checkFiles(t, fixtureIn, fixtureLock)
		err := runLockCheck([]string{"-in", filepath.Join(t.TempDir(), "none"), "-lockfile", lockPath}, testDeps(&fakeTools{}, io.Discard))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
	t.Run("PEP 751 の名前でない -lockfile は読む前に落ちる", func(t *testing.T) {
		t.Parallel()
		inPath, lockPath := checkFiles(t, fixtureIn, fixtureLock)
		renamed := filepath.Join(filepath.Dir(lockPath), "graphify.pylock.toml")
		require.NoError(t, os.Rename(lockPath, renamed))
		err := runLockCheck([]string{"-in", inPath, "-lockfile", renamed}, testDeps(&fakeTools{}, io.Discard))
		require.ErrorIs(t, err, errLockfileName)
	})
	for name, args := range map[string][]string{
		"-in が無い":       {"-lockfile", "l"},
		"-lockfile が無い": {"-in", "i"},
		"余分な引数":         {"-in", "i", "-lockfile", "l", "x"},
		"知らないフラグ":       {"-x", "-in", "i", "-lockfile", "l"},
	} {
		t.Run(name+"なら usage で落ちる", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, runLockCheck(args, testDeps(&fakeTools{}, io.Discard)), errLockCheckUsage)
		})
	}
}

func Test_runCanary(t *testing.T) {
	t.Parallel()

	lock := []byte(fixtureLock)
	t.Run("どのケースも期待のエラーで落ちれば通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, runCanary(lock, fixtureDecl(), fixedNow, canaryCases, canaryWant))
	})
	t.Run("5つのケースを持ち、宣言した5つのエラーに1対1で当たる", func(t *testing.T) {
		t.Parallel()
		names := make([]string, 0, len(canaryCases))
		wants := make([]error, 0, len(canaryCases))
		for _, c := range canaryCases {
			names = append(names, c.name)
			wants = append(wants, c.want)
		}
		assert.Equal(t, []string{"sdist", "hash", "drift", "too-new", "requirements"}, names)
		assert.Equal(t, canaryWant, wants)
	})
	for i, c := range canaryCases {
		t.Run(c.name+" のケースを外すと、確かめていない種類があるとして落ちる", func(t *testing.T) {
			t.Parallel()
			rest := append(append([]canaryCase{}, canaryCases[:i]...), canaryCases[i+1:]...)
			err := runCanary(lock, fixtureDecl(), fixedNow, rest, canaryWant)
			require.ErrorIs(t, err, errCanaryCoverage)
			assert.Contains(t, err.Error(), "0 件")
		})
	}
	t.Run("同じ種類を確かめるケースが2つあれば落ちる", func(t *testing.T) {
		t.Parallel()
		dup := append(append([]canaryCase{}, canaryCases...), canaryCases[0])
		err := runCanary(lock, fixtureDecl(), fixedNow, dup, canaryWant)
		require.ErrorIs(t, err, errCanaryCoverage)
		assert.Contains(t, err.Error(), "2 件")
	})
	t.Run("宣言に無い種類を確かめるケースは落ちる", func(t *testing.T) {
		t.Parallel()
		c := canaryCase{name: "x", want: errNoWheels, mutate: mutateSdist}
		require.ErrorIs(t, runCanary(lock, fixtureDecl(), fixedNow, []canaryCase{c}, canaryWant), errCanaryCoverage)
	})
	t.Run("壊した写しが照合を通れば落ちる", func(t *testing.T) {
		t.Parallel()
		// 末尾の空行は、書き換えとしては当たるが照合は通る。
		mutate := func(b []byte, _ declaration, _ time.Time) ([]byte, error) {
			return append(append([]byte{}, b...), "\n"...), nil
		}
		mutated, err := mutate(lock, fixtureDecl(), fixedNow)
		require.NoError(t, err)
		require.NotEqual(t, lock, mutated)
		_, err = verify(mutated, fixtureDecl(), fixedNow)
		require.NoError(t, err)
		c := canaryCase{name: "noop", want: errNotWheel, mutate: mutate}
		err = runCanary(lock, fixtureDecl(), fixedNow, []canaryCase{c}, canaryWant)
		require.ErrorIs(t, err, errCanaryMissed)
		assert.Contains(t, err.Error(), "noop")
	})
	t.Run("壊した写しが別の理由で落ちれば落ちる", func(t *testing.T) {
		t.Parallel()
		c := canaryCase{name: "other", want: errNotWheel, mutate: mutateHash}
		require.ErrorIs(t, runCanary(lock, fixtureDecl(), fixedNow, []canaryCase{c}, canaryWant), errCanaryMissed)
	})
	t.Run("書き換えが元と同じなら落ちる", func(t *testing.T) {
		t.Parallel()
		c := canaryCase{name: "same", want: errNotWheel, mutate: func(b []byte, _ declaration, _ time.Time) ([]byte, error) { return b, nil }}
		require.ErrorIs(t, runCanary(lock, fixtureDecl(), fixedNow, []canaryCase{c}, canaryWant), errCanaryShape)
	})
	t.Run("書き換えが当たらなければケースの名前を添えて落ちる", func(t *testing.T) {
		t.Parallel()
		err := runCanary([]byte("lock-version = \"1.0\"\n"), fixtureDecl(), fixedNow, canaryCases, canaryWant)
		require.ErrorIs(t, err, errCanaryShape)
		assert.Contains(t, err.Error(), "sdist")
	})
	t.Run("ケースが0件なら落ちる", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, runCanary(lock, fixtureDecl(), fixedNow, nil, canaryWant), errCanaryNoCases)
	})
}

func Test_mutateSdist(t *testing.T) {
	t.Parallel()

	t.Run("最初のパッケージの version の行の後に sdist の行を足し、照合は wheel 以外として落ちる", func(t *testing.T) {
		t.Parallel()
		got, err := mutateSdist([]byte(fixtureLock), declaration{}, fixedNow)
		require.NoError(t, err)
		assert.Contains(t, string(got), "version = \"0.9.130\"\n"+canarySdist+"\nwheels = ")
		assert.Equal(t, 1, strings.Count(string(got), "sdist = "))
		_, err = verify(got, fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, errNotWheel)
	})
	for name, lock := range map[string]string{
		"パッケージが無い":              "lock-version = \"1.0\"\n",
		"最初のパッケージに version が無い": strings.Replace(fixtureLock, "version = \"0.9.130\"\n", "", 1),
	} {
		t.Run(name+"なら形の変化として落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := mutateSdist([]byte(lock), declaration{}, fixedNow)
			require.ErrorIs(t, err, errCanaryShape)
		})
	}
}

func Test_mutateHash(t *testing.T) {
	t.Parallel()

	t.Run("最初の wheel の sha256 の欄だけを外す", func(t *testing.T) {
		t.Parallel()
		got, err := mutateHash([]byte(fixtureLock), declaration{}, fixedNow)
		require.NoError(t, err)
		assert.NotContains(t, string(got), hashA)
		assert.Contains(t, string(got), hashB)
		assert.Contains(t, string(got), "size = 10 }]")
		_, err = verify(got, fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, errNoHash)
	})
	t.Run("wheel でない行の sha256 には触れない", func(t *testing.T) {
		t.Parallel()
		lock := replaceOnce(t, fixtureLock, "version = \"0.9.130\"\n", "version = \"0.9.130\"\n"+canarySdist+"\n")
		got, err := mutateHash([]byte(lock), declaration{}, fixedNow)
		require.NoError(t, err)
		assert.Contains(t, string(got), canarySdist)
		assert.NotContains(t, string(got), hashA)
	})
	t.Run("sha256 の欄が無ければ形の変化として落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := mutateHash([]byte(strings.ReplaceAll(fixtureLock, "hashes = { sha256", "hashes = { blake2b")), declaration{}, fixedNow)
		require.ErrorIs(t, err, errCanaryShape)
	})
}

func Test_mutateDrift(t *testing.T) {
	t.Parallel()

	t.Run("名前の順で最初の直接の依存の版だけをずらす", func(t *testing.T) {
		t.Parallel()
		direct := declaration{
			direct:       map[string]string{"numpy": "2.5.5", "graphifyy": "0.9.130"},
			requirements: "graphifyy==0.9.130; numpy==2.5.5",
		}
		lock := []byte(requirementsLine(direct.requirements) + "\n" + fixtureBody)
		_, err := verify(lock, direct, fixedNow)
		require.NoError(t, err, "書き換える前は照合を通る")
		got, err := mutateDrift(lock, direct, fixedNow)
		require.NoError(t, err)
		want := replaceOnce(t, string(lock), "name = \"graphifyy\"\nversion = \"0.9.130\"\n", "name = \"graphifyy\"\nversion = \"0.9.130.canary\"\n")
		assert.Equal(t, want, string(got))
		_, err = verify(got, direct, fixedNow)
		require.ErrorIs(t, err, errLockDrift)
	})
	t.Run("lockfile の名前は正規化して探す", func(t *testing.T) {
		t.Parallel()
		lock := replaceOnce(t, fixtureLock, `name = "graphifyy"`, `name = "GraphifyY"`)
		got, err := mutateDrift([]byte(lock), fixtureDecl(), fixedNow)
		require.NoError(t, err)
		assert.Contains(t, string(got), `version = "0.9.130.canary"`)
	})
	for name, c := range map[string]struct {
		lock   string
		direct declaration
	}{
		"直接の依存が無い":            {fixtureLock, declaration{}},
		"直接の依存が lockfile に無い": {fixtureLock, declaration{direct: map[string]string{"absent": "1"}}},
		"直接の依存に version が無い":  {strings.Replace(fixtureLock, "version = \"0.9.130\"\n", "", 1), fixtureDecl()},
	} {
		t.Run(name+"なら形の変化として落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := mutateDrift([]byte(c.lock), c.direct, fixedNow)
			require.ErrorIs(t, err, errCanaryShape)
		})
	}
}

func Test_mutateTooNew(t *testing.T) {
	t.Parallel()

	t.Run("直接の依存でない最初のパッケージの最初の公開時刻だけを now にする", func(t *testing.T) {
		t.Parallel()
		got, err := mutateTooNew([]byte(fixtureLock), fixtureDecl(), fixedNow)
		require.NoError(t, err)
		assert.Contains(t, string(got), "networkx-3.7-py3-none-any.whl\", upload-time = 2026-12-23T00:00:00Z, size = 20")
		assert.Contains(t, string(got), "upload-time = 2026-12-22T00:00:00Z")
		assert.Contains(t, string(got), "upload-time = 2026-11-15T21:31:00Z")
		_, err = verify(got, fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, errTooNew)
	})
	for name, c := range map[string]struct {
		lock   string
		direct declaration
	}{
		"すべてが直接の依存":      {fixtureLock, declaration{direct: map[string]string{"graphifyy": "0.9.130", "networkx": "3.7", "numpy": "2.5.5"}}},
		"推移的な依存に公開時刻が無い": {strings.ReplaceAll(fixtureLock, "upload-time = 2026-09-21T16:45:14Z, ", ""), fixtureDecl()},
	} {
		t.Run(name+"なら形の変化として落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := mutateTooNew([]byte(c.lock), c.direct, fixedNow)
			require.ErrorIs(t, err, errCanaryShape)
		})
	}
}

func Test_findPackage(t *testing.T) {
	t.Parallel()

	lines := strings.Split(fixtureLock, "\n")
	t.Run("名前が当たる最初のパッケージの範囲を返す", func(t *testing.T) {
		t.Parallel()
		start, end, ok := findPackage(lines, func(name string) bool { return name == "networkx" })
		require.True(t, ok)
		assert.Equal(t, "[[packages]]", lines[start])
		assert.Equal(t, `name = "networkx"`, lines[start+1])
		assert.Equal(t, "[[packages]]", lines[end])
	})
	t.Run("最後のパッケージの範囲は末尾まで", func(t *testing.T) {
		t.Parallel()
		start, end, ok := findPackage(lines, func(name string) bool { return name == "numpy" })
		require.True(t, ok)
		assert.Equal(t, `name = "numpy"`, lines[start+1])
		assert.Equal(t, len(lines), end)
	})
	t.Run("当たらなければ ok を返さない", func(t *testing.T) {
		t.Parallel()
		_, _, ok := findPackage(lines, func(string) bool { return false })
		assert.False(t, ok)
	})
	t.Run("パッケージが無ければ ok を返さない", func(t *testing.T) {
		t.Parallel()
		_, _, ok := findPackage(nil, func(string) bool { return true })
		assert.False(t, ok)
	})
}

func Test_mutateRequirements(t *testing.T) {
	t.Parallel()

	t.Run("1行目の最初の宣言の extras に足し、照合は requirements のずれとして落ちる", func(t *testing.T) {
		t.Parallel()
		got, err := mutateRequirements([]byte(fixtureLock), declaration{}, fixedNow)
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(got), requirementsLine("graphifyy[canary,terraform]==0.9.130")+"\n"))
		assert.Equal(t, fixtureBody, strings.SplitN(string(got), "\n", 2)[1])
		_, err = verify(got, fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, errRequirementsDrift)
	})
	t.Run("extras の無い宣言には extras を足す", func(t *testing.T) {
		t.Parallel()
		lock := requirementsLine("a==1; b==2") + "\n" + fixtureBody
		got, err := mutateRequirements([]byte(lock), declaration{}, fixedNow)
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(got), requirementsLine("a[canary]==1; b==2")+"\n"))
	})
	for name, lock := range map[string]string{
		"requirements の行が無い":     fixtureBody,
		"requirements の行が空":      requirementsLine("") + "\n" + fixtureBody,
		"宣言に == が無い":             requirementsLine("a") + "\n" + fixtureBody,
		"requirements の行が1行目でない": "\n" + fixtureLock,
	} {
		t.Run(name+"なら形の変化として落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := mutateRequirements([]byte(lock), declaration{}, fixedNow)
			require.ErrorIs(t, err, errCanaryShape)
		})
	}
}
