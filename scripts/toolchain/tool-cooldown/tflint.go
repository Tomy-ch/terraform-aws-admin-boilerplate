package main

import (
	"bufio"
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"scripts/lib/xerrors"
)

// tflintFile は TFLint の plugin の版を宣言するファイル。
const tflintFile = ".tflint.hcl"

var (
	// ErrInvalidTflint は .tflint.hcl に解釈できない記述があった場合のエラー。
	ErrInvalidTflint = xerrors.New(".tflint.hcl に解釈できない記述があります")
	// ErrUntrustedPlugin は TFLint の公式の org 以外から plugin を取得しようとした場合のエラー。
	ErrUntrustedPlugin = xerrors.New("TFLint の plugin は github.com/terraform-linters/ からだけ取得します")

	tflintPluginOpen = regexp.MustCompile(`^plugin\s+"([^"]+)"\s*\{\s*(#.*)?$`)
	tflintPluginHead = regexp.MustCompile(`^plugin\b`)
	tflintAttribute  = regexp.MustCompile(`^([a-z_]+)\s*=\s*("([^"]*)"|true|false)\s*(#.*)?$`)
	tflintGitHubSrc  = regexp.MustCompile(`^github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)$`)
	tflintTrustedOrg = "terraform-linters"
)

// parseTflintPlugins は .tflint.hcl の `plugin` block が固定する版を読む。
//
// 読めない記述は読み飛ばさずエラーにする（ADR-0702 決定14）。読み飛ばすと、その plugin は窓を
// 掛けられないまま TFLint に使われる。どの block が対象かは tflintPluginTool が決める。
func parseTflintPlugins(content []byte) ([]tool, error) {
	var p tflintParser
	scanner := bufio.NewScanner(bytes.NewReader(content))
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		if err := p.feed(lineNo, strings.TrimSpace(scanner.Text())); err != nil {
			return nil, err
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, xerrors.Wrap(err, "読み取り")
	}
	if p.inBlock {
		return nil, xerrors.Wrap(ErrInvalidTflint, fmt.Sprintf("plugin %q が閉じていません", p.name))
	}

	return p.tools, nil
}

// tflintParser は、.tflint.hcl を1行ずつ読む途中の状態。inBlock の間、name と attrs は開いている plugin block のもの。
type tflintParser struct {
	tools   []tool
	inBlock bool
	name    string
	attrs   map[string]string
}

// feed は、前後の空白を除いた lineNo 行目の line を読む。
func (p *tflintParser) feed(lineNo int, line string) error {
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
		return nil
	}
	// 複数行のコメントは中に plugin を隠せる。行単位では区別できないので、`/*` を含む行は読まない。
	if strings.Contains(line, "/*") {
		return xerrors.Wrap(ErrInvalidTflint, fmt.Sprintf("%d 行目: `/*` を含む行は読めません（複数行のコメントと区別できないため）", lineNo))
	}
	if !p.inBlock {
		return p.open(lineNo, line)
	}
	if line == "}" {
		return p.close(lineNo)
	}

	return p.attribute(lineNo, line)
}

// open は、block の外の line が plugin block の開始なら、その block を開く。
func (p *tflintParser) open(lineNo int, line string) error {
	m := tflintPluginOpen.FindStringSubmatch(line)
	if m == nil {
		if tflintPluginHead.MatchString(line) {
			return xerrors.Wrap(ErrInvalidTflint, fmt.Sprintf("%d 行目（plugin の開始）: %s", lineNo, line))
		}
		// plugin 以外の block（config、rule）は版を持たないので読まない。
		return nil
	}
	p.inBlock, p.name, p.attrs = true, m[1], map[string]string{}

	return nil
}

// close は、開いている plugin block を閉じ、検査の対象なら tools へ足す。
func (p *tflintParser) close(lineNo int) error {
	t, ok, err := tflintPluginTool(p.name, p.attrs)
	if err != nil {
		return xerrors.Wrap(err, fmt.Sprintf("%d 行目で閉じる plugin %q", lineNo, p.name))
	}
	if ok {
		p.tools = append(p.tools, t)
	}
	p.inBlock = false

	return nil
}

// attribute は、plugin block の中の line を属性として attrs へ足す。属性の形でない行と、重複する属性は誤り。
func (p *tflintParser) attribute(lineNo int, line string) error {
	m := tflintAttribute.FindStringSubmatch(line)
	if m == nil {
		return xerrors.Wrap(ErrInvalidTflint, fmt.Sprintf("%d 行目（plugin %q の中）: %s", lineNo, p.name, line))
	}
	if _, dup := p.attrs[m[1]]; dup {
		return xerrors.Wrap(ErrInvalidTflint, fmt.Sprintf("%d 行目（plugin %q の中）: %s が重複しています", lineNo, p.name, m[1]))
	}
	p.attrs[m[1]] = m[3]

	return nil
}

// tflintPluginTool は plugin block の属性を検査の対象へ変換する。第2戻り値が false のものは、
// `source` を持たない、TFLint が取得しない plugin（同梱の ruleset と、置き場を渡す ruleset）である。
// 置き場を渡す ruleset の版は mise.toml が宣言し、窓はそちらに掛かる。`source` を持ちながら
// `version` が無い・空の block は版を固定していないので、`source` を持たずに `version` だけが
// ある block は記述の誤りなので、いずれもエラーにする。
func tflintPluginTool(name string, attrs map[string]string) (tool, bool, error) {
	source, hasSource := attrs["source"]
	version, hasVersion := attrs["version"]
	if !hasSource {
		if hasVersion {
			return tool{}, false, xerrors.Wrap(ErrInvalidTflint, "version があるのに source がありません")
		}

		return tool{}, false, nil
	}
	if !hasVersion || version == "" {
		return tool{}, false, xerrors.Wrap(ErrInvalidTflint, "source があるのに version で版を固定していません")
	}
	m := tflintGitHubSrc.FindStringSubmatch(source)
	if m == nil {
		return tool{}, false, xerrors.Wrap(errUnsupportedBackend, fmt.Sprintf("plugin %q の source %q", name, source))
	}
	if m[1] != tflintTrustedOrg {
		return tool{}, false, xerrors.Wrap(ErrUntrustedPlugin, fmt.Sprintf("plugin %q の source %q", name, source))
	}

	return tool{key: "github:" + m[1] + "/" + m[2], version: version}, true, nil
}
