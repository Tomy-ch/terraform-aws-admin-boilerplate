package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"scripts/lib/egressdecl"
	"scripts/lib/xerrors"
)

var (
	errNoRoots         = xerrors.New("SSOT に root が 1 件もありません")
	errRootNoJobs      = xerrors.New("SSOT の root が実行するジョブを持ちません")
	errRootNoTerraform = xerrors.New("SSOT の root が名指すジョブのどれも、その root で Terraform を実行しません")
	errEndpointMissing = xerrors.New("型が呼ぶ宛先が、root を実行するジョブの許可リストにありません")
	errTypeOrphan      = xerrors.New("SSOT に、どの root の型にも当たらない type があります")
	errJobNoRoot       = xerrors.New("type の宛先を許すジョブが、どの root にも名指されていません")
	errHostUnplaced    = xerrors.New("type の宛先の region に、どの root もその type を置きません")
)

// checkEndpoints は各 root が module を辿って使う resource / data source の型を集め、その root で型が呼ぶ宛先が、
// その root で Terraform を実行するジョブ（ran が plan / apply / lock を残す入口を呼ぶと言うジョブ）の許可リストに
// あることを確かめる。呼ぶ宛先の決め方は egressdecl の RootHosts が持つ。lock の解除の入口だけを呼ぶジョブには型の宛先を求めない。
// 欠けたときの症状は .github/workflows/README.md の「ランナーの封じ込め」節が持つ。
func (s *ssot) checkEndpoints(repo string, ran map[string]egressdecl.RootRuns) error {
	if len(s.Roots()) == 0 {
		return errNoRoots
	}
	used := map[string]bool{}
	called := map[string]bool{}
	for _, name := range s.Roots() {
		if err := s.checkRootEndpoints(repo, name, ran, used, called); err != nil {
			return err
		}
	}
	if err := s.requireHostsPlaced(used, called); err != nil {
		return err
	}
	if err := s.requireTypesUsed(used); err != nil {
		return err
	}
	return s.requireRoots(ran)
}

// checkRootEndpoints は root name で型が呼ぶ宛先が、その root で Terraform を実行するジョブの許可リストにあることを確かめ、
// 突き合わせた type の接頭辞を used へ、「接頭辞 宛先」を called へ書き足す。
func (s *ssot) checkRootEndpoints(repo, name string, ran map[string]egressdecl.RootRuns, used, called map[string]bool) error {
	jobs := s.RootJobs(name)
	if len(jobs) == 0 {
		return xerrors.Wrap(errRootNoJobs, name)
	}
	runners := slices.DeleteFunc(jobs, func(key string) bool { return !ran[key][name] })
	if len(runners) == 0 {
		return xerrors.Wrap(errRootNoTerraform, name)
	}
	hosts, err := s.RootHosts(repo, name)
	if err != nil {
		return err
	}
	for _, prefix := range slices.Sorted(maps.Keys(hosts)) {
		used[prefix] = true
		if err := s.requireHosts(runners, hosts[prefix]); err != nil {
			return xerrors.Wrap(err, fmt.Sprintf("root %s: %s", name, prefix))
		}
		for _, h := range hosts[prefix] {
			called[prefix+" "+h] = true
		}
	}
	return nil
}

// requireHostsPlaced は、どれかの root が使う type の宛先のうち、どの root も呼ばないものが SSOT に残っていないことを見る。
func (s *ssot) requireHostsPlaced(used, called map[string]bool) error {
	for _, name := range s.Types() {
		for _, h := range s.TypeHosts(name) {
			if used[name] && !called[name+" "+h] {
				return xerrors.Wrap(errHostUnplaced, fmt.Sprintf("%s: %s（%s の該当の宛先を削除してください）", name, h, ssotFile))
			}
		}
	}
	return nil
}

// requireTypesUsed は、SSOT の type がどれも used に在る（どれかの root の型に当たる）ことを見る。
func (s *ssot) requireTypesUsed(used map[string]bool) error {
	var orphans []string
	for _, name := range s.Types() {
		if !used[name] {
			orphans = append(orphans, name)
		}
	}
	if len(orphans) > 0 {
		return xerrors.Wrap(errTypeOrphan, strings.Join(orphans, ", ")+"（"+ssotFile+" の該当エントリを削除してください）")
	}
	return nil
}

// requireRoots は、いずれかの type の宛先を許すジョブが、どれかの root に名指されていることを見る。
// root の宣言だけを起点にすると、宣言し忘れた root を実行するジョブは突き合わせを受けずに通る。root に触れない
// 入口だけを呼ぶジョブ（egressdecl.CheckCIRoots の空の RootRuns）は除く —— Terraform を実行せず、AWS は入口の道具が SDK で呼ぶ。
func (s *ssot) requireRoots(ran map[string]egressdecl.RootRuns) error {
	named := map[string]bool{}
	for _, name := range s.Roots() {
		for _, key := range s.RootJobs(name) {
			named[key] = true
		}
	}
	types := s.Types()
	typeHosts := make([]string, 0, len(types))
	for _, name := range types {
		typeHosts = append(typeHosts, s.TypeHosts(name)...)
	}
	for _, key := range s.Jobs() {
		if r, ok := ran[key]; named[key] || (ok && len(r) == 0) {
			continue
		}
		hosts, _, err := s.Allowed(key)
		if err != nil {
			return err
		}
		if i := slices.IndexFunc(typeHosts, func(h string) bool { return egressdecl.Covers(hosts, h) }); i >= 0 {
			return xerrors.Wrap(errJobNoRoot, fmt.Sprintf("%s は %s を許します（%s の root の jobs へ追加してください）", key, typeHosts[i], ssotFile))
		}
	}
	return nil
}

// requireHosts は hosts が jobs のどれの許可リストにもあることを見る。audit のジョブは遮断しないので見ない。
func (s *ssot) requireHosts(jobs, hosts []string) error {
	for _, key := range jobs {
		allowed, audit, err := s.Allowed(key)
		if err != nil {
			return err
		}
		if audit {
			continue
		}
		for _, h := range hosts {
			if !egressdecl.Covers(allowed, h) {
				return xerrors.Wrap(errEndpointMissing, fmt.Sprintf("%s → %s（%s のクラスか extra へ追加してください）", h, key, ssotFile))
			}
		}
	}
	return nil
}
