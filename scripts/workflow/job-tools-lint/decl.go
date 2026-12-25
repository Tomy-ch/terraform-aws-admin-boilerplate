package main

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"

	"scripts/lib/xerrors"
)

var errDecl = xerrors.New("宣言（.github/job-tools.json）を読めません")

// supply の種類。mise:<指定> は setup-mise の tools の指定、runner は GitHub の hosted runner の image が持つもの、go は
// setup-mise の go か actions/setup-go が供給するもの。
const (
	fromRunner = "runner"
	fromGo     = "go"
	fromMise   = "mise:"
	// fromBuilt は、同じ recipe の前の行で tmp/bin にビルドし、起動の PATH の先頭に tmp/bin を置いて探すもの。
	fromBuilt = "built"
)

// dynamic の runs の種類。tool:<道具> は tmp/bin にビルドした scripts/ の道具（引数は不明として辿る）、self は道具自身の
// 再起動、make は呼び手の make（$(MAKE)）、npm は node_modules/.bin の npm の道具（shebang が node を PATH から探す）。
const (
	runsTool = "tool:"
	runsSelf = "self"
	runsMake = "make"
	runsNPM  = "npm"
	// runsName は、名前を引数や closure の自由変数で受けて PATH から探す起動で、探す名前を書く（name:<名前>）。
	runsName = "name:"
)

// decl は、job-tools-lint の宣言です。
type decl struct {
	// Commands は、起動の名前から、その名前を PATH に置く供給元への対応です。
	Commands map[string]commandDecl `json:"commands"`
	// Dynamic は、Go の道具が名前を閉じた集合に解けない起動を、どの関数の中の起動かで名指し、何を起動するかを書きます。
	Dynamic []dynamicDecl `json:"dynamic"`
	// Exclusions は、過大近似で導出に出るが、その道具とサブコマンドの起動では起動しない名前です。
	Exclusions []exclusionDecl `json:"exclusions"`
}

type commandDecl struct {
	From string `json:"from"`
}

type dynamicDecl struct {
	At     string `json:"at"`
	Runs   string `json:"runs"`
	Reason string `json:"reason"`
}

// exclusionDecl は、道具とサブコマンドの起動で、関数 At の中の起動の名前 Name を、過大近似として要求から外します。関数で
// 名指すので、同じ名前をほかの関数が起動するようになれば、除外に隠れない。
type exclusionDecl struct {
	Tool   string `json:"tool"`
	Sub    string `json:"sub"`
	Name   string `json:"name"`
	At     string `json:"at"`
	Reason string `json:"reason"`
}

var (
	commandName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
	miseSpec    = regexp.MustCompile(`^mise:[A-Za-z0-9:/._@-]+$`)
)

// readDecl は、宣言を厳密に読みます。未知の key・重複した key・空の項目・形の合わない値は落とします。
func readDecl(raw []byte) (*decl, error) {
	if err := noDuplicateKeys(raw); err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var d decl
	if err := dec.Decode(&d); err != nil {
		return nil, xerrors.Wrapf(errDecl, "%v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, xerrors.Wrapf(errDecl, "JSON の値の後ろに続きがあります")
	}
	if err := checkCommands(d.Commands); err != nil {
		return nil, err
	}
	if err := checkDynamic(d.Dynamic); err != nil {
		return nil, err
	}
	if err := checkExclusions(d.Exclusions); err != nil {
		return nil, err
	}
	return &d, nil
}

// checkCommands は、commands が空でなく、名前と from が読める形かを確かめます。
func checkCommands(commands map[string]commandDecl) error {
	if len(commands) == 0 {
		return xerrors.Wrapf(errDecl, "commands が空です")
	}
	for name, c := range commands {
		if !commandName.MatchString(name) {
			return xerrors.Wrapf(errDecl, "commands の名前 %q は読めません", name)
		}
		if c.From != fromRunner && c.From != fromGo && c.From != fromBuilt && !miseSpec.MatchString(c.From) {
			return xerrors.Wrapf(errDecl, "commands.%s.from %q は runner・go・built・mise:<指定> のどれでもありません", name, c.From)
		}
	}
	return nil
}

// checkDynamic は、dynamic の項目が at と reason を持ち、at が重複せず、runs が読める形かを確かめます。
func checkDynamic(dynamic []dynamicDecl) error {
	seenAt := map[string]bool{}
	for _, x := range dynamic {
		if x.At == "" || strings.TrimSpace(x.Reason) == "" {
			return xerrors.Wrapf(errDecl, "dynamic の項目に at か reason がありません: %+v", x)
		}
		if seenAt[x.At] {
			return xerrors.Wrapf(errDecl, "dynamic の at %q が重複しています", x.At)
		}
		seenAt[x.At] = true
		tool, isTool := strings.CutPrefix(x.Runs, runsTool)
		name, isName := strings.CutPrefix(x.Runs, runsName)
		known := x.Runs == runsSelf || x.Runs == runsMake || x.Runs == runsNPM || (isTool && tool != "") || (isName && name != "")
		if !known {
			return xerrors.Wrapf(errDecl, "dynamic.runs %q は tool:<道具>・name:<名前>・self・make・npm のどれでもありません", x.Runs)
		}
	}
	return nil
}

// checkExclusions は、exclusions の項目が tool・name・at・reason を持ち、重複しないかを確かめます。
func checkExclusions(exclusions []exclusionDecl) error {
	seenEx := map[string]bool{}
	for _, x := range exclusions {
		if x.Tool == "" || x.Name == "" || x.At == "" || strings.TrimSpace(x.Reason) == "" {
			return xerrors.Wrapf(errDecl, "exclusions の項目に tool・name・at・reason のどれかがありません: %+v", x)
		}
		k := x.Tool + " " + x.Sub + " " + x.Name + " " + x.At
		if seenEx[k] {
			return xerrors.Wrapf(errDecl, "exclusions の %s が重複しています", k)
		}
		seenEx[k] = true
	}
	return nil
}

// noDuplicateKeys は、JSON の object の重複した key を落とします（encoding/json は後の値で黙って上書きする）。
func noDuplicateKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return xerrors.Wrapf(errDecl, "%v", err)
		}
		d, ok := tok.(json.Delim)
		if !ok {
			return nil
		}
		switch d {
		case '{':
			seen := map[string]bool{}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return xerrors.Wrapf(errDecl, "%v", err)
				}
				k, _ := kt.(string)
				if seen[k] {
					return xerrors.Wrapf(errDecl, "key %q が重複しています", k)
				}
				seen[k] = true
				if err := walk(); err != nil {
					return err
				}
			}
		case '[':
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		}
		_, err = dec.Token()
		if err != nil {
			return xerrors.Wrapf(errDecl, "%v", err)
		}
		return nil
	}
	return walk()
}
