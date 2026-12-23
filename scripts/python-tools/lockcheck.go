package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errLockCheckUsage = xerrors.New("usage: python-tools lock-check -in <in> -lockfile <lockfile>")
	errCanaryShape    = xerrors.New("canary: 写しを書き換えられませんでした（lockfile の形が変わった）")
	errCanaryMissed   = xerrors.New("canary: 壊した写しが期待の理由で落ちませんでした")
	errCanaryNoCases  = xerrors.New("canary: 確かめるケースが0件です")
	errCanaryCoverage = xerrors.New("canary: 確かめるべきエラーの種類とケースが1対1で対応していません")

	pkgNameRe    = regexp.MustCompile(`^name = "([^"]*)"$`)
	pkgVersionRe = regexp.MustCompile(`^version = "([^"]*)"$`)
	hashFieldRe  = regexp.MustCompile(`, hashes = \{ sha256 = "[0-9a-f]{64}" \}`)
	uploadRe     = regexp.MustCompile(`upload-time = [0-9][0-9TZ:.+-]*`)
)

// sha256HexLen は、sha256 を16進で書いたときの桁数です。
const sha256HexLen = 64

// canarySdist は、canary が写しのパッケージへ足す source distribution の行です。
var canarySdist = `sdist = { url = "https://files.pythonhosted.org/packages/canary/canary-0.0.0.tar.gz", hashes = { sha256 = "` +
	strings.Repeat("f", sha256HexLen) + `" } }`

// canaryCase は、lockfile の写しの1か所を壊したときに、照合（verify）が返すべきエラーです。
type canaryCase struct {
	name   string
	mutate func(lock []byte, decl declaration, now time.Time) ([]byte, error)
	want   error
}

var canaryCases = []canaryCase{
	{name: "sdist", mutate: mutateSdist, want: errNotWheel},
	{name: "hash", mutate: mutateHash, want: errNoHash},
	{name: "drift", mutate: mutateDrift, want: errLockDrift},
	{name: "too-new", mutate: mutateTooNew, want: errTooNew},
	{name: "requirements", mutate: mutateRequirements, want: errRequirementsDrift},
}

// canaryWant は、canary がそれぞれちょうど1回確かめるべき照合のエラーです。ケースの一覧から1つ消えると、その種類の
// 違反を照合が見落とすようになっても canary は通るので、一覧とは別に宣言して突き合わせる。
var canaryWant = []error{errNotWheel, errNoHash, errLockDrift, errTooNew, errRequirementsDrift}

// runLockCheck は、lockfile を読めることを確かめ、canary を走らせ、通ったときだけ lockfile を照合します。
// uv もネットワークも使わない。
func runLockCheck(args []string, d deps) error {
	fs := flag.NewFlagSet("lock-check", flag.ContinueOnError)
	fs.SetOutput(d.stderr)
	in := fs.String("in", "", "直接の依存を宣言する .in")
	lockfile := fs.String("lockfile", "", "照合する pylock.toml")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(errLockCheckUsage, err.Error())
	}
	if *in == "" || *lockfile == "" || fs.NArg() > 0 {
		return errLockCheckUsage
	}
	if err := checkLockfileName(*lockfile); err != nil {
		return err
	}
	inBytes, err := os.ReadFile(filepath.Clean(*in))
	if err != nil {
		return xerrors.Wrap(err, *in)
	}
	decl, err := parseIn(inBytes)
	if err != nil {
		return xerrors.Wrap(err, *in)
	}
	lock, err := os.ReadFile(filepath.Clean(*lockfile))
	if err != nil {
		return xerrors.Wrap(err, *lockfile)
	}
	// 読めない lockfile と空の lockfile は、canary の書き換えの失敗ではなくその理由で落とす。
	lf, err := parseLock(lock)
	if err != nil {
		return xerrors.Wrap(err, *lockfile)
	}
	if len(lf.packages) == 0 {
		return xerrors.Wrap(errNoPackages, *lockfile)
	}
	// requirements の行の欠けは、canary の書き換えが当たらない失敗ではなく、lockfile のずれとして落とす。
	if !lf.hasRequirements {
		return xerrors.Wrap(errRequirementsDrift, *lockfile+": 1行目に requirements の行がありません")
	}

	now := d.now()
	if err := runCanary(lock, decl, now, canaryCases, canaryWant); err != nil {
		return err
	}
	fmt.Fprintln(d.stderr, "✅ python-tools canary: wheel 以外の配布物・ハッシュの欠け・版のずれ・requirements のずれ・窓より新しい推移的な依存で、照合が落ちました")

	n, err := verify(lock, decl, now)
	if err != nil {
		return xerrors.Wrap(err, *lockfile)
	}
	fmt.Fprintf(d.stderr, "✅ py-lock-check: %s の %d 件のパッケージは wheel だけ・ハッシュつき・宣言どおり・窓の外です\n", *lockfile, n)

	return nil
}

// runCanary は、lockfile の写しを1か所ずつ壊し、照合がどのケースも期待のエラーで落ちることを要求します。
// 書き換えが当たらないときも落とす —— 当たらない書き換えは、何も確かめずに通る。want のどの種類も、ちょうど1つの
// ケースが確かめることを要求する。
func runCanary(lock []byte, decl declaration, now time.Time, cases []canaryCase, want []error) error {
	ran := 0
	seen := make([]int, len(want))
	for _, c := range cases {
		i := slices.Index(want, c.want)
		if i < 0 {
			return xerrors.Wrapf(errCanaryCoverage, "%s: 宣言に無い %v", c.name, c.want)
		}
		seen[i]++
		mutated, err := c.mutate(lock, decl, now)
		if err != nil {
			return xerrors.Wrap(err, c.name)
		}
		if string(mutated) == string(lock) {
			return xerrors.Wrap(errCanaryShape, c.name)
		}
		if _, err := verify(mutated, decl, now); !xerrors.Is(err, c.want) {
			return xerrors.Wrapf(errCanaryMissed, "%s: %v を期待: %v", c.name, c.want, err)
		}
		ran++
	}
	if ran == 0 {
		return errCanaryNoCases
	}
	for i, n := range seen {
		if n != 1 {
			return xerrors.Wrapf(errCanaryCoverage, "%v を確かめたケースが %d 件", want[i], n)
		}
	}

	return nil
}

// mutateRequirements は、1行目の requirements の行の最初の宣言の extras を変えます。extras が無ければ足す。
func mutateRequirements(lock []byte, _ declaration, _ time.Time) ([]byte, error) {
	first, rest, _ := strings.Cut(string(lock), "\n")
	m := requirementsRe.FindStringSubmatch(first)
	if m == nil || m[1] == "" {
		return nil, errCanaryShape
	}
	reqs := strings.Split(m[1], "; ")
	if i := strings.Index(reqs[0], "["); i >= 0 {
		reqs[0] = reqs[0][:i+1] + "canary," + reqs[0][i+1:]
	} else if i := strings.Index(reqs[0], "=="); i >= 0 {
		reqs[0] = reqs[0][:i] + "[canary]" + reqs[0][i:]
	} else {
		return nil, errCanaryShape
	}

	return []byte(requirementsLine(strings.Join(reqs, "; ")) + "\n" + rest), nil
}

// mutateSdist は、最初のパッケージの version の行の後に source distribution の行を足します。
func mutateSdist(lock []byte, _ declaration, _ time.Time) ([]byte, error) {
	lines := strings.Split(string(lock), "\n")
	start, end, ok := findPackage(lines, func(string) bool { return true })
	if !ok {
		return nil, errCanaryShape
	}
	for i := start; i < end; i++ {
		if pkgVersionRe.MatchString(lines[i]) {
			out := append(append(append([]string{}, lines[:i+1]...), canarySdist), lines[i+1:]...)

			return []byte(strings.Join(out, "\n")), nil
		}
	}

	return nil, errCanaryShape
}

// mutateHash は、最初に見つかった wheel の sha256 の欄を外します。
func mutateHash(lock []byte, _ declaration, _ time.Time) ([]byte, error) {
	lines := strings.Split(string(lock), "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "wheels = [") && !strings.HasPrefix(line, "    {") {
			continue
		}
		if loc := hashFieldRe.FindStringIndex(line); loc != nil {
			lines[i] = line[:loc[0]] + line[loc[1]:]

			return []byte(strings.Join(lines, "\n")), nil
		}
	}

	return nil, errCanaryShape
}

// mutateDrift は、名前の順で最初の直接の依存の、lockfile の版をずらします。
func mutateDrift(lock []byte, decl declaration, _ time.Time) ([]byte, error) {
	names := make([]string, 0, len(decl.direct))
	for name := range decl.direct {
		names = append(names, name)
	}
	if len(names) == 0 {
		return nil, errCanaryShape
	}
	sort.Strings(names)
	target := names[0]
	lines := strings.Split(string(lock), "\n")
	start, end, ok := findPackage(lines, func(name string) bool { return name == target })
	if !ok {
		return nil, errCanaryShape
	}
	for i := start; i < end; i++ {
		if m := pkgVersionRe.FindStringSubmatch(lines[i]); m != nil {
			lines[i] = `version = "` + m[1] + `.canary"`

			return []byte(strings.Join(lines, "\n")), nil
		}
	}

	return nil, errCanaryShape
}

// mutateTooNew は、直接の依存でない最初のパッケージの、最初の wheel の公開時刻を now にします。
func mutateTooNew(lock []byte, decl declaration, now time.Time) ([]byte, error) {
	lines := strings.Split(string(lock), "\n")
	start, end, ok := findPackage(lines, func(name string) bool { _, d := decl.direct[name]; return !d })
	if !ok {
		return nil, errCanaryShape
	}
	for i := start; i < end; i++ {
		if loc := uploadRe.FindStringIndex(lines[i]); loc != nil {
			lines[i] = lines[i][:loc[0]] + "upload-time = " + now.UTC().Format(time.RFC3339) + lines[i][loc[1]:]

			return []byte(strings.Join(lines, "\n")), nil
		}
	}

	return nil, errCanaryShape
}

// findPackage は、PEP 503 で正規化した name が match に当たる最初の [[packages]] の行の範囲 [start, end) を返します。
func findPackage(lines []string, match func(name string) bool) (start, end int, ok bool) {
	for start = 0; start < len(lines); start++ {
		if lines[start] != "[[packages]]" {
			continue
		}
		end = start + 1
		for end < len(lines) && lines[end] != "[[packages]]" {
			end++
		}
		for _, line := range lines[start+1 : end] {
			if m := pkgNameRe.FindStringSubmatch(line); m != nil && match(normalizeName(m[1])) {
				return start, end, true
			}
		}
		start = end - 1
	}

	return 0, 0, false
}
