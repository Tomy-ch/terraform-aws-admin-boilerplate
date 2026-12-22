package main

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// gateMake は、promotion-lock の受付を走らせる make の入口。output の鍵の参照は、この入口を run する step の id で探す。
const gateMake = "make promotion-lock-gate"

// wfFile は、workflow のうち照合に使う欄。
type wfFile struct {
	RunName string           `yaml:"run-name"`
	Jobs    map[string]wfJob `yaml:"jobs"`
	text    string
}

type wfJob struct {
	Name  string   `yaml:"name"`
	Steps []wfStep `yaml:"steps"`
}

type wfStep struct {
	ID   string            `yaml:"id"`
	Uses string            `yaml:"uses"`
	Run  string            `yaml:"run"`
	With map[string]string `yaml:"with"`
}

// workflows は、merge の木の workflow をファイル名ごとに遅延して読む。読めなかったファイルは err を持つ。
type workflows struct {
	read  func(name string) (string, error)
	cache map[string]wfResult
}

type wfResult struct {
	f   wfFile
	err error
}

func workflowsAt(d deps, dir, merge string) *workflows {
	return &workflows{
		read: func(name string) (string, error) {
			b, err := d.git(dir, "show", merge+":.github/workflows/"+name)
			return string(b), err
		},
		cache: map[string]wfResult{},
	}
}

// get は、name の workflow を読みます。無いか YAML として読めなければ誤り。
func (w *workflows) get(name string) (wfFile, error) {
	if r, ok := w.cache[name]; ok {
		return r.f, r.err
	}
	var r wfResult
	text, err := w.read(name)
	if err != nil {
		r.err = xerrors.Wrapf(err, "merge の木に workflow %s がありません", name)
	} else if err := yaml.Unmarshal([]byte(text), &r.f); err != nil {
		r.err = xerrors.Wrapf(err, "merge の木の workflow %s を読めません", name)
	} else {
		r.f.text = text
	}
	w.cache[name] = r
	return r.f, r.err
}

// hasJob は、GitHub が job の一覧で返す名前（name が在ればそれ、無ければ id）が job の job を持つかを返します。
func (f wfFile) hasJob(job string) bool {
	for id, j := range f.Jobs {
		name := j.Name
		if name == "" {
			name = id
		}
		if name == job {
			return true
		}
	}
	return false
}

// contractReasons は、先頭の promotion-order と promotion-lock の contract を tipDir（先頭の宣言を置いた木）で起動し、
// その行を merge の木の workflow と照らします。
func contractReasons(d deps, tipDir string, bins map[string]string, wf *workflows) []string {
	var reasons []string
	for _, tool := range []string{"promotion-order", "promotion-lock"} {
		out, code, err := d.exec(bins[tool], tipDir, nil, "contract")
		switch {
		case err != nil:
			reasons = append(reasons, fmt.Sprintf("%s を起動できません: %v", tool, err))
			continue
		case code != 0 && lacksEntry(out):
			reasons = append(reasons, fmt.Sprintf("先頭の %s が contract の入口を持ちません。先に受付の名前の一覧の入口を、このデプロイブランチへ昇格してください", tool))
			continue
		case code != 0:
			reasons = append(reasons, fmt.Sprintf("先頭の %s contract が失敗しました: %s", tool, lastLines(out, 3)))
			continue
		}
		lines := contractLines(out, tool)
		if len(lines) == 0 {
			reasons = append(reasons, fmt.Sprintf("先頭の %s contract が契約の行を1つも出しません", tool))
			continue
		}
		check := lockReasons
		if tool == "promotion-order" {
			check = orderReasons
		}
		reasons = append(reasons, check(lines, wf)...)
	}
	return reasons
}

// contractLines は、out の `<tool>: contract ` で始まる行の残りを返します。
func contractLines(out, tool string) []string {
	prefix := tool + ": contract "
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(l, prefix); ok {
			lines = append(lines, rest)
		}
	}
	return lines
}

// orderReasons は、`<宛先> <先行> <workflow> <job>` の行ごとに、merge の木の workflow がその job を持つかを照らします。
func orderReasons(lines []string, wf *workflows) []string {
	var reasons []string
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) != 4 {
			reasons = append(reasons, fmt.Sprintf("promotion-order の契約の行 %q を読めません", l))
			continue
		}
		file, err := wf.get(f[2])
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("%s の先行 %s: %v", f[0], f[1], err))
			continue
		}
		if !file.hasJob(f[3]) {
			reasons = append(reasons, fmt.Sprintf("%s の先行 %s: merge の木の %s に、受付が探す job %s がありません", f[0], f[1], f[2], f[3]))
		}
	}
	return reasons
}

// lockReasons は、promotion-lock の `<種類> <workflow> <値>` の行を、merge の木の workflow と照らします。値は行の残り全体。
func lockReasons(lines []string, wf *workflows) []string {
	var reasons []string
	outputs := map[string][]string{}
	artifacts := map[string][2]string{} // workflow → {name の式, ファイル}
	for _, l := range lines {
		kind, rest, ok1 := strings.Cut(l, " ")
		file, value, ok2 := strings.Cut(rest, " ")
		if !ok1 || !ok2 || value == "" {
			reasons = append(reasons, fmt.Sprintf("promotion-lock の契約の行 %q を読めません", l))
			continue
		}
		f, err := wf.get(file)
		if err != nil {
			reasons = append(reasons, err.Error())
			continue
		}
		switch kind {
		case "job":
			if !f.hasJob(value) {
				reasons = append(reasons, fmt.Sprintf("merge の木の %s に、受付が探す job %s がありません", file, value))
			}
		case "run-name":
			if f.RunName != value {
				reasons = append(reasons, fmt.Sprintf("merge の木の %s の run-name %q が、受付が読む形 %q と違います", file, f.RunName, value))
			}
		case "artifact-name":
			a := artifacts[file]
			a[0] = value
			artifacts[file] = a
		case "artifact-file":
			a := artifacts[file]
			a[1] = value
			artifacts[file] = a
		case "output":
			outputs[file] = append(outputs[file], value)
		default:
			reasons = append(reasons, fmt.Sprintf("promotion-lock の契約の種類 %q を知りません", kind))
		}
	}
	for file, a := range artifacts {
		if a[0] == "" || a[1] == "" {
			reasons = append(reasons, fmt.Sprintf("promotion-lock の契約が、%s の artifact の名前とファイルの片方しか持ちません", file))
			continue
		}
		f, _ := wf.get(file)
		if !f.uploads(a[0], a[1]) {
			reasons = append(reasons, fmt.Sprintf("merge の木の %s に、name %q で %s を上げる upload の step がありません", file, a[0], a[1]))
		}
	}
	for file, keys := range outputs {
		f, _ := wf.get(file)
		reasons = append(reasons, f.outputReasons(file, keys)...)
	}
	return reasons
}

// uploads は、actions/upload-artifact の step が name の式で、file をパスの末尾に持つものを上げるかを返します。
func (f wfFile) uploads(name, file string) bool {
	for _, j := range f.Jobs {
		for _, s := range j.Steps {
			if strings.HasPrefix(s.Uses, "actions/upload-artifact@") && s.With["name"] == name && path.Base(s.With["path"]) == file {
				return true
			}
		}
	}
	return false
}

// outputReasons は、gateMake を run する step の id を探し、その step の output への参照の鍵が keys に在るかを照らします。
func (f wfFile) outputReasons(file string, keys []string) []string {
	var ids []string
	for _, j := range f.Jobs {
		for _, s := range j.Steps {
			if strings.Contains(s.Run, gateMake) && s.ID != "" {
				ids = append(ids, s.ID)
			}
		}
	}
	if len(ids) != 1 {
		return []string{fmt.Sprintf("merge の木の %s に、id を持って %s を run する step が %d 件です（1件を期待）", file, gateMake, len(ids))}
	}
	ref := regexp.MustCompile(`steps\.` + regexp.QuoteMeta(ids[0]) + `\.outputs\.([A-Za-z0-9_-]+)`)
	var reasons []string
	for _, m := range ref.FindAllStringSubmatch(f.text, -1) {
		if !slices.Contains(keys, m[1]) {
			reasons = append(reasons, fmt.Sprintf("merge の木の %s が、受付の書かない output %s を読みます", file, m[1]))
		}
	}
	return reasons
}
