package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_validateEnvironment(t *testing.T) {
	t.Parallel()

	off := boolPtr(false)
	for name, c := range map[string]struct {
		in      environment
		wantErr error
	}{
		"deployment-identity の apply がデプロイブランチを許すなら通る": {environment{Name: "a-apply", DeployFrom: deployFromDeployBranch, CanAdminsBypass: off}, nil},
		"任意の名前が任意のブランチを許すなら通る":                         {environment{Name: "copilot", DeployFrom: deployFromAny, CanAdminsBypass: off}, nil},
		"未知の deploy_from は拒む":                          {environment{Name: "x", DeployFrom: "all", CanAdminsBypass: off}, errDeclaration},
		"env の名前でないものの deploy-branch は拒む":              {environment{Name: "copilot", DeployFrom: deployFromDeployBranch, CanAdminsBypass: off}, errDeclaration},
		"can_admins_bypass の省略は拒む":                     {environment{Name: "x", DeployFrom: deployFromAny}, errDeclaration},
		"plan がデプロイブランチだけを許すなら拒む":                      {environment{Name: "a-plan", DeployFrom: deployFromDeployBranch, CanAdminsBypass: off}, errDeclaration},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := validateEnvironment(c.in)
			if c.wantErr == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.wantErr)
		})
	}
}
