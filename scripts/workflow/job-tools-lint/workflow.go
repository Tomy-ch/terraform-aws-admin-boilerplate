package main

import (
	"bytes"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/workflow"
	"scripts/lib/xerrors"
)

var (
	errRead     = xerrors.New("workflow を読めません")
	errMismatch = xerrors.New("workflow の構造の読みと字面の走査が食い違います")
)

// wfJob は、workflow の1つの job です。Uses は reusable workflow の呼び出し（step を持たない）です。
type wfJob struct {
	File  string
	ID    string
	Line  int
	Uses  string
	Env   map[string]string
	Steps []wfStep
}

// wfStep は、job の1つの step です。Line は step の mapping の先頭の行、RunLine は run: の値の行です。
type wfStep struct {
	Line            int
	Uses            string
	With            map[string]string
	Run             string
	RunLine         int
	RunBlock        bool
	Env             map[string]string
	If              string
	ContinueOnError string
}

// wfFile は、1つの workflow の、workflow の env と job です。
type wfFile struct {
	Path string
	Env  map[string]string
	Jobs []wfJob
}

// readWorkflow は、path の workflow を構造として読みます。複数の文書・アンカー・エイリアス・マージキー・重複した key は、
// 検査が読む値と GitHub が読む値を食い違わせうるので読めないとします。読んだ step を、字面の走査（lib/workflow）の
// step と job ごとに照らし、1つでも取り損ねていれば errMismatch を返します（ADR-0702 決定15）。
func readWorkflow(path string, raw []byte) (wfFile, error) {
	root, err := decodeStrict(path, raw)
	if err != nil {
		return wfFile{}, err
	}
	f := wfFile{Path: path}
	if env := lookup(root, "env"); env != nil {
		if f.Env, err = scalarMap(path, "env", env); err != nil {
			return wfFile{}, err
		}
	}
	jobs := lookup(root, "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode {
		return wfFile{}, xerrors.Wrapf(errRead, "%s: jobs が mapping ではありません", path)
	}
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		j, err := readJob(path, jobs.Content[i], jobs.Content[i+1])
		if err != nil {
			return wfFile{}, err
		}
		f.Jobs = append(f.Jobs, j)
	}
	if len(f.Jobs) == 0 {
		return wfFile{}, xerrors.Wrapf(errRead, "%s: job が1つもありません", path)
	}
	if err := crossCheck(path, string(raw), f); err != nil {
		return wfFile{}, err
	}
	return f, nil
}

func readJob(path string, key, body *yaml.Node) (wfJob, error) {
	j := wfJob{File: path, ID: key.Value, Line: key.Line}
	if body.Kind != yaml.MappingNode {
		return wfJob{}, xerrors.Wrapf(errRead, "%s:%d: job %s が mapping ではありません", path, key.Line, key.Value)
	}
	var err error
	if u := lookup(body, "uses"); u != nil {
		j.Uses = u.Value
	}
	if env := lookup(body, "env"); env != nil {
		if j.Env, err = scalarMap(path, "env", env); err != nil {
			return wfJob{}, err
		}
	}
	steps := lookup(body, "steps")
	if steps == nil {
		if j.Uses == "" {
			return wfJob{}, xerrors.Wrapf(errRead, "%s:%d: job %s が steps も uses も持ちません", path, key.Line, key.Value)
		}
		return j, nil
	}
	if steps.Kind != yaml.SequenceNode {
		return wfJob{}, xerrors.Wrapf(errRead, "%s:%d: job %s の steps が列ではありません", path, steps.Line, key.Value)
	}
	for _, s := range steps.Content {
		st, err := readStep(path, s)
		if err != nil {
			return wfJob{}, err
		}
		j.Steps = append(j.Steps, st)
	}
	return j, nil
}

func readStep(path string, n *yaml.Node) (wfStep, error) {
	if n.Kind != yaml.MappingNode {
		return wfStep{}, xerrors.Wrapf(errRead, "%s:%d: step が mapping ではありません", path, n.Line)
	}
	s := wfStep{Line: n.Line}
	var err error
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch k.Value {
		case "uses":
			s.Uses = v.Value
		case "run":
			if v.Kind != yaml.ScalarNode {
				return wfStep{}, xerrors.Wrapf(errRead, "%s:%d: run が scalar ではありません", path, v.Line)
			}
			s.Run, s.RunLine = v.Value, v.Line
			s.RunBlock = v.Style == yaml.LiteralStyle || v.Style == yaml.FoldedStyle
		case "with":
			if s.With, err = scalarMap(path, "with", v); err != nil {
				return wfStep{}, err
			}
		case "env":
			if s.Env, err = scalarMap(path, "env", v); err != nil {
				return wfStep{}, err
			}
		case "if":
			s.If = v.Value
		case "continue-on-error":
			s.ContinueOnError = v.Value
		}
	}
	return s, nil
}

// crossCheck は、構造で読んだ job と step を、字面の走査（lib/workflow）の job と step に照らします。単位は job の id と、
// その job の step の先頭の行と、run: を持つ step の集合です。
func crossCheck(path, source string, f wfFile) error {
	split := workflow.SplitJobs(source)
	if !split.Found {
		return xerrors.Wrapf(errMismatch, "%s: 字面の走査が jobs: を見つけません", path)
	}
	text := map[string]workflow.Job{}
	for _, j := range split.Jobs {
		text[j.ID] = j
	}
	if len(text) != len(f.Jobs) {
		return xerrors.Wrapf(errMismatch, "%s: job の数が違います（構造 %d、字面 %d）", path, len(f.Jobs), len(text))
	}
	for _, j := range f.Jobs {
		tj, ok := text[j.ID]
		if !ok {
			return xerrors.Wrapf(errMismatch, "%s:%d: job %s を字面の走査が見つけません", path, j.Line, j.ID)
		}
		if err := crossCheckSteps(path, j, tj); err != nil {
			return err
		}
	}
	return nil
}

// crossCheckSteps は、構造で読んだ job j の step を、字面の走査の同じ job tj の step に、数・先頭の行・run: の有無で照らします。
func crossCheckSteps(path string, j wfJob, tj workflow.Job) error {
	ts := workflow.SplitSteps(tj)
	if len(ts) != len(j.Steps) {
		return xerrors.Wrapf(errMismatch, "%s:%d: job %s の step の数が違います（構造 %d、字面 %d）", path, j.Line, j.ID, len(j.Steps), len(ts))
	}
	for i, s := range j.Steps {
		if ts[i].Number != s.Line {
			return xerrors.Wrapf(errMismatch, "%s:%d: job %s の %d 番目の step の行が違います（字面 %d）", path, s.Line, j.ID, i+1, ts[i].Number)
		}
		if textHasRun(ts[i]) != (s.RunLine > 0) {
			return xerrors.Wrapf(errMismatch, "%s:%d: job %s の step の run: の有無が、構造と字面で違います", path, s.Line, j.ID)
		}
	}
	return nil
}

// textHasRun は、字面の step が、step の直下の桁に run: の key を持つかを返します。
func textHasRun(s workflow.Step) bool {
	for i, l := range s.Lines {
		t := l.Text
		if i == 0 {
			t = strings.Replace(t, "- ", "  ", 1)
		}
		if strings.HasPrefix(t, strings.Repeat(" ", 8)+"run:") {
			return true
		}
	}
	return false
}

// decodeStrict は、raw を1つの YAML の mapping として読みます。
func decodeStrict(path string, raw []byte) (*yaml.Node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, xerrors.Wrapf(errRead, pathErrFormat, path, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, xerrors.Wrapf(errRead, "%s: YAML の文書が2つ以上あります", path)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, xerrors.Wrapf(errRead, "%s: mapping として読めません", path)
	}
	if line, why := badNode(doc.Content[0]); line > 0 {
		return nil, xerrors.Wrapf(errRead, "%s:%d: %s", path, line, why)
	}
	return doc.Content[0], nil
}

// badNode は、アンカー・エイリアス・マージキー・mapping の重複した key を持つ最初のノードの行と理由を返します。
func badNode(n *yaml.Node) (int, string) {
	if n.Kind == yaml.AliasNode || n.Anchor != "" || (n.Kind == yaml.ScalarNode && n.Tag == "!!merge") {
		return n.Line, "アンカー・エイリアス・マージキーは使えません"
	}
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i].Value
			if seen[k] {
				return n.Content[i].Line, "key " + strconv.Quote(k) + " が重複しています"
			}
			seen[k] = true
		}
	}
	for _, c := range n.Content {
		if line, why := badNode(c); line > 0 {
			return line, why
		}
	}
	return 0, ""
}

func lookup(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// scalarMap は、値がすべて scalar の mapping を写します。そうでなければ読めないとします。
func scalarMap(path, what string, m *yaml.Node) (map[string]string, error) {
	if m.Kind != yaml.MappingNode {
		return nil, xerrors.Wrapf(errRead, "%s:%d: %s が mapping ではありません", filepath.ToSlash(path), m.Line, what)
	}
	out := map[string]string{}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i+1].Kind != yaml.ScalarNode {
			return nil, xerrors.Wrapf(errRead, "%s:%d: %s の %s が scalar ではありません", filepath.ToSlash(path), m.Content[i].Line, what, m.Content[i].Value)
		}
		out[m.Content[i].Value] = m.Content[i+1].Value
	}
	return out, nil
}
