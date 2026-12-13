package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// live-permissions は、管理アカウントへの昇格の required の plan の中で、先行する apply（直列化の promotion-lock が
// 名指したもの）の版の木の表の全行を、5つの CI の role に実際に付いている本文で評価する（deployment-identity/ADR-0201
// 決定26）。plan は、その版の木の identity root を plan の role で plan したもので、CI の policy と付与に変更があれば、
// 実際の本文と付与が版の宣言と違うので落とす。

var (
	errLiveInput = xerrors.New("先行する apply の版の plan か、promotion-lock の値を読めません")
	errLiveDrift = xerrors.New("先行する apply の版の plan に、CI の policy か付与の変更があります")
)

var (
	runIDPattern   = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	headSHAPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

type liveOptions struct {
	plan       string
	project    string
	region     string
	runID      string
	runAttempt string
	headSHA    string
	detail     string
}

func parseLiveArgs(args []string) (liveOptions, error) {
	fs := flag.NewFlagSet("live-permissions", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var o liveOptions

	fs.StringVar(&o.plan, "plan", "", "")
	fs.StringVar(&o.project, "project", "", "")
	fs.StringVar(&o.region, "region", "", "")
	fs.StringVar(&o.runID, "run-id", "", "")
	fs.StringVar(&o.runAttempt, "run-attempt", "", "")
	fs.StringVar(&o.headSHA, "head-sha", "", "")
	fs.StringVar(&o.detail, "detail", "", "")

	if err := fs.Parse(args); err != nil {
		return liveOptions{}, xerrors.Wrap(errUsage, err.Error())
	}

	if fs.NArg() != 0 || o.plan == "" || o.project == "" || o.region == "" {
		return liveOptions{}, errUsage
	}

	if !runIDPattern.MatchString(o.runID) || !runIDPattern.MatchString(o.runAttempt) || !headSHAPattern.MatchString(o.headSHA) {
		return liveOptions{}, xerrors.Wrap(errLiveInput, "-run-id・-run-attempt は正の整数、-head-sha は40桁の16進")
	}

	return o, nil
}

// noChangeActions は、CI の policy と付与に許す plan の actions。
var noChangeActions = [][]string{{"no-op"}, {"read"}}

// ciPolicyDrift は、plan のうち、CI の role の inline policy・付与と、CI の customer managed policy（名前が
// <project>-admin-ci- で始まる）の、no-op・read でない変更の address と actions。
func ciPolicyDrift(changes []planChange, n names) []string {
	roles := make([]string, 0, len(n.ciRoles()))
	for _, r := range n.ciRoles() {
		roles = append(roles, n.roleName(r))
	}

	prefix := n.project + "-admin-ci-"

	var out []string

	for _, c := range changes {
		var relevant bool

		switch c.typ {
		case typeRolePolicy:
			relevant = slices.Contains(roles, c.owner("role"))
		case typeRolePolicies, typeRoleAttachments:
			relevant = slices.Contains(roles, c.owner("role_name"))
		case typeRoleAttachment:
			relevant = slices.Contains(roles, c.owner("role"))
		case typeManagedPolicy:
			relevant = strings.HasPrefix(c.owner("name"), prefix)
		}

		if relevant && !slices.ContainsFunc(noChangeActions, func(a []string) bool { return slices.Equal(a, c.actions) }) {
			out = append(out, c.address+" "+strings.Join(c.actions, ","))
		}
	}

	return out
}

// liveDocuments は、CI の role ごとの、実際に付いている本文と managed policy の名前。読めないか本文が無ければ、その role は
// 決められない（unresolved）。
func liveDocuments(q *query, n names) (map[string]rolePolicies, error) {
	out := map[string]rolePolicies{}

	for _, role := range n.ciRoles() {
		roleName := n.roleName(role)

		docs, reason, err := liveRoleDocuments(q, roleName)
		if err != nil {
			return nil, err
		}

		if reason != "" {
			out[role] = rolePolicies{unresolved: "実際の本文を読めない: " + reason}

			continue
		}

		if len(docs) == 0 {
			out[role] = rolePolicies{unresolved: "実際の本文が1つも無い"}

			continue
		}

		managed, reason, err := attachedNames(q, roleName)
		if err != nil {
			return nil, err
		}

		if reason != "" {
			out[role] = rolePolicies{unresolved: "付いている managed policy を読めない: " + reason}

			continue
		}

		out[role] = rolePolicies{docs: docs, managed: managed}
	}

	return out, nil
}

// reportDrift は、版の plan の CI の policy と付与の変更を NG の行に出し、1件でもあれば errMismatch と errLiveDrift。
func reportDrift(out io.Writer, changes []planChange, n names) error {
	if drift := ciPolicyDrift(changes, n); len(drift) > 0 {
		for _, l := range drift {
			fmt.Fprintln(out, "NG  "+l)
		}

		return errors.Join(errMismatch, xerrors.Wrapf(errLiveDrift, "%d 件", len(drift)))
	}

	fmt.Fprintln(out, "# 版の plan に、CI の policy と付与の変更は無い")

	return nil
}

// liveDriftOptions は live-drift の引数。
type liveDriftOptions struct {
	plan    string
	project string
	region  string
}

func parseLiveDriftArgs(args []string) (liveDriftOptions, error) {
	fs := flag.NewFlagSet("live-drift", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var o liveDriftOptions

	fs.StringVar(&o.plan, "plan", "", "")
	fs.StringVar(&o.project, "project", "", "")
	fs.StringVar(&o.region, "region", "", "")

	if err := fs.Parse(args); err != nil {
		return liveDriftOptions{}, xerrors.Wrap(errUsage, err.Error())
	}

	if fs.NArg() != 0 || o.plan == "" || o.project == "" || o.region == "" {
		return liveDriftOptions{}, errUsage
	}

	return o, nil
}

// checkLiveDrift は live-drift です。導入前の版（評価器も構造の宣言も持たない版）を、その版自身の plan-permissions で
// 評価する前に、版の plan に CI の policy と付与の変更が無いことだけを確かめる（deployment-identity/ADR-0201 決定26 の5）。
// AWS は呼ばない。
func checkLiveDrift(o liveDriftOptions, out io.Writer, d deps) error {
	raw, err := d.readFile(o.plan)
	if err != nil {
		return xerrors.Wrap(errLiveInput, o.plan)
	}

	changes, err := readPlanChanges(raw)
	if err != nil {
		return err
	}

	return reportDrift(out, changes, newNames(verifyOptions{project: o.project, region: o.region}, ""))
}

func checkLivePermissions(o liveOptions, out io.Writer, d deps) (err error) {
	profile, err := awsProfile(d.getenv)
	if err != nil {
		return err
	}

	raw, err := d.readFile(o.plan)
	if err != nil {
		return xerrors.Wrap(errLiveInput, o.plan)
	}

	changes, err := readPlanChanges(raw)
	if err != nil {
		return err
	}

	q := newQuery(d.aws, o.region)
	q.terse = true
	q.detail = &bytes.Buffer{}

	defer func() {
		if o.detail == "" || q.detail.Len() == 0 {
			return
		}

		if d.writeFile(o.detail, q.detail.Bytes(), 0o600) != nil {
			err = errors.Join(err, errPlanPermDetail)
		}
	}()

	r, err := q.call("text", "sts", "get-caller-identity", "--query", "Account")
	if err != nil {
		return err
	}

	if r.failed() {
		return xerrors.Wrapf(errNoAccount, "sts get-caller-identity が失敗: %s", q.failure(r.stderr))
	}

	account := strings.TrimSpace(string(r.stdout))
	if !accountID.MatchString(account) {
		return xerrors.Wrap(errNoAccount, "sts get-caller-identity の Account が12桁の数字ではない")
	}

	n := newNames(verifyOptions{project: o.project, region: o.region}, account)

	fmt.Fprintf(out, "# live-permissions（profile: %s、region: %s）\n", profile, o.region)
	fmt.Fprintf(out, "# 先行する apply: run %s の試行 %s（版 %s）\n", o.runID, o.runAttempt, o.headSHA)

	if err := reportDrift(out, changes, n); err != nil {
		return err
	}

	policies, err := liveDocuments(q, n)
	if err != nil {
		return err
	}

	if !slices.ContainsFunc(n.ciRoles(), func(role string) bool { return policies[role].unresolved == "" }) {
		var reasons []string
		for _, role := range n.ciRoles() {
			reasons = append(reasons, role+": "+policies[role].unresolved)
		}

		return xerrors.Wrap(errPlanPermNoDocs, strings.Join(reasons, "; "))
	}

	sk, skReason, err := keyARN(q, n.keyAlias)
	if err != nil {
		return err
	}

	if skReason != "" {
		sk = "arn:aws:kms:" + n.region + ":" + n.account + ":key/unknown"
	}

	if err := runCanary(q, n, stackInstanceRows(n, otherRegion(n))); err != nil {
		return err
	}

	fmt.Fprintln(out, "# 評価器の確認: 落ちるべき文書が NG になった")

	icPlanned := identityCenterPlanned(changes)

	ic := unreadInstance
	if planGates(n, policies, icPlanned)[gateIdentityCenter].state == gateAttached {
		if ic, err = identityCenterInstance(q); err != nil {
			return err
		}
	}

	return runPlanChecks(q, out, planPermissionGroups(n, policies, icPlanned, sk, skReason, ic))
}
