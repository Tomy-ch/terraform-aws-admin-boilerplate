package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	accountIDsDescription = "Member account IDs by env (JSON), shared read-only to the organization through AWS RAM."
	accountIDsTier        = "Advanced"
	accountIDsType        = "String"
	accountIDsDataType    = "text"
)

var errAccountIDsDiffer = xerrors.New("アカウントの ID の一覧の parameter が既に在り、宣言の形か組んだ値と違います。上書きしません")

type accountIDsState struct {
	value       string
	typ         string
	dataType    string
	tier        string
	description string
}

func (s accountIDsState) matches(value string) bool {
	return s == accountIDsState{
		value: value, typ: accountIDsType, dataType: accountIDsDataType,
		tier: accountIDsTier, description: accountIDsDescription,
	}
}

// readAccountIDsState: get-parameter は tier と説明を返さないので、名前を限った describe-parameters で補う。
func readAccountIDsState(c *client, name string) (accountIDsState, bool, error) {
	var got struct {
		Parameter struct {
			Value    string `json:"Value"`
			Type     string `json:"Type"`
			DataType string `json:"DataType"`
		} `json:"Parameter"`
	}

	found, err := c.readOptional("ParameterNotFound", &got, "ssm", "get-parameter", "--name", name)
	if err != nil || !found {
		return accountIDsState{}, found, err
	}

	var desc struct {
		Parameters []struct {
			Name        string `json:"Name"`
			Tier        string `json:"Tier"`
			Description string `json:"Description"`
		} `json:"Parameters"`
	}

	if err := c.read(&desc, "ssm", "describe-parameters", "--parameter-filters", "Key=Name,Option=Equals,Values="+name); err != nil {
		return accountIDsState{}, true, err
	}

	if len(desc.Parameters) != 1 || desc.Parameters[0].Name != name {
		return accountIDsState{}, true, xerrors.Wrap(errAWSResponse, "ssm describe-parameters: "+name+" がちょうど1つ返りません")
	}

	return accountIDsState{
		value: got.Parameter.Value, typ: got.Parameter.Type, dataType: got.Parameter.DataType,
		tier: desc.Parameters[0].Tier, description: desc.Parameters[0].Description,
	}, true, nil
}

// resolveMemberAccountIDs: accountNamed は閉鎖済みの同名だけでも返すので使わず、ACTIVE の候補だけを数える。
func resolveMemberAccountIDs(c *client, project string, org organization) (map[string]string, error) {
	ids := map[string]string{}

	for _, m := range org.members {
		ou, err := resolveOU(c, m.ouPath)
		if err != nil {
			return nil, err
		}

		under, err := listAccountsForParent(c, ou)
		if err != nil {
			return nil, err
		}

		name := accountName(project, m.env)

		var active []string

		for _, a := range under {
			if a.Name == name && a.State == "ACTIVE" {
				active = append(active, a.ID)
			}
		}

		if len(active) != 1 {
			return nil, xerrors.Wrap(errPrecondition, fmt.Sprintf("%s の直下に ACTIVE の %s が %d 個在ります（ちょうど1つのときだけ置き直します）", strings.Join(m.ouPath, "/"), name, len(active)))
		}

		if !accountID.MatchString(active[0]) {
			return nil, xerrors.Wrap(errAWSResponse, name+" の ID が12桁ではありません")
		}

		ids[m.env] = active[0]
	}

	return ids, nil
}

// restoreAccountIDs は、消えたアカウントの ID の一覧の parameter を宣言と同じ形で置き直す。RAM の共有は書かない ——
// 置き直した後の管理アカウントの identity root の apply がそろえる（repository-wide/ADR-0605 決定11）。
func restoreAccountIDs(o options, c *client, t *terminal, org organization) error {
	name := "/" + o.project + accountIDsParameter

	ids, err := resolveMemberAccountIDs(c, o.project, org)
	if err != nil {
		return err
	}

	// json.Marshal は map を鍵の順に、空白なしで書く。Terraform の jsonencode と同じ形である。
	b, err := json.Marshal(ids)
	if err != nil {
		return err
	}

	value := string(b)

	current, found, err := readAccountIDsState(c, name)
	if err != nil {
		return err
	}

	if found {
		if current.matches(value) {
			fmt.Fprintf(t.out, "✅ %s は宣言どおりに在ります。書き込みません\n", name)

			return nil
		}

		return xerrors.Wrap(errAccountIDsDiffer, name)
	}

	fmt.Fprintf(t.out, "# %s を置き直します（%s・%s。RAM の共有は、この後の管理アカウントの identity root の apply がそろえます）\n", name, accountIDsType, accountIDsTier)

	for _, env := range slices.Sorted(maps.Keys(ids)) {
		fmt.Fprintf(t.out, "  + %s: %s\n", env, ids[env])
	}

	if err := t.confirm(o.project); err != nil {
		return err
	}

	// 読んだ後に別の実行が置いていれば、--overwrite が無いので AWS が拒む。
	if err := c.write("ssm", "put-parameter", "--name", name, "--type", accountIDsType, "--tier", accountIDsTier,
		"--data-type", accountIDsDataType, "--description", accountIDsDescription, "--value", value); err != nil {
		return err
	}

	got, found, err := readAccountIDsState(c, name)
	if err != nil {
		return err
	}

	if !found || !got.matches(value) {
		return xerrors.Wrap(errVerify, name)
	}

	fmt.Fprintf(t.out, "✅ %s を置き、読み直して宣言どおりであることを確かめました。続けて管理アカウントの identity root を apply します（docs/setup/organization-baseline.md）\n", name)

	return nil
}
