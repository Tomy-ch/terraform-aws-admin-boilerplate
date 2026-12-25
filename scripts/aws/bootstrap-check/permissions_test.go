package main

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// permissions の desc を、表と独立に書いたもの（ADR-0702 決定15）。$ で始まる記号は permExpand が展開する。
// permExpand は引数の順に照合するので、長い記号を先に置く。
var (
	permS3Descs = []string{
		"plan $b: 16 件が allowed",
		"apply-identity $b: 18 件が allowed",
		"apply-identity $key: 1 件が allowed",
		"apply-identity $role/plan: 2 件が allowed",
		"plan $pb: 16 件が allowed",
		"plan $pb/pr/1/x: 1 件が allowed",
		"apply-identity $pb: 17 件が allowed",
		"apply-identity $pb/apply/1/x: 1 件が allowed",
		"plan $ab: 17 件が allowed",
		"apply-identity $ab: 20 件が allowed",
		"apply-identity $ab: 1 件が implicitDeny",
		"plan $ab: 2 件が implicitDeny",
		"apply $b: 2 件が allowed",
		"plan $key: 1 件が implicitDeny",
		"plan $role/plan: 1 件が implicitDeny",
		"plan *: 1 件が allowed",
		"plan $pb/pr/1/x: 2 件が implicitDeny",
		"plan $pb/x: 1 件が implicitDeny",
		"apply-identity $pb/pr/1/x: 2 件が implicitDeny",
		"apply-identity $pb/apply/1/x: 2 件が implicitDeny",
		"apply $role/apply-identity: 3 件が explicitDeny",
		"apply $b: 5 件が explicitDeny",
		"apply $key: 2 件が explicitDeny",
		"apply $pb: 3 件が explicitDeny",
		"apply $pb/pr/1/x: 2 件が explicitDeny",
		"apply $ab/apply/x: 1 件が allowed",
		"apply $ab/x: 1 件が implicitDeny",
		"apply $ab/x: 4 件が explicitDeny",
		"apply $ab: 5 件が explicitDeny",
	}
	permKeyDescs = []string{
		"apply-identity $sk: 6 件が allowed",
		"apply-identity *: 1 件が allowed",
		"plan $sk: 4 件が allowed",
		"plan *: 1 件が allowed",
		"apply *: 1 件が allowed",
		"apply-identity *: 1 件が implicitDeny",
		"apply-identity arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-admin-x: 1 件が implicitDeny",
		"apply-identity $sk: 8 件が implicitDeny",
		"apply-identity $other: 2 件が implicitDeny",
		"plan $sk: 3 件が implicitDeny",
		"plan $other: 1 件が implicitDeny",
		"apply $sk: 2 件が implicitDeny",
		"apply $sk: 21 件が explicitDeny",
		"apply-identity * [kms:BypassPolicyLockoutSafetyCheck=true]: 2 件が explicitDeny",
	}
	// governance-4 が付いている構成でだけ評価する行（deployment-identity/ADR-0201 決定3・4）。
	permKeyPropertyGatedDescs = []string{
		"apply-identity * [kms:KeySpec=SYMMETRIC_DEFAULT; kms:KeyUsage=ENCRYPT_DECRYPT; kms:KeyOrigin=AWS_KMS; kms:MultiRegion=false; kms:BypassPolicyLockoutSafetyCheck=false]: 1 件が allowed",
		"apply-identity * [kms:KeySpec=RSA_2048; kms:KeyUsage=SIGN_VERIFY; kms:KeyOrigin=AWS_KMS; kms:MultiRegion=false; kms:BypassPolicyLockoutSafetyCheck=false]: 1 件が implicitDeny",
	}
	// governance-4 が付いていない構成でだけ評価する行（deployment-identity/ADR-0201 決定3・4）。
	permKeyPropertyDescs = []string{
		"apply-identity * [kms:KeySpec=SYMMETRIC_DEFAULT; kms:KeyUsage=ENCRYPT_DECRYPT; kms:KeyOrigin=AWS_KMS; kms:MultiRegion=false; kms:BypassPolicyLockoutSafetyCheck=false]: 1 件が implicitDeny",
		"apply-identity $other [kms:KeySpec=SYMMETRIC_DEFAULT; kms:KeyUsage=ENCRYPT_DECRYPT; kms:KeyOrigin=AWS_KMS; kms:MultiRegion=false; kms:BypassPolicyLockoutSafetyCheck=false]: 4 件が implicitDeny",
	}
	permGovernanceDescs = []string{
		"apply-identity $policy/apply-identity-governance: 7 件が allowed",
		"apply-identity $iam:policy/other: 3 件が implicitDeny",
		"apply-identity $role/apply-identity [iam:PolicyARN=$policy/apply-identity-governance]: 1 件が allowed",
		"apply-identity $role/apply-identity [iam:PolicyARN=arn:aws:iam::aws:policy/AdministratorAccess]: 1 件が implicitDeny",
		"apply-identity $policy/apply-identity-manage: 7 件が allowed",
		"apply-identity $role/apply-identity [iam:PolicyARN=$policy/apply-identity-manage]: 1 件が allowed",
		"apply-identity $role/apply [iam:PolicyARN=$policy/apply-identity-manage]: 1 件が implicitDeny",
		"plan $policy/apply-identity-manage: 2 件が allowed",
		"apply $policy/apply-identity-manage: 1 件が explicitDeny",
		"apply-identity $policy/apply-identity-members: 7 件が allowed",
		"apply-identity $role/apply-identity [iam:PolicyARN=$policy/apply-identity-members]: 1 件が allowed",
		"plan $policy/apply-identity-members: 2 件が allowed",
		"apply $policy/apply-identity-members: 1 件が explicitDeny",
		"plan $oaar: 1 件が implicitDeny",
		"apply $oaar: 1 件が implicitDeny",
		"plan *: 6 件が allowed",
		"apply-identity *: 1 件が allowed",
		"plan $policy/apply-identity-governance: 2 件が allowed",
		"plan *: 2 件が implicitDeny",
		"apply *: 11 件が explicitDeny",
		"apply *: 4 件が implicitDeny",
		"apply-identity $role/apply-identity [iam:PolicyARN=$policy/apply-identity-governance-3]: 1 件が allowed",
		"apply-identity $policy/apply-identity-governance-4: 7 件が allowed",
		"apply-identity $role/apply-identity [iam:PolicyARN=$policy/apply-identity-governance-4]: 1 件が allowed",
		"apply-identity $role/plan [iam:PolicyARN=$policy/apply-identity-governance-4]: 1 件が implicitDeny",
		"apply $policy/apply-identity-governance-4: 1 件が explicitDeny",
		"apply $bg: 2 件が explicitDeny",
		"apply arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an: 1 件が explicitDeny",
		"apply arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report: 1 件が explicitDeny",
		"plan $principals: 1 件が allowed",
		"apply-identity $principals: 1 件が allowed",
		"apply $principals: 2 件が explicitDeny",
		"apply $policy/apply-identity-governance: 1 件が explicitDeny",
		"apply $ss: 3 件が explicitDeny",
	}
	permGovernanceGatedDescs = []string{
		"apply-identity *: 3 件が allowed",
		"apply-identity $bg [iam:PolicyARN=arn:aws:iam::aws:policy/AdministratorAccess]: 1 件が allowed",
		"apply-identity *: 1 件が implicitDeny",
		"apply-identity $bg: 1 件が implicitDeny",
		"apply-identity arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an: 3 件が allowed",
		"apply-identity arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an: 1 件が implicitDeny",
		"apply-identity arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report: 2 件が allowed",
		"apply-identity arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report: 1 件が implicitDeny",
		"apply-identity arn:aws:kms:ap-northeast-1:123456789012:key/00000000-0000-0000-0000-0000000000a1 [kms:KeySpec=SYMMETRIC_DEFAULT; kms:KeyUsage=ENCRYPT_DECRYPT; kms:KeyOrigin=AWS_KMS; kms:MultiRegion=false; kms:BypassPolicyLockoutSafetyCheck=false]: 1 件が allowed",
		"apply-identity arn:aws:kms:ap-northeast-1:123456789012:key/00000000-0000-0000-0000-0000000000a1 [kms:KeySpec=SYMMETRIC_DEFAULT; kms:KeyUsage=ENCRYPT_DECRYPT; kms:KeyOrigin=AWS_KMS; kms:MultiRegion=false]: 2 件が allowed",
		"apply-identity arn:aws:kms:ap-northeast-1:123456789012:key/00000000-0000-0000-0000-0000000000a1: 1 件が implicitDeny",
		"apply-identity arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-ec2-report: 1 件が allowed",
		"apply-identity $ss: 2 件が allowed",
		"apply-identity $st: 2 件が allowed",
		"apply-identity $ity [cloudformation:TargetRegion=ap-northeast-1]: 2 件が allowed",
		"apply-identity $ity [cloudformation:TargetRegion=ap-northeast-1,ap-northeast-1]: 2 件が allowed",
		"apply-identity $ity [cloudformation:TargetRegion=ap-northeast-1,us-west-2]: 2 件が implicitDeny",
		"apply-identity $ity [cloudformation:TargetRegion=us-west-2]: 2 件が implicitDeny",
		"apply-identity $ity: 2 件が implicitDeny",
		"apply-identity $oty [cloudformation:TargetRegion=ap-northeast-1]: 2 件が implicitDeny",
		"apply-identity $ss: 1 件が allowed",
		"apply-identity $st: 1 件が allowed",
		"apply-identity $ty: 1 件が allowed",
		"apply-identity $ss: 1 件が implicitDeny",
		"apply-identity $xss: 2 件が implicitDeny",
		"apply-identity $xst: 2 件が implicitDeny",
		"apply-identity $yss: 2 件が implicitDeny",
		"apply-identity $yst: 2 件が implicitDeny",
		"apply-identity $xss: 1 件が implicitDeny",
		"apply-identity $xst: 1 件が implicitDeny",
		"apply-identity $yss: 1 件が implicitDeny",
		"apply-identity $yst: 1 件が implicitDeny",
		"apply-identity $rss: 2 件が allowed",
		"apply-identity $rst: 2 件が allowed",
		"apply-identity $rss: 1 件が allowed",
		"apply-identity $rss: 1 件が implicitDeny",
		"apply-identity $zss: 2 件が implicitDeny",
		"apply-identity $zst: 2 件が implicitDeny",
		"apply-identity $zss: 1 件が implicitDeny",
		"apply-identity $zst: 1 件が implicitDeny",
	}
	permDelegatedDescs = []string{
		"apply-identity $policy/apply-identity-governance-2: 7 件が allowed",
		"apply-identity $role/apply-identity [iam:PolicyARN=$policy/apply-identity-governance-2]: 1 件が allowed",
		"apply-identity $policy/governance-read-3: 7 件が allowed",
		"apply-identity $role/apply-identity [iam:PolicyARN=$policy/governance-read-3]: 1 件が allowed",
		"apply-identity $role/plan [iam:PolicyARN=$policy/governance-read-3]: 1 件が allowed",
		"plan *: 1 件が allowed",
		"apply-identity arn:aws:organizations::123456789012:account/o-exampleorg1/111111111111: 1 件が allowed",
		"apply-identity arn:aws:organizations::123456789012:ou/o-exampleorg1/ou-ab12-10000001: 1 件が allowed",
		"plan * [aws:RequestedRegion=ap-northeast-1]: 3 件が allowed",
		"plan * [aws:RequestedRegion=af-south-1]: 3 件が explicitDeny",
		"plan arn:aws:securityhub:ap-northeast-1:123456789012:hub/default [aws:RequestedRegion=ap-northeast-1]: 1 件が allowed",
		"plan arn:aws:securityhub:af-south-1:123456789012:hub/default [aws:RequestedRegion=af-south-1]: 1 件が explicitDeny",
		"apply-identity * [aws:RequestedRegion=ap-northeast-1]: 1 件が allowed",
		"apply-identity * [aws:RequestedRegion=af-south-1]: 1 件が explicitDeny",
		"plan * [aws:RequestedRegion=ap-northeast-1]: 3 件が implicitDeny",
		"apply arn:aws:organizations::123456789012:account/o-exampleorg1/111111111111: 2 件が explicitDeny",
		"apply $policy/apply-identity-governance-2: 1 件が explicitDeny",
		"apply $policy/governance-read-3: 1 件が explicitDeny",
		"plan $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty: 1 件が allowed",
		"apply-identity $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty: 1 件が allowed",
		"plan $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty [iam:AWSServiceName=guardduty.amazonaws.com]: 1 件が implicitDeny",
		"plan $iam:role/AWSServiceRoleForAmazonGuardDuty: 1 件が allowed",
		"apply-identity $iam:role/AWSServiceRoleForAmazonGuardDuty: 1 件が allowed",
		"apply $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty [iam:AWSServiceName=guardduty.amazonaws.com]: 1 件が implicitDeny",
		"apply-identity $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty: 6 件が implicitDeny",
		"plan $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty: 6 件が implicitDeny",
		"apply $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty: 6 件が implicitDeny",
	}
	permDelegatedGatedDescs = []string{
		"apply-identity arn:aws:organizations::123456789012:account/o-exampleorg1/111111111111 [organizations:ServicePrincipal=guardduty.amazonaws.com]: 2 件が allowed",
		"apply-identity arn:aws:organizations::123456789012:account/o-exampleorg1/111111111111 [organizations:ServicePrincipal=config.amazonaws.com]: 1 件が allowed",
		"apply-identity arn:aws:organizations::123456789012:account/o-exampleorg1/111111111111 [organizations:ServicePrincipal=sso.amazonaws.com]: 1 件が implicitDeny",
		"apply-identity * [organizations:ServicePrincipal=inspector2.amazonaws.com]: 1 件が allowed",
		"apply-identity * [organizations:ServicePrincipal=config.amazonaws.com]: 2 件が implicitDeny",
		"apply-identity * [aws:RequestedRegion=ap-northeast-1]: 6 件が allowed",
		"apply-identity * [aws:RequestedRegion=af-south-1]: 6 件が explicitDeny",
		"apply-identity arn:aws:securityhub:ap-northeast-1:123456789012:hub/default [aws:RequestedRegion=ap-northeast-1]: 2 件が allowed",
		"apply-identity arn:aws:securityhub:af-south-1:123456789012:hub/default [aws:RequestedRegion=af-south-1]: 1 件が explicitDeny",
		"apply-identity * [organizations:ServicePrincipal=securityhub.amazonaws.com]: 1 件が allowed",
		"apply-identity * [organizations:ServicePrincipal=macie.amazonaws.com]: 1 件が allowed",
		"apply-identity arn:aws:organizations::123456789012:account/o-exampleorg1/111111111111 [organizations:ServicePrincipal=macie.amazonaws.com]: 1 件が allowed",
		"apply-identity arn:aws:organizations::123456789012:account/o-exampleorg1/111111111111 [organizations:ServicePrincipal=macie.amazonaws.com]: 1 件が implicitDeny",
		"apply-identity *: 2 件が allowed",
		"apply-identity $iam:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail [iam:AWSServiceName=cloudtrail.amazonaws.com]: 1 件が allowed",
		"apply-identity $iam:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail [iam:AWSServiceName=guardduty.amazonaws.com]: 1 件が implicitDeny",
		"apply-identity $iam:role/AWSServiceRoleForCloudTrail: 1 件が allowed",
		"apply-identity $iam:role/aws-service-role/inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2 [iam:AWSServiceName=inspector2.amazonaws.com]: 1 件が allowed",
		"apply-identity $iam:role/aws-service-role/inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2 [iam:AWSServiceName=guardduty.amazonaws.com]: 1 件が implicitDeny",
		"apply-identity $iam:role/aws-service-role/agentless.inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2Agentless [iam:AWSServiceName=agentless.inspector2.amazonaws.com]: 1 件が allowed",
		"apply-identity $iam:role/aws-service-role/ami.inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2Ami [iam:AWSServiceName=ami.inspector2.amazonaws.com]: 1 件が allowed",
		"apply-identity $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty [iam:AWSServiceName=guardduty.amazonaws.com]: 1 件が allowed",
		"apply-identity $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty [iam:AWSServiceName=inspector2.amazonaws.com]: 1 件が implicitDeny",
		"apply-identity $iam:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty: 1 件が implicitDeny",
	}
	permIdentityCenterDescs = []string{
		"apply-identity $policy/apply-identity-governance-3: 7 件が allowed",
		"apply-identity $policy/governance-read-2: 7 件が allowed",
		"apply-identity $role/apply-identity [iam:PolicyARN=$policy/governance-read-2]: 1 件が allowed",
		"apply-identity $role/plan [iam:PolicyARN=$policy/governance-read-2]: 1 件が allowed",
		"apply-identity $role/plan [iam:PolicyARN=$policy/apply-identity-governance-3]: 1 件が implicitDeny",
		"apply $policy/apply-identity-governance-3: 1 件が explicitDeny",
		"apply $policy/governance-read-2: 1 件が explicitDeny",
		"apply $icrole: 4 件が explicitDeny",
		"apply $icsaml: 2 件が explicitDeny",
	}
	permIdentityCenterGatedDescs = []string{
		"plan $icps [aws:ResourceTag/tabp:permission-set-owner=organization-baseline]: 4 件が allowed",
		"plan $icps: 4 件が implicitDeny",
		"plan $icacct: 1 件が allowed",
		"plan $icps [aws:RequestTag/tabp:permission-set-owner=organization-baseline; aws:TagKeys=tabp:permission-set-owner]: 1 件が implicitDeny",
		"plan $icps [aws:ResourceTag/tabp:permission-set-owner=organization-baseline]: 1 件が implicitDeny",
		"plan $icacct: 1 件が implicitDeny",
		"plan $principals: 1 件が implicitDeny",
		"apply-identity $icps [aws:ResourceTag/tabp:permission-set-owner=organization-baseline]: 4 件が allowed",
		"apply-identity $icps: 4 件が implicitDeny",
		"apply-identity $icps [aws:ResourceTag/tabp:permission-set-owner=other]: 4 件が implicitDeny",
		"apply-identity $icacct: 1 件が allowed",
		"apply-identity $principals: 1 件が implicitDeny",
		"apply-identity $icps [aws:RequestTag/tabp:permission-set-owner=organization-baseline; aws:TagKeys=tabp:permission-set-owner]: 1 件が allowed",
		"apply-identity $icps: 6 件が implicitDeny",
		"apply-identity $icps [aws:RequestTag/tabp:permission-set-owner=organization-baseline; aws:TagKeys=tabp:permission-set-owner,extra]: 1 件が implicitDeny",
		"apply-identity $icps [aws:RequestTag/tabp:permission-set-owner=other; aws:TagKeys=tabp:permission-set-owner]: 1 件が implicitDeny",
		"apply-identity $icps [aws:RequestTag/tabp:permission-set-owner=organization-baseline; aws:TagKeys=tabp:permission-set-owner; aws:ResourceTag/tabp:permission-set-owner=organization-baseline]: 1 件が allowed",
		"apply-identity $icps [aws:RequestTag/tabp:permission-set-owner=organization-baseline; aws:TagKeys=tabp:permission-set-owner; aws:ResourceTag/tabp:permission-set-owner=other]: 1 件が implicitDeny",
		"apply-identity $icins [aws:RequestTag/tabp:permission-set-owner=organization-baseline; aws:TagKeys=tabp:permission-set-owner]: 1 件が allowed",
		"apply-identity $icins: 1 件が implicitDeny",
		"apply-identity $icins [aws:RequestTag/tabp:permission-set-owner=organization-baseline; aws:TagKeys=tabp:permission-set-owner,extra]: 1 件が implicitDeny",
		"apply-identity $icins: 4 件が allowed",
		"apply-identity arn:aws:sso:::instance/ssoins-fedcba9876543210: 3 件が implicitDeny",
		"apply-identity $icps [aws:ResourceTag/tabp:permission-set-owner=organization-baseline]: 5 件が allowed",
		"apply-identity $icps: 5 件が implicitDeny",
		"apply-identity $icps [aws:ResourceTag/tabp:permission-set-owner=organization-baseline]: 2 件が implicitDeny",
		"apply-identity $icps [aws:ResourceTag/tabp:permission-set-owner=organization-baseline]: 3 件が allowed",
		"apply-identity $icacct: 3 件が allowed",
		"apply-identity arn:aws:sso:::account/000000000000: 1 件が implicitDeny",
		"apply-identity $icins: 3 件が allowed",
		"apply-identity *: 3 件が allowed",
		"apply-identity $icrole [aws:CalledVia=sso.amazonaws.com]: 9 件が allowed",
		"apply-identity $icrole: 9 件が implicitDeny",
		"apply-identity $icrole [aws:CalledVia=cloudformation.amazonaws.com; aws:ViaAWSService=true]: 2 件が implicitDeny",
		"apply-identity $icrole [aws:CalledVia=sso.amazonaws.com; iam:PolicyARN=arn:aws:iam::aws:policy/AdministratorAccess]: 2 件が allowed",
		"apply-identity $icrole [aws:CalledVia=sso.amazonaws.com; iam:PolicyARN=arn:aws:iam::aws:policy/ReadOnlyAccess]: 1 件が allowed",
		"apply-identity $icrole [aws:CalledVia=sso.amazonaws.com; iam:PolicyARN=arn:aws:iam::aws:policy/IAMFullAccess]: 1 件が implicitDeny",
		"apply-identity $icrole [aws:CalledVia=cloudformation.amazonaws.com; aws:ViaAWSService=true; iam:PolicyARN=arn:aws:iam::aws:policy/AdministratorAccess]: 2 件が implicitDeny",
		"apply-identity $icrole [iam:PolicyARN=arn:aws:iam::aws:policy/AdministratorAccess; aws:CalledVia なし]: 2 件が implicitDeny",
		"apply-identity $icother [aws:CalledVia=sso.amazonaws.com]: 2 件が implicitDeny",
		"apply-identity $icsaml [aws:CalledVia=sso.amazonaws.com]: 3 件が allowed",
		"apply-identity $icsaml: 3 件が implicitDeny",
		"apply-identity $icsaml [aws:CalledVia=cloudformation.amazonaws.com; aws:ViaAWSService=true]: 2 件が implicitDeny",
		"apply-identity $icsaml [aws:CalledVia=sso.amazonaws.com]: 1 件が implicitDeny",
	}
	permSLRDescs = []string{
		"apply-identity $slr [iam:AWSServiceName=management.chatbot.amazonaws.com]: 1 件が allowed",
		"apply-identity $slr [iam:AWSServiceName=config.amazonaws.com]: 1 件が implicitDeny",
		"apply-identity $slr: 2 件が allowed",
		"apply-identity $slr: 5 件が implicitDeny",
		"plan $slr: 1 件が allowed",
		"plan $slr: 2 件が implicitDeny",
	}
	permWorkloadDescs = []string{
		"apply-identity $policy/apply-workload: 7 件が allowed",
		"apply-identity $policy/apply-workload-read: 7 件が allowed",
		"apply-identity $policy/apply-workload-2: 7 件が allowed",
		"apply-identity $policy/apply-workload-read-2: 7 件が allowed",
		"apply-identity $policy/apply-workload-3: 7 件が allowed",
		"apply-identity $policy/boundary-ops-notification: 7 件が allowed",
		"apply-identity $role/apply [iam:PolicyARN=$policy/apply-workload]: 1 件が allowed",
		"apply-identity $role/apply [iam:PolicyARN=$policy/apply-workload-read]: 1 件が allowed",
		"apply-identity $role/apply [iam:PolicyARN=$policy/apply-workload-2]: 1 件が allowed",
		"apply-identity $role/apply [iam:PolicyARN=$policy/apply-workload-read-2]: 1 件が allowed",
		"apply-identity $role/apply [iam:PolicyARN=$policy/apply-workload-3]: 1 件が allowed",
		"apply-identity $role/apply [iam:PolicyARN=$policy/boundary-ops-notification]: 1 件が implicitDeny",
		"apply-identity $role/plan [iam:PolicyARN=$policy/apply-workload-read]: 1 件が allowed",
		"apply-identity $role/plan [iam:PolicyARN=$policy/apply-workload-read-2]: 1 件が allowed",
		"apply-identity $role/plan [iam:PolicyARN=$policy/apply-workload]: 1 件が implicitDeny",
		"apply-identity $role/plan [iam:PolicyARN=$policy/apply-workload-2]: 1 件が implicitDeny",
		"apply-identity $role/plan [iam:PolicyARN=$policy/apply-workload-3]: 1 件が implicitDeny",
		"plan $policy/apply-workload: 2 件が allowed",
		"plan $policy/apply-workload-read: 2 件が allowed",
		"plan $policy/apply-workload-read-2: 2 件が allowed",
		"plan $policy/apply-workload-3: 2 件が allowed",
		"plan arn:aws:sns:us-east-1:123456789012:tabp-admin-ops-notification-us-east-1: 2 件が implicitDeny",
		"plan arn:aws:sns:us-west-2:123456789012:tabp-admin-ops-notification: 1 件が implicitDeny",
		"plan $topic: 2 件が allowed",
		"plan $topic: 1 件が implicitDeny",
		"plan $wk [kms:KeySpec=SYMMETRIC_DEFAULT; kms:KeyUsage=ENCRYPT_DECRYPT; kms:KeyOrigin=AWS_KMS; kms:MultiRegion=false]: 1 件が allowed",
		"plan $wk [kms:KeySpec=RSA_2048; kms:KeyUsage=SIGN_VERIFY; kms:KeyOrigin=AWS_KMS; kms:MultiRegion=false]: 1 件が implicitDeny",
		"apply $policy/apply-workload: 2 件が explicitDeny",
		"apply $policy/apply-workload-read: 2 件が explicitDeny",
		"apply $policy/apply-workload-read-2: 2 件が explicitDeny",
		"apply $policy/apply-workload-3: 2 件が explicitDeny",
		"apply $policy/boundary-ops-notification: 2 件が explicitDeny",
		"apply $role/other: 2 件が explicitDeny",
		"apply *: 1 件が explicitDeny",
		"apply * [kms:BypassPolicyLockoutSafetyCheck=true]: 2 件が explicitDeny",
	}
	permWorkloadGatedDescs = []string{
		"plan arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/account-baseline/security-contact: 1 件が allowed",
		"apply arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/account-baseline/security-contact: 1 件が allowed",
		"apply $iam:role/tabp-admin-ops-heartbeat [iam:PermissionsBoundary=$policy/boundary-ops-notification]: 3 件が allowed",
		"apply $iam:role/tabp-admin-ops-heartbeat: 2 件が implicitDeny",
		"apply $iam:role/tabp-admin-OPS-heartbeat [iam:PermissionsBoundary=$policy/boundary-ops-notification]: 1 件が implicitDeny",
		"apply $iam:role/tabp-admin-ops-heartbeat [iam:PassedToService=scheduler.amazonaws.com]: 1 件が allowed",
		"apply $iam:role/tabp-admin-ops-heartbeat [iam:PassedToService=lambda.amazonaws.com]: 1 件が implicitDeny",
		"apply $topic: 2 件が allowed",
		"apply $topic: 2 件が implicitDeny",
		"apply $wk: 1 件が implicitDeny",
		"apply $slr: 1 件が allowed",
		"apply arn:aws:config:ap-northeast-1:123456789012:configuration-recorder/tabp-admin/abc [aws:RequestedRegion=ap-northeast-1]: 3 件が allowed",
		"apply arn:aws:config:af-south-1:123456789012:configuration-recorder/tabp-admin/abc [aws:RequestedRegion=af-south-1]: 2 件が explicitDeny",
		"apply arn:aws:config:ap-northeast-1:123456789012:configuration-recorder/tabp-admin/abc [aws:RequestedRegion=ap-northeast-1]: 2 件が implicitDeny",
		"apply arn:aws:access-analyzer:ap-northeast-1:123456789012:analyzer/tabp-admin-external [aws:RequestedRegion=ap-northeast-1]: 2 件が allowed",
		"apply arn:aws:access-analyzer:ap-northeast-1:123456789012:analyzer/tabp-admin-external [aws:RequestedRegion=ap-northeast-1]: 1 件が implicitDeny",
		"apply $iam:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig [iam:PassedToService=config.amazonaws.com]: 1 件が allowed",
		"apply $iam:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig [iam:AWSServiceName=config.amazonaws.com]: 1 件が allowed",
		"apply $iam:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig: 1 件が implicitDeny",
		"apply * [ec2:Region=ap-northeast-1; aws:RequestedRegion=ap-northeast-1]: 2 件が allowed",
		"apply * [ec2:Region=ap-northeast-1; aws:RequestedRegion=ap-northeast-1]: 1 件が implicitDeny",
		"apply * [ec2:Region=af-south-1; aws:RequestedRegion=af-south-1]: 1 件が explicitDeny",
		"apply * [aws:RequestedRegion=ap-northeast-1]: 3 件が allowed",
		"apply * [aws:RequestedRegion=af-south-1]: 2 件が explicitDeny",
		"apply *: 1 件が allowed",
		"apply * [aws:RequestedRegion=ap-northeast-1]: 2 件が implicitDeny",
		"plan arn:aws:config:ap-northeast-1:123456789012:configuration-recorder/tabp-admin/abc [aws:RequestedRegion=ap-northeast-1]: 2 件が allowed",
		"plan arn:aws:config:af-south-1:123456789012:configuration-recorder/tabp-admin/abc [aws:RequestedRegion=af-south-1]: 1 件が explicitDeny",
		"plan arn:aws:access-analyzer:ap-northeast-1:123456789012:analyzer/tabp-admin-external [aws:RequestedRegion=ap-northeast-1]: 1 件が allowed",
		"plan arn:aws:access-analyzer:ap-northeast-1:123456789012:analyzer/tabp-admin-external [aws:RequestedRegion=ap-northeast-1]: 1 件が implicitDeny",
	}
	permBudgetsDescs = []string{
		"plan $budget: 2 件が allowed",
		"plan $monitor: 2 件が allowed",
		"plan $subscription: 2 件が allowed",
		"plan $budget: 1 件が implicitDeny",
		"plan $otherbudget: 2 件が implicitDeny",
		"plan *: 2 件が implicitDeny",
		"plan $monitor: 2 件が implicitDeny",
		"plan $subscription: 2 件が implicitDeny",
		"apply $monitor [aws:ResourceTag/tabp:bootstrap=true]: 3 件が explicitDeny",
		"apply $subscription [aws:ResourceTag/tabp:bootstrap=true]: 3 件が explicitDeny",
	}
	permBudgetsGatedDescs = []string{
		"apply $budget: 1 件が allowed",
		"apply $otherbudget: 1 件が implicitDeny",
		"apply *: 2 件が allowed",
		"apply $monitor: 2 件が allowed",
		"apply $subscription: 2 件が allowed",
	}
	permUnlockIdentityDescs = []string{
		"unlock-identity $b [s3:prefix=identity/terraform.tfstate.tflock]: 1 件が allowed",
		"unlock-identity $key.tflock: 2 件が allowed",
		"unlock-identity $b [s3:prefix=identity/terraform.tfstate]: 1 件が implicitDeny",
		"unlock-identity $key.tflock: 2 件が implicitDeny",
		"unlock-identity $key: 3 件が implicitDeny",
		"unlock-identity $sk: 1 件が implicitDeny",
	}
	permUnlockDescs = []string{
		"unlock $b [s3:prefix=workload/terraform.tfstate.tflock]: 1 件が allowed",
		"unlock $wkey.tflock: 2 件が allowed",
		"unlock $b [s3:prefix=identity/terraform.tfstate.tflock]: 1 件が implicitDeny",
		"unlock $wkey.tflock: 2 件が implicitDeny",
		"unlock $key.tflock: 2 件が implicitDeny",
		"unlock $wkey: 3 件が implicitDeny",
		"unlock $sk: 1 件が implicitDeny",
	}
	outputPolicyPlanDescs = []string{
		"plan $pb/pr/1/x（Bucket Policy を含む）: 1 件が allowed",
		"plan $pb/branch/1/x（Bucket Policy を含む）: 1 件が allowed",
		"apply-identity $pb/apply/1/x（Bucket Policy を含む）: 1 件が allowed",
		"plan $pb/apply/1/x（Bucket Policy を含む）: 1 件が explicitDeny",
		"apply-identity $pb/pr/1/x（Bucket Policy を含む）: 1 件が explicitDeny",
		"apply $pb/pr/1/x（Bucket Policy を含む）: 1 件が explicitDeny",
		"plan $pb/pr/1/x（Bucket Policy を含む）: 2 件が explicitDeny",
		"apply-identity $pb/apply/1/x（Bucket Policy を含む）: 2 件が explicitDeny",
	}
	outputPolicyApplyDescs = []string{
		"apply $ab/apply/x（Bucket Policy を含む）: 1 件が allowed",
		"apply $ab/x（Bucket Policy を含む）: 1 件が explicitDeny",
		"apply-identity $ab/x（Bucket Policy を含む）: 1 件が explicitDeny",
		"apply $ab/x（Bucket Policy を含む）: 2 件が explicitDeny",
	}
)

const (
	// permissions の件数。条件つきの確認の有無で変わる。
	permissionsBase     = 179
	identityCenterGated = 44
	// governance-4 が付いていないときだけ評価する行の数と、付き方を決められないときの注記。
	keyPropertyRows      = 2
	keyPropertyGated     = 2
	keyPropertyAttached  = "  account status report の policy が付いているので、鍵の性質の条件で限った作成とほかの鍵の設定を許さないことは確かめない（report の鍵の設定は統制の区分の条件つきの行が見る）"
	keyPropertyUnknown   = "  apply-identity の role の managed policy を確かめられないので（上の NG）、鍵の性質の条件で限った作成と設定を確かめない"
	identityCenterAbsent = "  IAM Identity Center の2つの policy が付いていないので（identity_center が null か、その policy を作る apply の前）、permission set と割当の権限は確かめない"
	governanceGated      = 40
	delegatedGated       = 24
	delegatedAbsent      = "  委任管理者の policy がまだ付いていないので、指定と解除の権限は確かめない（委任管理者の policy を作って付ける apply の後にもう一度走らせる）"
	delegatedUnknown     = "  apply-identity の role の managed policy を確かめられないので（上の NG）、委任管理者の指定と解除の権限は確かめない"
	workloadGatedCount   = 30
	budgetsGatedCount    = 5
	outputPolicyCount    = 14
	governanceAbsent     = "  統制の policy とメンバーの role の policy がまだ付いていないので、作成と設定の権限は確かめない（2つの policy を作って付ける apply の後にもう一度走らせる）"
	workloadAbsent       = "  workload の5つの policy がまだ付いていないので、apply の role の workload の権限は確かめない（5つの policy を作って付ける apply の後にもう一度走らせる）"
	budgetsAbsent        = "  workload の5つの policy がまだ付いていないので、apply の role の budgets と Cost Anomaly Detection の作成と変更の権限は確かめない（5つの policy を作って付ける apply の後にもう一度走らせる）"
	budgetsUnknown       = "  apply の role の managed policy を確かめられないので（上の NG）、apply の role の budgets と Cost Anomaly Detection の作成と変更の権限は確かめない"
	listInstancesKey     = "sso-admin list-instances --output json --region " + testRegion
	listInstancesBody    = `{"Instances":[{"InstanceArn":"arn:aws:sso:::instance/ssoins-1234567890abcdef","IdentityStoreId":"d-1234567890"}]}`
	attachedIdentityKey  = "iam list-attached-role-policies --role-name tabp-admin-ci-apply-identity --output json --region " + testRegion
	attachedApplyKey     = "iam list-attached-role-policies --role-name tabp-admin-ci-apply --output json --region " + testRegion
	governanceAttached   = `{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-identity-manage","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage"},{"PolicyName":"tabp-admin-ci-apply-identity-members","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members"},{"PolicyName":"tabp-admin-ci-apply-identity-governance","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance"},{"PolicyName":"tabp-admin-ci-apply-identity-governance-2","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2"},{"PolicyName":"tabp-admin-ci-apply-identity-governance-3","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3"}]}`
	governance4Attached  = `{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-identity-manage","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage"},{"PolicyName":"tabp-admin-ci-apply-identity-members","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members"},{"PolicyName":"tabp-admin-ci-apply-identity-governance","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance"},{"PolicyName":"tabp-admin-ci-apply-identity-governance-2","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2"},{"PolicyName":"tabp-admin-ci-apply-identity-governance-3","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3"},{"PolicyName":"tabp-admin-ci-apply-identity-governance-4","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4"}]}`
	workloadAttached     = `{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-workload-read","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read"},{"PolicyName":"tabp-admin-ci-apply-workload-2","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-2"},{"PolicyName":"tabp-admin-ci-apply-workload","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload"},{"PolicyName":"tabp-admin-ci-apply-workload-read-2","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2"},{"PolicyName":"tabp-admin-ci-apply-workload-3","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-3"}]}`
	noneAttached         = `{"AttachedPolicies":[]}`
)

// testInstance は、permissions の表を組む IAM Identity Center のインスタンス。fake の sso-admin list-instances が返す。
var testInstance = instanceRef{arn: "arn:aws:sso:::instance/ssoins-1234567890abcdef"}

var permExpand = strings.NewReplacer(
	"$icps", "arn:aws:sso:::permissionSet/ssoins-1234567890abcdef/ps-0123456789abcdef",
	"$icacct", "arn:aws:sso:::account/123456789012",
	"$icins", "arn:aws:sso:::instance/ssoins-1234567890abcdef",
	"$icrole", "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-read-only_0123456789abcdef",
	"$icother", "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_other-read-only_0123456789abcdef",
	"$icsaml", "arn:aws:iam::123456789012:saml-provider/AWSSSO_0123456789abcdef_DO_NOT_DELETE",
	"$reads", "s3:GetBucketAcl s3:GetBucketCORS s3:GetBucketWebsite s3:GetAccelerateConfiguration s3:GetBucketRequestPayment "+
		"s3:GetBucketLogging s3:GetLifecycleConfiguration s3:GetReplicationConfiguration s3:GetBucketObjectLockConfiguration "+
		"s3:GetBucketTagging s3:GetBucketPolicy s3:GetBucketVersioning s3:GetEncryptionConfiguration "+
		"s3:GetBucketPublicAccessBlock s3:GetBucketOwnershipControls s3:ListTagsForResource",
	"$manage", "iam:CreatePolicy iam:CreatePolicyVersion iam:DeletePolicyVersion iam:SetDefaultPolicyVersion iam:GetPolicy iam:GetPolicyVersion iam:ListPolicyVersions",
	"$bg", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass",
	"$principals", "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/identity-center-principals",
	"$budget", "arn:aws:budgets::123456789012:budget/tabp-admin-monthly-cost",
	"$otherbudget", "arn:aws:budgets::123456789012:budget/tabp-admin-x",
	"$b", "arn:aws:s3:::"+testBucket,
	"$key", "arn:aws:s3:::"+testBucket+"/identity/terraform.tfstate",
	"$wkey", "arn:aws:s3:::"+testBucket+"/workload/terraform.tfstate",
	"$pb", "arn:aws:s3:::"+testPlanBucket,
	"$ab", "arn:aws:s3:::"+testApplyBucket,
	"$sk", testKeyARN,
	"$other", "arn:aws:kms:ap-northeast-1:123456789012:key/00000000-0000-0000-0000-0000000000a0",
	"$wk", "arn:aws:kms:ap-northeast-1:123456789012:key/00000000-0000-0000-0000-0000000000a1",
	"$role/", "arn:aws:iam::123456789012:role/tabp-admin-ci-",
	"$policy/", "arn:aws:iam::123456789012:policy/tabp-admin-ci-",
	"$iam", "arn:aws:iam::123456789012",
	"$topic", "arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-notification",
	"$slr", "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot",
	"$monitor", "arn:aws:ce::123456789012:anomalymonitor/x",
	"$subscription", "arn:aws:ce::123456789012:anomalysubscription/x",
	"$ss", "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass:00000000-0000-0000-0000-0000000000b0",
	"$st", "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass:00000000-0000-0000-0000-0000000000b0/r-abcd",
	"$ty", "arn:aws:cloudformation:*::type/resource/AWS-IAM-Role",
	"$ity", "arn:aws:cloudformation:ap-northeast-1::type/resource/AWS-IAM-Role",
	"$oty", "arn:aws:cloudformation:us-west-2::type/resource/AWS-IAM-Role",
	"$rss", "arn:aws:cloudformation:ap-northeast-1:"+testAccount+":stackset/tabp-bootstrap-read:00000000-0000-0000-0000-0000000000b0",
	"$rst", "arn:aws:cloudformation::"+testAccount+":stackset-target/tabp-bootstrap-read:00000000-0000-0000-0000-0000000000b0/r-abcd",
	"$oaar", "arn:aws:iam::"+testAccount+":role/OrganizationAccountAccessRole",
	"$zss", "arn:aws:cloudformation:ap-northeast-1:"+testAccount+":stackset/tabp-bootstrap-read-x:00000000-0000-0000-0000-0000000000b0",
	"$zst", "arn:aws:cloudformation::"+testAccount+":stackset-target/tabp-bootstrap-read-x:00000000-0000-0000-0000-0000000000b0/r-abcd",
	"$xss", "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-other:00000000-0000-0000-0000-0000000000b0",
	"$xst", "arn:aws:cloudformation::123456789012:stackset-target/tabp-other:00000000-0000-0000-0000-0000000000b0/r-abcd",
	"$yss", "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass-x:00000000-0000-0000-0000-0000000000b0",
	"$yst", "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass-x:00000000-0000-0000-0000-0000000000b0/r-abcd",
	"$inst", "cloudformation:CreateStackInstances cloudformation:UpdateStackInstances",
)

// permRowActions は、permissions の表の各行（区分ごとに行、条件つきの行の順）の action と context を、表と独立に
// 書いたもの。"<action ...> ; <key> = <value> (<type>) ; ..." の形で、$ の記号は permExpand が展開する。
var permRowActions = []string{
	// S3 と IAM
	"$reads",
	"$reads s3:PutBucketPolicy s3:PutLifecycleConfiguration",
	"s3:PutObject",
	"iam:PutRolePolicy iam:UpdateAssumeRolePolicy",
	"$reads",
	"s3:PutObject",
	"$reads s3:PutLifecycleConfiguration",
	"s3:PutObject",
	"s3:ListBucket $reads",
	"s3:CreateBucket s3:ListBucket $reads s3:PutBucketPolicy s3:PutLifecycleConfiguration",
	"s3:DeleteBucket",
	"s3:CreateBucket s3:PutBucketPolicy",
	"s3:ListBucket s3:GetEncryptionConfiguration",
	"s3:PutObject",
	"iam:PutRolePolicy",
	"iam:SimulateCustomPolicy",
	"s3:DeleteObject s3:DeleteObjectVersion",
	"s3:PutObject",
	"s3:PutObject s3:DeleteObject",
	"s3:DeleteObject s3:DeleteObjectVersion",
	"iam:PutRolePolicy iam:UpdateAssumeRolePolicy sts:AssumeRole",
	"s3:PutBucketPolicy s3:DeleteBucketPolicy s3:PutLifecycleConfiguration s3:PutBucketTagging s3:TagResource",
	"s3:PutObject s3:DeleteObject",
	"s3:PutBucketPolicy s3:PutLifecycleConfiguration s3:GetBucketPolicy",
	"s3:PutObject s3:DeleteObjectVersion",
	"s3:PutObject",
	"s3:PutObject",
	"s3:GetObject s3:DeleteObject s3:DeleteObjectVersion s3:PutObjectAcl",
	"s3:ListBucket s3:GetBucketPolicy s3:PutBucketPolicy s3:PutLifecycleConfiguration s3:DeleteBucket",
	// state の鍵
	"kms:DescribeKey kms:GetKeyPolicy kms:GetKeyRotationStatus kms:ListResourceTags kms:EnableKeyRotation kms:PutKeyPolicy",
	"kms:ListAliases",
	"kms:DescribeKey kms:GetKeyPolicy kms:GetKeyRotationStatus kms:ListResourceTags",
	"kms:ListAliases",
	"kms:ListAliases",
	"kms:CreateKey",
	"kms:CreateAlias",
	"kms:CreateAlias kms:ScheduleKeyDeletion kms:DisableKey kms:DisableKeyRotation kms:EnableKey kms:UpdateKeyDescription kms:TagResource kms:Decrypt",
	"kms:DescribeKey kms:PutKeyPolicy",
	"kms:PutKeyPolicy kms:Decrypt kms:GenerateDataKey",
	"kms:DescribeKey",
	"kms:Decrypt kms:GenerateDataKey",
	"kms:CancelKeyDeletion kms:CreateAlias kms:DeleteAlias kms:DescribeKey kms:DisableKey kms:DisableKeyRotation kms:EnableKey kms:EnableKeyRotation " +
		"kms:GetKeyPolicy kms:GetKeyRotationStatus kms:ListGrants kms:ListKeyPolicies kms:ListResourceTags kms:PutKeyPolicy kms:RevokeGrant " +
		"kms:RotateKeyOnDemand kms:ScheduleKeyDeletion kms:TagResource kms:UntagResource kms:UpdateAlias kms:UpdateKeyDescription",
	"kms:CreateKey kms:PutKeyPolicy ; kms:BypassPolicyLockoutSafetyCheck = true (boolean)",
	// 統制の構成物
	"$manage",
	"iam:CreatePolicy iam:CreatePolicyVersion iam:GetPolicy",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-identity-governance (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = arn:aws:iam::aws:policy/AdministratorAccess (string)",
	"$manage",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-identity-manage (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-identity-manage (string)",
	"iam:GetPolicy iam:GetPolicyVersion",
	"iam:CreatePolicyVersion",
	"$manage",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-identity-members (string)",
	"iam:GetPolicy iam:GetPolicyVersion",
	"iam:CreatePolicyVersion",
	"sts:AssumeRole",
	"sts:AssumeRole",
	"organizations:DescribeOrganization organizations:ListRoots organizations:ListAccounts iam:ListOrganizationsFeatures iam:GetAccountPasswordPolicy sso:ListInstances",
	"sso:ListInstances",
	"iam:GetPolicy iam:GetPolicyVersion",
	"organizations:CreateOrganization iam:UpdateAccountPasswordPolicy",
	"organizations:CreateOrganization organizations:AttachPolicy organizations:LeaveOrganization account:CloseAccount iam:EnableOrganizationsRootSessions " +
		"iam:UpdateAccountPasswordPolicy sso:CreatePermissionSet sso:AttachManagedPolicyToPermissionSet sso:DeleteAccountAssignment sso:PutPermissionsPolicy sts:AssumeRoot",
	"sso:DescribePermissionSet sso:GetPermissionSet sso:ListAccountAssignments sso:ListInstances",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-identity-governance-3 (string)",
	"$manage",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-identity-governance-4 (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-identity-governance-4 (string)",
	"iam:CreatePolicyVersion",
	"iam:UpdateAssumeRolePolicy iam:AttachRolePolicy",
	"s3:PutBucketPolicy",
	"iam:UpdateAssumeRolePolicy",
	"ssm:GetParameter",
	"ssm:GetParameter",
	"ssm:PutParameter ssm:DeleteParameter",
	"iam:CreatePolicyVersion",
	"$inst cloudformation:DeleteStackInstances",
	"organizations:CreateOrganization organizations:DescribeOrganization iam:UpdateAccountPasswordPolicy",
	"iam:AttachRolePolicy ; iam:PolicyARN = arn:aws:iam::aws:policy/AdministratorAccess (string)",
	"organizations:DeleteOrganization",
	"iam:DeleteRole",
	"s3:CreateBucket s3:PutBucketPolicy s3:PutLifecycleConfiguration",
	"s3:DeleteBucket",
	"iam:CreateRole iam:PutRolePolicy",
	"iam:DeleteRole",
	"kms:PutKeyPolicy ; kms:KeySpec = SYMMETRIC_DEFAULT (string) ; kms:KeyUsage = ENCRYPT_DECRYPT (string) ; kms:KeyOrigin = AWS_KMS (string) ; kms:MultiRegion = false (boolean) ; kms:BypassPolicyLockoutSafetyCheck = false (boolean)",
	"kms:EnableKeyRotation kms:CreateAlias ; kms:KeySpec = SYMMETRIC_DEFAULT (string) ; kms:KeyUsage = ENCRYPT_DECRYPT (string) ; kms:KeyOrigin = AWS_KMS (string) ; kms:MultiRegion = false (boolean)",
	"kms:ScheduleKeyDeletion",
	"kms:CreateAlias",
	"$inst",
	"$inst",
	"$inst ; cloudformation:TargetRegion = ap-northeast-1 (stringList)",
	"$inst ; cloudformation:TargetRegion = ap-northeast-1,ap-northeast-1 (stringList)",
	"$inst ; cloudformation:TargetRegion = ap-northeast-1,us-west-2 (stringList)",
	"$inst ; cloudformation:TargetRegion = us-west-2 (stringList)",
	"$inst",
	"$inst ; cloudformation:TargetRegion = ap-northeast-1 (stringList)",
	"cloudformation:UpdateStackSet",
	"cloudformation:UpdateStackSet",
	"cloudformation:UpdateStackSet",
	"cloudformation:DeleteStackInstances",
	"$inst",
	"$inst",
	"$inst",
	"$inst",
	"cloudformation:UpdateStackSet",
	"cloudformation:UpdateStackSet",
	"cloudformation:UpdateStackSet",
	"cloudformation:UpdateStackSet",
	"cloudformation:CreateStackInstances cloudformation:UpdateStackInstances",
	"cloudformation:CreateStackInstances cloudformation:UpdateStackInstances",
	"cloudformation:UpdateStackSet",
	"cloudformation:DeleteStackInstances",
	"cloudformation:CreateStackInstances cloudformation:UpdateStackInstances",
	"cloudformation:CreateStackInstances cloudformation:UpdateStackInstances",
	"cloudformation:UpdateStackSet",
	"cloudformation:UpdateStackSet",
	// 委任管理者の指定
	"$manage",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-identity-governance-2 (string)",
	"$manage",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/governance-read-3 (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/governance-read-3 (string)",
	"organizations:ListDelegatedAdministrators",
	"organizations:DescribeAccount",
	"organizations:DescribeOrganizationalUnit",
	"guardduty:ListOrganizationAdminAccounts inspector2:ListDelegatedAdminAccounts macie2:ListOrganizationAdminAccounts ; aws:RequestedRegion = ap-northeast-1 (string)",
	"guardduty:ListOrganizationAdminAccounts inspector2:ListDelegatedAdminAccounts macie2:ListOrganizationAdminAccounts ; aws:RequestedRegion = af-south-1 (string)",
	"securityhub:ListOrganizationAdminAccounts ; aws:RequestedRegion = ap-northeast-1 (string)",
	"securityhub:ListOrganizationAdminAccounts ; aws:RequestedRegion = af-south-1 (string)",
	"macie2:ListOrganizationAdminAccounts ; aws:RequestedRegion = ap-northeast-1 (string)",
	"macie2:ListOrganizationAdminAccounts ; aws:RequestedRegion = af-south-1 (string)",
	"guardduty:EnableOrganizationAdminAccount inspector2:EnableDelegatedAdminAccount macie2:EnableOrganizationAdminAccount ; aws:RequestedRegion = ap-northeast-1 (string)",
	"organizations:RegisterDelegatedAdministrator organizations:DeregisterDelegatedAdministrator",
	"iam:CreatePolicyVersion",
	"iam:CreatePolicyVersion",
	"iam:GetRole",
	"iam:GetRole",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = guardduty.amazonaws.com (string)",
	"iam:GetRole",
	"iam:GetRole",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = guardduty.amazonaws.com (string)",
	"iam:UpdateRole iam:UpdateRoleDescription iam:TagRole iam:UntagRole iam:DeleteServiceLinkedRole iam:GetServiceLinkedRoleDeletionStatus",
	"iam:UpdateRole iam:UpdateRoleDescription iam:TagRole iam:UntagRole iam:DeleteServiceLinkedRole iam:GetServiceLinkedRoleDeletionStatus",
	"iam:UpdateRole iam:UpdateRoleDescription iam:TagRole iam:UntagRole iam:DeleteServiceLinkedRole iam:GetServiceLinkedRoleDeletionStatus",
	"organizations:RegisterDelegatedAdministrator organizations:DeregisterDelegatedAdministrator ; organizations:ServicePrincipal = guardduty.amazonaws.com (string)",
	"organizations:RegisterDelegatedAdministrator ; organizations:ServicePrincipal = config.amazonaws.com (string)",
	"organizations:RegisterDelegatedAdministrator ; organizations:ServicePrincipal = sso.amazonaws.com (string)",
	"organizations:EnableAWSServiceAccess ; organizations:ServicePrincipal = inspector2.amazonaws.com (string)",
	"organizations:EnableAWSServiceAccess organizations:DisableAWSServiceAccess ; organizations:ServicePrincipal = config.amazonaws.com (string)",
	"guardduty:EnableOrganizationAdminAccount guardduty:DisableOrganizationAdminAccount inspector2:EnableDelegatedAdminAccount inspector2:DisableDelegatedAdminAccount macie2:EnableOrganizationAdminAccount macie2:DisableOrganizationAdminAccount ; aws:RequestedRegion = ap-northeast-1 (string)",
	"guardduty:EnableOrganizationAdminAccount guardduty:DisableOrganizationAdminAccount inspector2:EnableDelegatedAdminAccount inspector2:DisableDelegatedAdminAccount macie2:EnableOrganizationAdminAccount macie2:DisableOrganizationAdminAccount ; aws:RequestedRegion = af-south-1 (string)",
	"securityhub:EnableOrganizationAdminAccount securityhub:DisableOrganizationAdminAccount ; aws:RequestedRegion = ap-northeast-1 (string)",
	"securityhub:EnableOrganizationAdminAccount ; aws:RequestedRegion = af-south-1 (string)",
	"organizations:EnableAWSServiceAccess ; organizations:ServicePrincipal = securityhub.amazonaws.com (string)",
	"organizations:EnableAWSServiceAccess ; organizations:ServicePrincipal = macie.amazonaws.com (string)",
	"organizations:RegisterDelegatedAdministrator ; organizations:ServicePrincipal = macie.amazonaws.com (string)",
	"organizations:DeregisterDelegatedAdministrator ; organizations:ServicePrincipal = macie.amazonaws.com (string)",
	"cloudtrail:RegisterOrganizationDelegatedAdmin cloudtrail:DeregisterOrganizationDelegatedAdmin",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = cloudtrail.amazonaws.com (string)",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = guardduty.amazonaws.com (string)",
	"iam:GetRole",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = inspector2.amazonaws.com (string)",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = guardduty.amazonaws.com (string)",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = agentless.inspector2.amazonaws.com (string)",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = ami.inspector2.amazonaws.com (string)",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = guardduty.amazonaws.com (string)",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = inspector2.amazonaws.com (string)",
	"iam:CreateServiceLinkedRole",
	// IAM Identity Center
	"$manage",
	"$manage",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/governance-read-2 (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/governance-read-2 (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-identity-governance-3 (string)",
	"iam:CreatePolicyVersion",
	"iam:CreatePolicyVersion",
	"iam:CreateRole iam:PutRolePolicy iam:AttachRolePolicy iam:DeleteRole",
	"iam:UpdateSAMLProvider iam:DeleteSAMLProvider",
	"sso:DescribePermissionSet sso:GetInlinePolicyForPermissionSet sso:ListManagedPoliciesInPermissionSet sso:ListTagsForResource ; aws:ResourceTag/tabp:permission-set-owner = organization-baseline (string)",
	"sso:DescribePermissionSet sso:GetInlinePolicyForPermissionSet sso:ListManagedPoliciesInPermissionSet sso:ListTagsForResource",
	"sso:ListAccountAssignments",
	"sso:CreatePermissionSet ; aws:RequestTag/tabp:permission-set-owner = organization-baseline (string) ; aws:TagKeys = tabp:permission-set-owner (stringList)",
	"sso:PutInlinePolicyToPermissionSet ; aws:ResourceTag/tabp:permission-set-owner = organization-baseline (string)",
	"sso:CreateAccountAssignment",
	"ssm:PutParameter",
	"sso:DescribePermissionSet sso:GetInlinePolicyForPermissionSet sso:ListManagedPoliciesInPermissionSet sso:ListTagsForResource ; aws:ResourceTag/tabp:permission-set-owner = organization-baseline (string)",
	"sso:DescribePermissionSet sso:GetInlinePolicyForPermissionSet sso:ListManagedPoliciesInPermissionSet sso:ListTagsForResource",
	"sso:DescribePermissionSet sso:GetInlinePolicyForPermissionSet sso:ListManagedPoliciesInPermissionSet sso:ListTagsForResource ; aws:ResourceTag/tabp:permission-set-owner = other (string)",
	"sso:ListAccountAssignments",
	"ssm:PutParameter",
	"sso:CreatePermissionSet ; aws:RequestTag/tabp:permission-set-owner = organization-baseline (string) ; aws:TagKeys = tabp:permission-set-owner (stringList)",
	"sso:CreatePermissionSet sso:CreateAccountAssignment sso:DeleteAccountAssignment sso:ProvisionPermissionSet sso:TagResource sso:UntagResource",
	"sso:CreatePermissionSet ; aws:RequestTag/tabp:permission-set-owner = organization-baseline (string) ; aws:TagKeys = tabp:permission-set-owner,extra (stringList)",
	"sso:CreatePermissionSet ; aws:RequestTag/tabp:permission-set-owner = other (string) ; aws:TagKeys = tabp:permission-set-owner (stringList)",
	"sso:TagResource ; aws:RequestTag/tabp:permission-set-owner = organization-baseline (string) ; aws:TagKeys = tabp:permission-set-owner (stringList) ; aws:ResourceTag/tabp:permission-set-owner = organization-baseline (string)",
	"sso:TagResource ; aws:RequestTag/tabp:permission-set-owner = organization-baseline (string) ; aws:TagKeys = tabp:permission-set-owner (stringList) ; aws:ResourceTag/tabp:permission-set-owner = other (string)",
	"sso:TagResource ; aws:RequestTag/tabp:permission-set-owner = organization-baseline (string) ; aws:TagKeys = tabp:permission-set-owner (stringList)",
	"sso:TagResource",
	"sso:TagResource ; aws:RequestTag/tabp:permission-set-owner = organization-baseline (string) ; aws:TagKeys = tabp:permission-set-owner,extra (stringList)",
	"sso:CreatePermissionSet sso:UpdatePermissionSet sso:CreateAccountAssignment sso:ProvisionPermissionSet",
	"sso:CreatePermissionSet sso:UpdatePermissionSet sso:CreateAccountAssignment",
	"sso:UpdatePermissionSet sso:AttachManagedPolicyToPermissionSet sso:DetachManagedPolicyFromPermissionSet sso:PutInlinePolicyToPermissionSet sso:DeleteInlinePolicyFromPermissionSet ; aws:ResourceTag/tabp:permission-set-owner = organization-baseline (string)",
	"sso:UpdatePermissionSet sso:AttachManagedPolicyToPermissionSet sso:DetachManagedPolicyFromPermissionSet sso:PutInlinePolicyToPermissionSet sso:DeleteInlinePolicyFromPermissionSet",
	"sso:DeletePermissionSet sso:UntagResource ; aws:ResourceTag/tabp:permission-set-owner = organization-baseline (string)",
	"sso:CreateAccountAssignment sso:DeleteAccountAssignment sso:ProvisionPermissionSet ; aws:ResourceTag/tabp:permission-set-owner = organization-baseline (string)",
	"sso:CreateAccountAssignment sso:DeleteAccountAssignment sso:ProvisionPermissionSet",
	"sso:CreateAccountAssignment",
	"sso:DescribeAccountAssignmentCreationStatus sso:DescribeAccountAssignmentDeletionStatus sso:DescribePermissionSetProvisioningStatus",
	"sso:PutPermissionsPolicy iam:ListRoles iam:ListPolicies",
	"iam:CreateRole iam:DeleteRole iam:DeleteRolePolicy iam:GetRole iam:ListAttachedRolePolicies iam:ListRolePolicies iam:PutRolePolicy iam:UpdateRole iam:UpdateRoleDescription ; aws:CalledVia = sso.amazonaws.com (stringList)",
	"iam:CreateRole iam:DeleteRole iam:DeleteRolePolicy iam:GetRole iam:ListAttachedRolePolicies iam:ListRolePolicies iam:PutRolePolicy iam:UpdateRole iam:UpdateRoleDescription",
	"iam:CreateRole iam:PutRolePolicy ; aws:CalledVia = cloudformation.amazonaws.com (stringList) ; aws:ViaAWSService = true (boolean)",
	"iam:AttachRolePolicy iam:DetachRolePolicy ; aws:CalledVia = sso.amazonaws.com (stringList) ; iam:PolicyARN = arn:aws:iam::aws:policy/AdministratorAccess (string)",
	"iam:AttachRolePolicy ; aws:CalledVia = sso.amazonaws.com (stringList) ; iam:PolicyARN = arn:aws:iam::aws:policy/ReadOnlyAccess (string)",
	"iam:AttachRolePolicy ; aws:CalledVia = sso.amazonaws.com (stringList) ; iam:PolicyARN = arn:aws:iam::aws:policy/IAMFullAccess (string)",
	"iam:AttachRolePolicy iam:DetachRolePolicy ; aws:CalledVia = cloudformation.amazonaws.com (stringList) ; aws:ViaAWSService = true (boolean) ; iam:PolicyARN = arn:aws:iam::aws:policy/AdministratorAccess (string)",
	"iam:AttachRolePolicy iam:DetachRolePolicy ; iam:PolicyARN = arn:aws:iam::aws:policy/AdministratorAccess (string)",
	"iam:CreateRole iam:PutRolePolicy ; aws:CalledVia = sso.amazonaws.com (stringList)",
	"iam:CreateSAMLProvider iam:GetSAMLProvider iam:UpdateSAMLProvider ; aws:CalledVia = sso.amazonaws.com (stringList)",
	"iam:CreateSAMLProvider iam:GetSAMLProvider iam:UpdateSAMLProvider",
	"iam:CreateSAMLProvider iam:UpdateSAMLProvider ; aws:CalledVia = cloudformation.amazonaws.com (stringList) ; aws:ViaAWSService = true (boolean)",
	"iam:DeleteSAMLProvider ; aws:CalledVia = sso.amazonaws.com (stringList)",
	// Chatbot の service-linked role
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = management.chatbot.amazonaws.com (string)",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = config.amazonaws.com (string)",
	"iam:GetRole iam:UpdateRole",
	"iam:DeleteServiceLinkedRole iam:TagRole iam:UntagRole iam:UpdateRoleDescription iam:ListRoleTags",
	"iam:GetRole",
	"iam:UpdateRole iam:CreateServiceLinkedRole",
	// workload の権限の policy と permissions boundary
	"$manage",
	"$manage",
	"$manage",
	"$manage",
	"$manage",
	"$manage",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload-read (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload-2 (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload-read-2 (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload-3 (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/boundary-ops-notification (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload-read (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload-read-2 (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload-2 (string)",
	"iam:AttachRolePolicy ; iam:PolicyARN = $policy/apply-workload-3 (string)",
	"iam:GetPolicy iam:GetPolicyVersion",
	"iam:GetPolicy iam:GetPolicyVersion",
	"iam:GetPolicy iam:GetPolicyVersion",
	"iam:GetPolicy iam:GetPolicyVersion",
	"sns:GetTopicAttributes sns:ListTagsForResource",
	"sns:GetTopicAttributes",
	"sns:GetTopicAttributes sns:ListTagsForResource",
	"sns:SetTopicAttributes",
	"kms:DescribeKey ; kms:KeySpec = SYMMETRIC_DEFAULT (string) ; kms:KeyUsage = ENCRYPT_DECRYPT (string) ; kms:KeyOrigin = AWS_KMS (string) ; kms:MultiRegion = false (boolean)",
	"kms:DescribeKey ; kms:KeySpec = RSA_2048 (string) ; kms:KeyUsage = SIGN_VERIFY (string) ; kms:KeyOrigin = AWS_KMS (string) ; kms:MultiRegion = false (boolean)",
	"iam:CreatePolicyVersion iam:DeletePolicy",
	"iam:CreatePolicyVersion iam:DeletePolicy",
	"iam:CreatePolicyVersion iam:DeletePolicy",
	"iam:CreatePolicyVersion iam:DeletePolicy",
	"iam:CreatePolicyVersion iam:DeletePolicy",
	"iam:CreateRole iam:PassRole",
	"iam:DeleteRolePermissionsBoundary",
	"kms:CreateKey kms:PutKeyPolicy ; kms:BypassPolicyLockoutSafetyCheck = true (boolean)",
	"ssm:GetParameter",
	"ssm:GetParameter",
	"iam:CreateRole iam:PutRolePolicy iam:DeleteRole ; iam:PermissionsBoundary = $policy/boundary-ops-notification (string)",
	"iam:CreateRole iam:PutRolePolicy",
	"iam:CreateRole ; iam:PermissionsBoundary = $policy/boundary-ops-notification (string)",
	"iam:PassRole ; iam:PassedToService = scheduler.amazonaws.com (string)",
	"iam:PassRole ; iam:PassedToService = lambda.amazonaws.com (string)",
	"sns:CreateTopic sns:SetTopicAttributes",
	"sns:DeleteTopic sns:Subscribe",
	"kms:ScheduleKeyDeletion",
	"iam:GetRole",
	"config:PutConfigurationRecorder config:StartConfigurationRecorder config:DescribeConfigurationRecorders ; aws:RequestedRegion = ap-northeast-1 (string)",
	"config:PutConfigurationRecorder config:DescribeConfigurationRecorders ; aws:RequestedRegion = af-south-1 (string)",
	"config:DeleteConfigurationRecorder config:StopConfigurationRecorder ; aws:RequestedRegion = ap-northeast-1 (string)",
	"access-analyzer:CreateAnalyzer access-analyzer:GetAnalyzer ; aws:RequestedRegion = ap-northeast-1 (string)",
	"access-analyzer:DeleteAnalyzer ; aws:RequestedRegion = ap-northeast-1 (string)",
	"iam:PassRole ; iam:PassedToService = config.amazonaws.com (string)",
	"iam:CreateServiceLinkedRole ; iam:AWSServiceName = config.amazonaws.com (string)",
	"iam:DeleteServiceLinkedRole",
	"ec2:EnableEbsEncryptionByDefault ec2:ModifyVpcBlockPublicAccessOptions ; ec2:Region = ap-northeast-1 (string) ; aws:RequestedRegion = ap-northeast-1 (string)",
	"ec2:DisableEbsEncryptionByDefault ; ec2:Region = ap-northeast-1 (string) ; aws:RequestedRegion = ap-northeast-1 (string)",
	"ec2:EnableEbsEncryptionByDefault ; ec2:Region = af-south-1 (string) ; aws:RequestedRegion = af-south-1 (string)",
	"config:PutDeliveryChannel config:PutRetentionConfiguration elasticmapreduce:PutBlockPublicAccessConfiguration ; aws:RequestedRegion = ap-northeast-1 (string)",
	"config:PutDeliveryChannel elasticmapreduce:PutBlockPublicAccessConfiguration ; aws:RequestedRegion = af-south-1 (string)",
	"s3:PutAccountPublicAccessBlock",
	"config:DeleteDeliveryChannel config:DeleteRetentionConfiguration ; aws:RequestedRegion = ap-northeast-1 (string)",
	"config:DescribeConfigurationRecorders config:DescribeConfigurationRecorderStatus ; aws:RequestedRegion = ap-northeast-1 (string)",
	"config:DescribeConfigurationRecorders ; aws:RequestedRegion = af-south-1 (string)",
	"access-analyzer:GetAnalyzer ; aws:RequestedRegion = ap-northeast-1 (string)",
	"access-analyzer:CreateAnalyzer ; aws:RequestedRegion = ap-northeast-1 (string)",
	// budgets と Cost Anomaly Detection
	"budgets:ViewBudget budgets:ListTagsForResource",
	"ce:GetAnomalyMonitors ce:ListTagsForResource",
	"ce:GetAnomalySubscriptions ce:ListTagsForResource",
	"budgets:ModifyBudget",
	"budgets:ViewBudget budgets:ListTagsForResource",
	"ce:CreateAnomalyMonitor ce:CreateAnomalySubscription",
	"ce:UpdateAnomalyMonitor ce:DeleteAnomalyMonitor",
	"ce:UpdateAnomalySubscription ce:DeleteAnomalySubscription",
	"ce:UpdateAnomalyMonitor ce:DeleteAnomalyMonitor ce:UntagResource ; aws:ResourceTag/tabp:bootstrap = true (string)",
	"ce:UpdateAnomalySubscription ce:DeleteAnomalySubscription ce:UntagResource ; aws:ResourceTag/tabp:bootstrap = true (string)",
	"budgets:ModifyBudget",
	"budgets:ModifyBudget",
	"ce:CreateAnomalyMonitor ce:CreateAnomalySubscription",
	"ce:UpdateAnomalyMonitor ce:DeleteAnomalyMonitor",
	"ce:UpdateAnomalySubscription ce:DeleteAnomalySubscription",
	// unlock-identity の role
	"s3:ListBucket ; s3:prefix = identity/terraform.tfstate.tflock (string)",
	"s3:GetObject s3:DeleteObject",
	"s3:ListBucket ; s3:prefix = identity/terraform.tfstate (string)",
	"s3:PutObject s3:DeleteObjectVersion",
	"s3:GetObject s3:PutObject s3:DeleteObject",
	"kms:Decrypt",
	// unlock の role
	"s3:ListBucket ; s3:prefix = workload/terraform.tfstate.tflock (string)",
	"s3:GetObject s3:DeleteObject",
	"s3:ListBucket ; s3:prefix = identity/terraform.tfstate.tflock (string)",
	"s3:PutObject s3:DeleteObjectVersion",
	"s3:GetObject s3:DeleteObject",
	"s3:GetObject s3:PutObject s3:DeleteObject",
	"kms:Decrypt",
	// 鍵の性質の条件で限った作成と設定（governance-4 が付いている構成）
	"kms:CreateKey ; kms:KeySpec = SYMMETRIC_DEFAULT (string) ; kms:KeyUsage = ENCRYPT_DECRYPT (string) ; kms:KeyOrigin = AWS_KMS (string) ; kms:MultiRegion = false (boolean) ; kms:BypassPolicyLockoutSafetyCheck = false (boolean)",
	"kms:CreateKey ; kms:KeySpec = RSA_2048 (string) ; kms:KeyUsage = SIGN_VERIFY (string) ; kms:KeyOrigin = AWS_KMS (string) ; kms:MultiRegion = false (boolean) ; kms:BypassPolicyLockoutSafetyCheck = false (boolean)",
	// 鍵の性質の条件で限った作成と設定（governance-4 が付いていない構成）
	"kms:CreateKey ; kms:KeySpec = SYMMETRIC_DEFAULT (string) ; kms:KeyUsage = ENCRYPT_DECRYPT (string) ; kms:KeyOrigin = AWS_KMS (string) ; kms:MultiRegion = false (boolean) ; kms:BypassPolicyLockoutSafetyCheck = false (boolean)",
	"kms:DescribeKey kms:CreateAlias kms:EnableKeyRotation kms:PutKeyPolicy ; kms:KeySpec = SYMMETRIC_DEFAULT (string) ; kms:KeyUsage = ENCRYPT_DECRYPT (string) ; kms:KeyOrigin = AWS_KMS (string) ; kms:MultiRegion = false (boolean) ; kms:BypassPolicyLockoutSafetyCheck = false (boolean)",
}

func parseRowActions(t *testing.T, entry string) ([]string, []string) {
	t.Helper()

	parts := strings.Split(entry, " ; ")
	actions := strings.Fields(permExpand.Replace(parts[0]))

	var context []string

	for _, c := range parts[1:] {
		key, rest, ok := strings.Cut(c, " = ")
		require.True(t, ok, c)

		value, typ, ok := strings.Cut(rest, " (")
		require.True(t, ok, c)

		context = append(context, "ContextKeyName="+key+",ContextKeyValues="+permExpand.Replace(value)+",ContextKeyType="+strings.TrimSuffix(typ, ")"))
	}

	return actions, context
}

func expand(descs []string, prefix string) []string {
	out := make([]string, 0, len(descs))
	for _, d := range descs {
		out = append(out, prefix+permExpand.Replace(d))
	}

	return out
}

func simActions(args []string) []string {
	i := slices.Index(args, "--action-names")
	j := slices.Index(args, "--output")

	if i < 0 || j < i {
		return nil
	}

	return args[i+1 : j]
}

func simResult(actions []string, decision string) awsResult {
	results := make([]map[string]string, 0, len(actions))
	for _, a := range actions {
		results = append(results, map[string]string{"EvalActionName": a, "EvalDecision": decision, "EvalResourceName": "r"})
	}

	b, _ := json.Marshal(map[string]any{"EvaluationResults": results})

	return okResult(string(b))
}

func tableHandler(n names, rows []simRow) func(args []string) (awsResult, bool) {
	wants := map[string]string{}
	for _, r := range rows {
		wants[strings.Join(r.args(n), " ")] = r.want
	}

	return func(args []string) (awsResult, bool) {
		want, ok := wants[strings.Join(args[:len(args)-4], " ")]
		if !ok {
			return awsResult{}, false
		}

		return simResult(simActions(args), want), true
	}
}

func allRows(n names, sk string) []simRow {
	var rows []simRow
	for _, s := range permissionSections(n, sk, "", testInstance, testOrg) {
		rows = append(append(append(rows, s.rows...), s.gated...), s.absentRows...)
	}

	return rows
}

// roleDocsHandler は、role の policy の文書を読む呼び出しに応答する。inline policy は無く、responses に無い role には
// managed policy が付いておらず、managed policy の文書は文を持たない。
func roleDocsHandler(args []string) (awsResult, bool) {
	switch {
	case slices.Contains(args, "list-role-policies"):
		return okResult(`{"PolicyNames":[]}`), true
	case slices.Contains(args, "list-attached-role-policies"):
		return okResult(noneAttached), true
	case slices.Contains(args, "get-policy"):
		return okResult(`{"Policy":{"DefaultVersionId":"v1"}}`), true
	case slices.Contains(args, "get-policy-version"):
		return okResult(`{"PolicyVersion":{"Document":{"Version":"2012-10-17","Statement":[]}}}`), true
	}

	return awsResult{}, false
}

func orElse(first, second func([]string) (awsResult, bool)) func([]string) (awsResult, bool) {
	return func(args []string) (awsResult, bool) {
		if r, ok := first(args); ok {
			return r, true
		}

		return second(args)
	}
}

func withMissing(t *testing.T, handler func([]string) (awsResult, bool), keys ...string) func([]string) (awsResult, bool) {
	t.Helper()

	return func(args []string) (awsResult, bool) {
		r, ok := handler(args)
		if !ok || !slices.Contains(args, "simulate-principal-policy") {
			return r, ok
		}

		var v map[string][]map[string]any
		require.NoError(t, json.Unmarshal(r.stdout, &v))

		for _, e := range v["EvaluationResults"] {
			e["MissingContextValues"] = keys
		}

		b, err := json.Marshal(v)
		require.NoError(t, err)

		return okResult(string(b)), true
	}
}

func permFake(t *testing.T, identity, apply awsResult) *fakeAWS {
	t.Helper()

	n := testNames("")

	// 鍵の性質の条件の区分は、条件つきの行と absentRows が同じ引数の行を逆の判定で持つ。governance-4 が付いていれば
	// 条件つきの行の判定を、付いていなければ absentRows の判定を返す。
	rows := allRows(n, testKeyARN)
	if strings.Contains(string(identity.stdout), "-governance-4") {
		rows = append(rows, keyPropertyGatedRows(n)...)
	}

	return &fakeAWS{t: t, responses: map[string]awsResult{
		jsonKey("kms", "describe-key", "--key-id", testAlias): okResult(describeKeyBody),
		listInstancesKey:    okResult(listInstancesBody),
		attachedIdentityKey: identity,
		attachedApplyKey:    apply,
	}, handler: orElse(tableHandler(n, rows), roleDocsHandler)}
}

// keyPropertyGatedRows は、鍵の性質の条件の区分の、governance-4 が付いているときだけ評価する行。
func keyPropertyGatedRows(n names) []simRow {
	for _, s := range permissionSections(n, testKeyARN, "", testInstance, testOrg) {
		if s.gate == gateEc2Report {
			return s.gated
		}
	}

	return nil
}

func docsUnreadable(role, reason string) string {
	return "NG  " + role + ": policy の文書を読めないので、足りない context を行に関わる文に絞れない（" + reason + "）"
}

// permExpected は、permissions の出力の行。governance・delegated・identityCenter・workload・budgets は条件つきの確認の
// 区分の末尾の行（nil なら条件つきの確認をすべて ok とする）。keyProperty は governance-4 が付いていないときだけ評価する
// 行の区分の行（省けば、付いていない構成としてすべて ok とする）。
func permExpected(governance, delegated, identityCenter, workload, budgets []string, keyProperty ...string) []string {
	out := []string{"# S3 と IAM"}
	out = append(out, expand(permS3Descs, "ok  ")...)
	out = append(append(out, "# state の鍵"), expand(permKeyDescs, "ok  ")...)
	out = append(append(out, "# 統制の構成物と apply-identity の policy（deployment-identity/ADR-0201 決定3・5・7・22）"), expand(permGovernanceDescs, "ok  ")...)

	if governance == nil {
		governance = expand(permGovernanceGatedDescs, "ok  ")
	}

	out = append(append(out, governance...), "# 委任管理者の指定（deployment-identity/ADR-0201 決定7・21、repository-wide/ADR-0209 決定4）")
	out = append(out, expand(permDelegatedDescs, "ok  ")...)

	if delegated == nil {
		delegated = expand(permDelegatedGatedDescs, "ok  ")
	}

	out = append(append(out, delegated...), "# IAM Identity Center の permission set と割当（deployment-identity/ADR-0201 決定3・4・5・7・21）")
	out = append(out, expand(permIdentityCenterDescs, "ok  ")...)

	if identityCenter == nil {
		identityCenter = expand(permIdentityCenterGatedDescs, "ok  ")
	}

	out = append(append(out, identityCenter...), "# Chatbot の service-linked role（deployment-identity/ADR-0201 決定3）")
	out = append(append(out, expand(permSLRDescs, "ok  ")...), "# workload の権限の policy と permissions boundary（deployment-identity/ADR-0201 決定5・13-17）")
	out = append(out, expand(permWorkloadDescs, "ok  ")...)

	if workload == nil {
		workload = expand(permWorkloadGatedDescs, "ok  ")
	}

	out = append(append(out, workload...), "# budgets と Cost Anomaly Detection（deployment-identity/ADR-0201 決定13）")
	out = append(out, expand(permBudgetsDescs, "ok  ")...)

	if budgets == nil {
		budgets = expand(permBudgetsGatedDescs, "ok  ")
	}

	out = append(append(out, budgets...), "# unlock-identity の role")
	out = append(append(out, expand(permUnlockIdentityDescs, "ok  ")...), "# unlock の role")

	out = append(append(out, expand(permUnlockDescs, "ok  ")...), "# 鍵の性質の条件で限った作成と設定（deployment-identity/ADR-0201 決定3・4）")

	if keyProperty == nil {
		keyProperty = expand(permKeyPropertyDescs, "ok  ")
	}

	return append(out, keyProperty...)
}

func Test_ctxEntry(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "ContextKeyName=aws:SecureTransport,ContextKeyValues=true,ContextKeyType=boolean", ctxEntry("aws:SecureTransport", "true", "boolean"))
}

func Test_ctxList(t *testing.T) {
	t.Parallel()

	t.Run("値が1つなら、その値だけを ContextKeyValues に持つ stringList の entry", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "ContextKeyName=cloudformation:TargetRegion,ContextKeyValues=ap-northeast-1,ContextKeyType=stringList",
			ctxList("cloudformation:TargetRegion", "ap-northeast-1"))
	})

	t.Run("値が2つなら、`,` で区切って1つの ContextKeyValues に並べる", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "ContextKeyName=cloudformation:TargetRegion,ContextKeyValues=ap-northeast-1,us-west-2,ContextKeyType=stringList",
			ctxList("cloudformation:TargetRegion", "ap-northeast-1", "us-west-2"))
	})
}

func Test_ctxSummary(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"string の entry はキーと値": {"ContextKeyName=ec2:Region,ContextKeyValues=us-west-2,ContextKeyType=string", "ec2:Region=us-west-2"},
		"stringList の entry は値の `,` を残す": {"ContextKeyName=cloudformation:TargetRegion,ContextKeyValues=ap-northeast-1,us-west-2,ContextKeyType=stringList",
			"cloudformation:TargetRegion=ap-northeast-1,us-west-2"},
		"ContextKeyName で始まらなければそのまま": {"c1", "c1"},
		"ContextKeyValues が無ければそのまま":  {"ContextKeyName=k,ContextKeyType=string", "ContextKeyName=k,ContextKeyType=string"},
		"ContextKeyType が無ければそのまま":    {"ContextKeyName=k,ContextKeyValues=v", "ContextKeyName=k,ContextKeyValues=v"},
		"空文字列はそのまま":                   {"", ""},
		"値が `,ContextKeyType=` を含めば、最後の `,ContextKeyType=` で切る": {"ContextKeyName=k,ContextKeyValues=a,ContextKeyType=b,ContextKeyType=string",
			"k=a,ContextKeyType=b"},
		"キーが空なら、空のキーと値": {"ContextKeyName=,ContextKeyValues=v,ContextKeyType=string", "=v"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, ctxSummary(tc.in))
		})
	}
}

func Test_sim(t *testing.T) {
	t.Parallel()

	assert.Equal(t, simRow{want: allowed, role: "plan", resource: "*", actions: []string{"a", "b"}}, sim(allowed, "plan", "*", "a", "b"))
}

func Test_simCtx(t *testing.T) {
	t.Parallel()

	assert.Equal(t, simRow{want: explicitDeny, role: "apply", resource: "*", context: []string{"c"}, actions: []string{"a"}},
		simCtx(explicitDeny, "apply", "*", []string{"c"}, "a"))
}

func Test_simOmit(t *testing.T) {
	t.Parallel()

	assert.Equal(t, simRow{want: implicitDeny, role: "apply", resource: "*", context: []string{"c"}, omitted: []string{"k"}, actions: []string{"a"}},
		simOmit(implicitDeny, "apply", "*", []string{"c"}, []string{"k"}, "a"))
}

func Test_simRow_desc(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "plan arn:x: 2 件が allowed", sim(allowed, "plan", "arn:x", "a", "b").desc())
	assert.Equal(t, "plan arn:x [k=v; aws:CalledVia なし]: 1 件が implicitDeny",
		simOmit(implicitDeny, "plan", "arn:x", []string{ctxEntry("k", "v", "string")}, []string{"aws:CalledVia"}, "a").desc())

	r := sim(explicitDeny, "apply", "arn:x", "a")
	r.bucketPolicy = true
	assert.Equal(t, "apply arn:x（Bucket Policy を含む）: 1 件が explicitDeny", r.desc())

	t.Run("context ありなら、context を `[...]` で添える", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "plan arn:x [ec2:Region=us-west-2]: 1 件が implicitDeny",
			simCtx(implicitDeny, "plan", "arn:x", []string{ctxEntry("ec2:Region", "us-west-2", "string")}, "a").desc())
	})

	t.Run("複数 context と読めない entry は、`; ` で区切り、読めない entry はそのまま並べる", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "plan arn:x [k1=a,b; k2=true; c3]: 1 件が allowed",
			simCtx(allowed, "plan", "arn:x", []string{ctxList("k1", "a", "b"), ctxEntry("k2", "true", "boolean"), "c3"}, "a").desc())
	})
}

func Test_simRow_args(t *testing.T) {
	t.Parallel()

	n := testNames("")
	role := "arn:aws:iam::123456789012:role/tabp-admin-ci-plan"

	assert.Equal(t, []string{"iam", "simulate-principal-policy", "--policy-source-arn", role, "--resource-arns", "arn:x", "--action-names", "a", "b"},
		sim(allowed, "plan", "arn:x", "a", "b").args(n))

	assert.Equal(t, []string{"iam", "simulate-principal-policy", "--policy-source-arn", role, "--resource-arns", "arn:x", "--context-entries", "c1", "c2", "--action-names", "a"},
		simCtx(allowed, "plan", "arn:x", []string{"c1", "c2"}, "a").args(n), "context entry を1つの --context-entries に並べる")

	assert.Equal(t, []string{"iam", "simulate-principal-policy", "--policy-source-arn", role, "--resource-arns", "arn:x", "--context-entries",
		"ContextKeyName=k,ContextKeyValues=v1,v2,ContextKeyType=stringList", "--action-names", "a"},
		simCtx(allowed, "plan", "arn:x", []string{ctxList("k", "v1", "v2")}, "a").args(n), "stringList の entry は分けずに1つの引数として --context-entries に渡す")

	t.Run("文書が1つなら、要素1つの JSON の配列を1つの引数として simulate-custom-policy の --policy-input-list に渡す", func(t *testing.T) {
		t.Parallel()

		one := simCtx(allowed, "plan", "arn:x", []string{ctxList("k", "v1", "v2")}, "a", "b")
		one.docs = []string{`{"Version":"2012-10-17","Statement":[]}`}

		assert.Equal(t, []string{"iam", "simulate-custom-policy", "--policy-input-list", `["{\"Version\":\"2012-10-17\",\"Statement\":[]}"]`, "--resource-arns", "arn:x",
			"--context-entries", "ContextKeyName=k,ContextKeyValues=v1,v2,ContextKeyType=stringList", "--action-names", "a", "b"}, one.args(n))
	})

	t.Run("文書が2つでも引数は1つの JSON の配列で、role の ARN を渡さない", func(t *testing.T) {
		t.Parallel()

		two := sim(allowed, "plan", "arn:x", "a")
		two.docs = []string{`{"a":1}`, `{"b":2}`}

		assert.Equal(t, []string{"iam", "simulate-custom-policy", "--policy-input-list", `["{\"a\":1}","{\"b\":2}"]`, "--resource-arns", "arn:x", "--action-names", "a"}, two.args(n))
	})

	r := sim(allowed, "plan", "arn:x", "a")
	r.bucketPolicy, r.doc = true, `{"Statement":[]}`

	assert.Equal(t, []string{"iam", "simulate-principal-policy", "--policy-source-arn", role, "--caller-arn", role, "--resource-arns", "arn:x",
		"--resource-policy", `{"Statement":[]}`, "--resource-owner", testAccount, "--context-entries",
		"ContextKeyName=aws:PrincipalArn,ContextKeyValues=" + role + ",ContextKeyType=string",
		"ContextKeyName=aws:SecureTransport,ContextKeyValues=true,ContextKeyType=boolean", "--action-names", "a"}, r.args(n))
}

func Test_simCheck(t *testing.T) {
	t.Parallel()

	n := testNames("")
	row := sim(allowed, "plan", "arn:x", "s3:A", "s3:B")
	key := jsonKey(row.args(n)...)

	for name, tc := range map[string]struct {
		r    awsResult
		want verdict
	}{
		"すべて want なら ok": {simResult([]string{"s3:A", "s3:B"}, allowed), verdict{ok: true}},
		"順序が違っても ok":     {simResult([]string{"s3:B", "s3:A"}, allowed), verdict{ok: true}},
		"違う判定を並べる":       {simResult([]string{"s3:A", "s3:B"}, implicitDeny), verdict{reason: "違う判定: s3:A=implicitDeny s3:B=implicitDeny"}},
		"件数が足りない":        {simResult([]string{"s3:A"}, allowed), verdict{reason: "返った action が要求と一致しない（返った件数 1 / 2: s3:A）"}},
		"件数が多い":          {simResult([]string{"s3:A", "s3:B", "s3:C"}, allowed), verdict{reason: "返った action が要求と一致しない（返った件数 3 / 2: s3:A s3:B s3:C）"}},
		"重複して欠落":         {simResult([]string{"s3:A", "s3:A"}, allowed), verdict{reason: "返った action が要求と一致しない（返った件数 2 / 2: s3:A s3:A）"}},
		"別名":             {simResult([]string{"s3:A", "s3:b"}, allowed), verdict{reason: "返った action が要求と一致しない（返った件数 2 / 2: s3:A s3:b）"}},
		"0件":             {okResult(`{"EvaluationResults":[]}`), verdict{reason: "返った action が要求と一致しない（返った件数 0 / 2: なし）"}},
		"context を与えない行は、足りない context を判定に使わない": {okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":["s3:prefix"]},` +
			`{"EvalActionName":"s3:B","EvalDecision":"allowed"}]}`), verdict{ok: true}},
		"context を与えない行は、NG の理由に足りない context を添える": {okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"implicitDeny","MissingContextValues":["s3:prefix"]},` +
			`{"EvalActionName":"s3:B","EvalDecision":"allowed"}]}`), verdict{reason: "違う判定: s3:A=implicitDeny、足りない context: s3:prefix"}},
		"action の不一致にも足りない context を添える": {okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":["aws:x"]}]}`),
			verdict{reason: "返った action が要求と一致しない（返った件数 1 / 2: s3:A）、足りない context: aws:x"}},
		"足りない context が object": {okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":{"k":"v"}},` +
			`{"EvalActionName":"s3:B","EvalDecision":"allowed"}]}`), verdict{reason: "応答を読めない"}},
		"足りない context が文字列": {okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":"s3:prefix"},` +
			`{"EvalActionName":"s3:B","EvalDecision":"allowed"}]}`), verdict{reason: "応答を読めない"}},
		"足りない context が空・null なら ok": {okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":[]},` +
			`{"EvalActionName":"s3:B","EvalDecision":"allowed","MissingContextValues":null}]}`), verdict{ok: true}},
		"足りない context が文字列でない": {okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":[1]},` +
			`{"EvalActionName":"s3:B","EvalDecision":"allowed"}]}`), verdict{reason: "応答を読めない"}},
		"結果の配列が無い":       {okResult(`{}`), verdict{reason: "応答を読めない"}},
		"結果が object でない": {okResult(`{"EvaluationResults":["x"]}`), verdict{reason: "応答を読めない"}},
		"判定が文字列でない": {okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":1},{"EvalActionName":"s3:B","EvalDecision":"allowed"}]}`),
			verdict{reason: "応答を読めない"}},
		"空の応答":    {okResult(""), verdict{reason: "応答を読めない"}},
		"呼び出しの失敗": {failed("NoSuchEntity"), verdict{reason: "呼び出しが失敗: NoSuchEntity"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := verifyFake(t, map[string]awsResult{key: tc.r}, nil)

			v, err := simCheck(row, n).eval(newQuery(f.fn, testRegion))

			require.NoError(t, err)
			assert.Equal(t, tc.want, v)
		})
	}

	t.Run("unresolved なら aws を呼ばずに、それを理由とする NG", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, nil, nil)
		r := row
		r.unresolved = "読めない"

		v, err := simCheck(r, n).eval(newQuery(f.fn, testRegion))

		require.NoError(t, err)
		assert.Equal(t, verdict{reason: "読めない"}, v)
		assert.Empty(t, f.calls)
	})

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		_, err := simCheck(row, n).eval(newQuery(func(...string) awsResult { return awsResult{err: os.ErrNotExist} }, testRegion))

		require.ErrorIs(t, err, errAWSStart)
	})

	t.Run("文書を持つ行は、simulate-custom-policy の応答を同じ判定にかける", func(t *testing.T) {
		t.Parallel()

		r := row
		r.docs = []string{`{"a":1}`}

		f := verifyFake(t, map[string]awsResult{jsonKey(r.args(n)...): simResult([]string{"s3:A", "s3:B"}, implicitDeny)}, nil)

		v, err := simCheck(r, n).eval(newQuery(f.fn, testRegion))

		require.NoError(t, err)
		assert.Equal(t, verdict{reason: "違う判定: s3:A=implicitDeny s3:B=implicitDeny"}, v)
	})

	t.Run("Bucket Policy と文書を併せ持つ行は、aws を呼ばずに NG", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, nil, nil)
		r := row
		r.bucketPolicy, r.doc, r.docs = true, `{"Statement":[]}`, []string{`{"a":1}`}

		v, err := simCheck(r, n).eval(newQuery(f.fn, testRegion))

		require.NoError(t, err)
		assert.Equal(t, verdict{reason: "Bucket Policy を含む行は、plan の文書では評価しない"}, v)
		assert.Empty(t, f.calls)
	})

	for name, r := range map[string]simRow{
		"context を与えた行":      simCtx(allowed, "plan", "arn:x", []string{"c"}, "s3:A", "s3:B"),
		"Bucket Policy を含む行": {want: allowed, role: "plan", resource: "arn:x", actions: []string{"s3:A", "s3:B"}, bucketPolicy: true, doc: `{"Statement":[]}`},
	} {
		for cname, tc := range map[string]struct {
			body string
			want verdict
		}{
			"足りない context があれば NG": {`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":["s3:prefix"]},` +
				`{"EvalActionName":"s3:B","EvalDecision":"allowed","MissingContextValues":["aws:x","aws:y"]}]}`, verdict{reason: "評価に足りない context: s3:prefix aws:x aws:y"}},
			"足りない context と違う判定が同時なら、足りない context を先に報告する": {`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"implicitDeny","MissingContextValues":["aws:x"]},` +
				`{"EvalActionName":"s3:B","EvalDecision":"allowed"}]}`, verdict{reason: "評価に足りない context: aws:x"}},
			"足りない context が空なら ok": {`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":[]},` +
				`{"EvalActionName":"s3:B","EvalDecision":"allowed"}]}`, verdict{ok: true}},
		} {
			t.Run(name+"で、"+cname, func(t *testing.T) {
				t.Parallel()

				f := verifyFake(t, map[string]awsResult{jsonKey(r.args(n)...): okResult(tc.body)}, nil)

				v, err := simCheck(r, n).eval(newQuery(f.fn, testRegion))

				require.NoError(t, err)
				assert.Equal(t, tc.want, v)
			})
		}
	}

	// s3:A に当たる文は s3:prefix を、当たらない文は aws:unrelated を条件に持つ。
	roleDoc := `{"Statement":[{"Effect":"Allow","Action":"s3:A","Resource":"arn:x","Condition":{"StringLike":{"s3:prefix":"p/*"}}},` +
		`{"Effect":"Allow","Action":"ec2:DescribeInstances","Resource":"*","Condition":{"Bool":{"aws:unrelated":"true"}}}]}`
	// s3:A に当たる文が、行がわざと与えないキー aws:omitted を条件に持つ。
	omitDoc := `{"Statement":[{"Effect":"Allow","Action":"s3:A","Resource":"arn:x","Condition":{"StringLike":{"aws:omitted":"x"}}}]}`
	missing := func(k string) awsResult {
		return okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":["` + k + `"]},` +
			`{"EvalActionName":"s3:B","EvalDecision":"allowed"}]}`)
	}

	for name, tc := range map[string]struct {
		contextDocs []string
		docs        []string
		r           awsResult
		want        verdict
	}{
		"role の文書の、行に当たらない文のキーだけが足りなければ ok": {[]string{roleDoc}, nil, missing("aws:unrelated"), verdict{ok: true}},
		"role の文書の、行に当たる文のキーが足りなければ、そのキーで NG": {[]string{roleDoc}, nil, missing("s3:prefix"),
			verdict{reason: "評価に足りない context: s3:prefix"}},
		"role の文書が nil なら絞らずに NG":            {nil, nil, missing("aws:unrelated"), verdict{reason: "評価に足りない context: aws:unrelated"}},
		"role の文書が空の一覧なら、足りない context を数えない": {[]string{}, nil, missing("s3:prefix"), verdict{ok: true}},
		"行に当たる文のキーでも、わざと与えないキーだけが足りなければ ok":  {[]string{omitDoc}, nil, missing("aws:omitted"), verdict{ok: true}},
		"わざと与えないキーは、大文字小文字が違っても数えない":         {[]string{omitDoc}, nil, missing("AWS:Omitted"), verdict{ok: true}},
		"文書を持つ行は、role の文書ではなく行の文書で絞る": {[]string{`{"Statement":[]}`}, []string{roleDoc}, missing("s3:prefix"),
			verdict{reason: "評価に足りない context: s3:prefix"}},
	} {
		t.Run("context を与えた行で、"+name, func(t *testing.T) {
			t.Parallel()

			r := simOmit(allowed, "plan", "arn:x", []string{"c"}, []string{"aws:omitted"}, "s3:A", "s3:B")
			r.contextDocs, r.docs = tc.contextDocs, tc.docs

			f := verifyFake(t, map[string]awsResult{jsonKey(r.args(n)...): tc.r}, nil)

			v, err := simCheck(r, n).eval(newQuery(f.fn, testRegion))

			require.NoError(t, err)
			assert.Equal(t, tc.want, v)
		})
	}

	t.Run("最初に起動する aws の引数を calls に持ち、起動しない行は持たない", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, [][]string{row.args(n)}, simCheck(row, n).calls)
		unresolved := row
		unresolved.unresolved = "読めない"
		assert.Nil(t, simCheck(unresolved, n).calls)
		docBucket := simRow{want: allowed, role: "plan", resource: "arn:x", actions: []string{"s3:A"}, bucketPolicy: true, doc: "{}", docs: []string{"{}"}}
		assert.Nil(t, simCheck(docBucket, n).calls, "plan の文書で Bucket Policy の行は評価しない")
		bucket := docBucket
		bucket.docs = nil
		assert.Equal(t, [][]string{bucket.args(n)}, simCheck(bucket, n).calls)
		planDoc := row
		planDoc.docs = []string{`{"Statement":[]}`}
		assert.Equal(t, "simulate-custom-policy", simCheck(planDoc, n).calls[0][1], "plan の文書の行は simulate-custom-policy を先に起動する")
		assert.Equal(t, [][]string{planDoc.args(n)}, simCheck(planDoc, n).calls)
	})
}

func Test_attachedNames(t *testing.T) {
	t.Parallel()

	key := jsonKey("iam", "list-attached-role-policies", "--role-name", "r")

	for name, tc := range map[string]struct {
		r          awsResult
		want       []string
		wantReason string
	}{
		"名前を並べ替えて返す": {okResult(`{"AttachedPolicies":[{"PolicyName":"b"},{"PolicyName":"a"}]}`), []string{"a", "b"}, ""},
		"空":          {okResult(noneAttached), []string{}, ""},
		"呼び出しの失敗":    {failed("denied"), nil, "呼び出しが失敗: denied"},
		"配列が無い":      {okResult(`{}`), nil, "応答を読めない"},
		"空の応答":       {okResult(""), nil, "応答を読めない"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := verifyFake(t, map[string]awsResult{key: tc.r}, nil)

			got, reason, err := attachedNames(newQuery(f.fn, testRegion), "r")

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.wantReason, reason)
		})
	}
}

func Test_liveRoleDocuments(t *testing.T) {
	t.Parallel()

	const (
		managedARN = "arn:aws:iam::123456789012:policy/m"
		secondARN  = "arn:aws:iam::123456789012:policy/n"
	)

	var (
		listInline  = jsonKey("iam", "list-role-policies", "--role-name", "r")
		getInline   = jsonKey("iam", "get-role-policy", "--role-name", "r", "--policy-name", "i")
		listManaged = jsonKey("iam", "list-attached-role-policies", "--role-name", "r")
		getPolicy   = jsonKey("iam", "get-policy", "--policy-arn", managedARN)
		getVersion  = jsonKey("iam", "get-policy-version", "--policy-arn", managedARN, "--version-id", "v2")
		getPolicyN  = jsonKey("iam", "get-policy", "--policy-arn", secondARN)
		getVersionN = jsonKey("iam", "get-policy-version", "--policy-arn", secondARN, "--version-id", "v1")
	)

	good := map[string]awsResult{
		listInline: okResult(`{"PolicyNames":["i"]}`),
		getInline:  okResult(`{"RoleName":"r","PolicyName":"i","PolicyDocument":{"Statement":[{"Sid":"i"}]}}`),
		listManaged: okResult(`{"AttachedPolicies":[{"PolicyName":"n","PolicyArn":"` + secondARN + `"},` +
			`{"PolicyName":"m","PolicyArn":"` + managedARN + `"}]}`),
		getPolicy:   okResult(`{"Policy":{"PolicyName":"m","DefaultVersionId":"v2"}}`),
		getVersion:  okResult(`{"PolicyVersion":{"VersionId":"v2","Document":{"Statement":[{"Sid":"m"}]}}}`),
		getPolicyN:  okResult(`{"Policy":{"PolicyName":"n","DefaultVersionId":"v1"}}`),
		getVersionN: okResult(`{"PolicyVersion":{"VersionId":"v1","Document":{"Statement":[{"Sid":"n"}]}}}`),
	}
	allCalls := []string{listInline, getInline, listManaged, getPolicyN, getVersionN, getPolicy, getVersion}

	t.Run("inline policy と managed policy の既定の版の文書を、この順に返す", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, good, nil)

		docs, reason, err := liveRoleDocuments(newQuery(f.fn, testRegion), "r")

		require.NoError(t, err)
		assert.Empty(t, reason)
		assert.Equal(t, []string{`{"Statement":[{"Sid":"i"}]}`, `{"Statement":[{"Sid":"n"}]}`, `{"Statement":[{"Sid":"m"}]}`}, docs)
		assert.Equal(t, allCalls, f.calls, "inline policy を managed policy より先に、managed policy を付いた順に読む")
	})

	t.Run("managed policy が名前の順に付いていても、付いた順に読む", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, good, map[string]awsResult{
			listManaged: okResult(`{"AttachedPolicies":[{"PolicyName":"m","PolicyArn":"` + managedARN + `"},` +
				`{"PolicyName":"n","PolicyArn":"` + secondARN + `"}]}`),
		})

		docs, reason, err := liveRoleDocuments(newQuery(f.fn, testRegion), "r")

		require.NoError(t, err)
		assert.Empty(t, reason)
		assert.Equal(t, []string{`{"Statement":[{"Sid":"i"}]}`, `{"Statement":[{"Sid":"m"}]}`, `{"Statement":[{"Sid":"n"}]}`}, docs)
		assert.Equal(t, []string{listInline, getInline, listManaged, getPolicy, getVersion, getPolicyN, getVersionN}, f.calls)
	})

	t.Run("policy が1つも無ければ、nil ではない空の一覧", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, map[string]awsResult{listInline: okResult(`{"PolicyNames":[]}`), listManaged: okResult(noneAttached)}, nil)

		docs, reason, err := liveRoleDocuments(newQuery(f.fn, testRegion), "r")

		require.NoError(t, err)
		assert.Empty(t, reason)
		assert.NotNil(t, docs)
		assert.Empty(t, docs)
	})

	for name, tc := range map[string]struct {
		key    string
		r      awsResult
		reason string
	}{
		"list-role-policies の失敗":          {listInline, failed("denied"), "呼び出しが失敗: denied"},
		"list-role-policies の空の応答":        {listInline, okResult(""), "応答を読めない"},
		"PolicyNames が無い":                 {listInline, okResult(`{}`), "list-role-policies の応答を読めない"},
		"PolicyNames が object":            {listInline, okResult(`{"PolicyNames":{"i":1}}`), "list-role-policies の応答を読めない"},
		"PolicyNames の要素が文字列でない":          {listInline, okResult(`{"PolicyNames":[1]}`), "list-role-policies の応答を読めない"},
		"PolicyNames が文字列":                {listInline, okResult(`{"PolicyNames":"i"}`), "list-role-policies の応答を読めない"},
		"get-role-policy の失敗":             {getInline, failed("NoSuchEntity"), "呼び出しが失敗: NoSuchEntity"},
		"PolicyDocument が無い":              {getInline, okResult(`{"PolicyName":"i"}`), "get-role-policy の応答を読めない"},
		"PolicyDocument が object でない":     {getInline, okResult(`{"PolicyDocument":"%7B%7D"}`), "get-role-policy の応答を読めない"},
		"list-attached-role-policies の失敗": {listManaged, failed("denied"), "呼び出しが失敗: denied"},
		"AttachedPolicies が無い":            {listManaged, okResult(`{}`), "list-attached-role-policies の応答を読めない"},
		"AttachedPolicies が配列でない":         {listManaged, okResult(`{"AttachedPolicies":{"PolicyArn":"` + managedARN + `"}}`), "list-attached-role-policies の応答を読めない"},
		"PolicyArn が無い":                   {listManaged, okResult(`{"AttachedPolicies":[{"PolicyName":"m"}]}`), "list-attached-role-policies の応答を読めない"},
		"get-policy の失敗":                  {getPolicyN, failed("NoSuchEntity"), "呼び出しが失敗: NoSuchEntity"},
		"DefaultVersionId が無い":            {getPolicyN, okResult(`{"Policy":{"PolicyName":"n"}}`), "get-policy の応答を読めない"},
		"get-policy-version の失敗":          {getVersionN, failed("NoSuchEntity"), "呼び出しが失敗: NoSuchEntity"},
		"Document が無い":                    {getVersionN, okResult(`{"PolicyVersion":{"VersionId":"v1"}}`), "get-policy-version の応答を読めない"},
		"Document が object でない":           {getVersionN, okResult(`{"PolicyVersion":{"Document":"%7B%7D"}}`), "get-policy-version の応答を読めない"},
	} {
		t.Run(name+"なら、文書を返さずに理由を返し、その後の呼び出しをしない", func(t *testing.T) {
			t.Parallel()

			f := verifyFake(t, good, map[string]awsResult{tc.key: tc.r})

			docs, reason, err := liveRoleDocuments(newQuery(f.fn, testRegion), "r")

			require.NoError(t, err)
			assert.Nil(t, docs)
			assert.Equal(t, tc.reason, reason)
			assert.Equal(t, allCalls[:slices.Index(allCalls, tc.key)+1], f.calls, "失敗した呼び出しで履歴が終わる")
		})
	}

	for _, op := range []string{"list-role-policies", "get-role-policy", "list-attached-role-policies", "get-policy", "get-policy-version"} {
		t.Run(op+" で aws を起動できなければ errAWSStart", func(t *testing.T) {
			t.Parallel()

			f := verifyFake(t, good, nil)
			q := newQuery(func(args ...string) awsResult {
				if args[1] == op {
					return awsResult{err: os.ErrNotExist}
				}

				return f.fn(args...)
			}, testRegion)

			_, _, err := liveRoleDocuments(q, "r")

			require.ErrorIs(t, err, errAWSStart)
		})
	}
}

func Test_documentString(t *testing.T) {
	t.Parallel()

	t.Run("object なら JSON の文字列", func(t *testing.T) {
		t.Parallel()

		got, ok := documentString(map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{"Effect": "Deny"}}})

		require.True(t, ok)
		assert.JSONEq(t, `{"Version":"2012-10-17","Statement":[{"Effect":"Deny"}]}`, got)
	})

	for name, v := range map[string]any{
		"文字列": `{"Statement":[]}`,
		"配列":  []any{map[string]any{}},
		"nil": nil,
		"数":   1.0,
		"真偽値": true,
	} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()

			got, ok := documentString(v)

			assert.False(t, ok)
			assert.Empty(t, got)
		})
	}
}

func Test_governanceGate(t *testing.T) {
	t.Parallel()

	n := testNames("")

	for name, tc := range map[string]struct {
		r                awsResult
		state, delegated gateState
	}{
		"3つが付いていれば attached":                       {okResult(governanceAttached), gateAttached, gateAttached},
		"統制とメンバーの role の policy だけなら委任管理者は absent": {okResult(`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-identity-governance"},{"PolicyName":"tabp-admin-ci-apply-identity-members"}]}`), gateAttached, gateAbsent},
		"統制の policy だけなら unknown":                  {okResult(`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-identity-governance"}]}`), gateUnknown, gateAbsent},
		"メンバーの role の policy だけなら unknown":         {okResult(`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-identity-members"}]}`), gateUnknown, gateAbsent},
		"委任管理者の policy だけなら統制は absent":             {okResult(`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-identity-governance-2"}]}`), gateAbsent, gateAttached},
		"付いていなければ absent":                          {okResult(noneAttached), gateAbsent, gateAbsent},
		"manage だけなら absent":                       {okResult(`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-identity-manage"}]}`), gateAbsent, gateAbsent},
		"一覧が配列でなければ unknown":                       {okResult(`{"AttachedPolicies":{"PolicyName":"tabp-admin-ci-apply-identity-governance"}}`), gateUnknown, gateUnknown},
		"空の応答なら unknown":                           {okResult(""), gateUnknown, gateUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, d, err := governanceGate(newQuery(verifyFake(t, map[string]awsResult{attachedIdentityKey: tc.r}, nil).fn, testRegion), n)

			require.NoError(t, err)
			assert.Equal(t, tc.state, g.state)
			assert.Equal(t, tc.delegated, d.state)
		})
	}

	t.Run("読めなければ unknown で、NG の確認を持つ", func(t *testing.T) {
		t.Parallel()

		g, d, err := governanceGate(newQuery(verifyFake(t, map[string]awsResult{attachedIdentityKey: failed("denied")}, nil).fn, testRegion), n)

		require.NoError(t, err)
		assert.Equal(t, gateUnknown, g.state)
		assert.Equal(t, gateUnknown, d.state)
		assert.Nil(t, d.ng.eval, "NG は統制の側だけが持つ")

		v, _ := g.ng.eval(nil)
		assert.Equal(t, "apply-identity: list-attached-role-policies を読めないので、統制の policy とメンバーの role の policy が付いているかを決められない", g.ng.desc)
		assert.Equal(t, verdict{reason: "呼び出しが失敗: denied"}, v)
	})

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		_, _, err := governanceGate(newQuery(func(...string) awsResult { return awsResult{err: os.ErrNotExist} }, testRegion), n)

		require.ErrorIs(t, err, errAWSStart)
	})
}

func Test_workloadGate(t *testing.T) {
	t.Parallel()

	n := testNames("")

	for name, tc := range map[string]struct {
		r     awsResult
		state gateState
	}{
		"5つちょうどなら attached": {okResult(workloadAttached), gateAttached},
		"付いていなければ absent":   {okResult(noneAttached), gateAbsent},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, err := workloadGate(newQuery(verifyFake(t, map[string]awsResult{attachedApplyKey: tc.r}, nil).fn, testRegion), n)

			require.NoError(t, err)
			assert.Equal(t, tc.state, g.state)
		})
	}

	for name, tc := range map[string]struct {
		r          awsResult
		wantDesc   string
		wantReason string
	}{
		"読めなければ unknown":    {failed("denied"), "apply: list-attached-role-policies を読めないので、workload の5つの policy が付いているかを決められない", "呼び出しが失敗: denied"},
		"応答が読めなければ unknown": {okResult(`{"AttachedPolicies":"x"}`), "apply: list-attached-role-policies を読めないので、workload の5つの policy が付いているかを決められない", "応答を読めない"},
		"1つだけなら unknown": {okResult(`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-workload"}]}`),
			"apply の role に付く managed policy が workload の5つの policy ではない", "tabp-admin-ci-apply-workload"},
		"workload-2 が無ければ unknown": {okResult(`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-workload"},{"PolicyName":"tabp-admin-ci-apply-workload-read"},{"PolicyName":"tabp-admin-ci-apply-workload-read-2"}]}`),
			"apply の role に付く managed policy が workload の5つの policy ではない", "tabp-admin-ci-apply-workload、tabp-admin-ci-apply-workload-read、tabp-admin-ci-apply-workload-read-2"},
		"workload-read-2 が無ければ unknown": {okResult(`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-workload"},{"PolicyName":"tabp-admin-ci-apply-workload-2"},{"PolicyName":"tabp-admin-ci-apply-workload-read"}]}`),
			"apply の role に付く managed policy が workload の5つの policy ではない", "tabp-admin-ci-apply-workload、tabp-admin-ci-apply-workload-2、tabp-admin-ci-apply-workload-read"},
		"余分があれば unknown": {okResult(`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-workload"},{"PolicyName":"x"},{"PolicyName":"tabp-admin-ci-apply-workload-read-2"},{"PolicyName":"tabp-admin-ci-apply-workload-2"},{"PolicyName":"tabp-admin-ci-apply-workload-read"}]}`),
			"apply の role に付く managed policy が workload の5つの policy ではない", "tabp-admin-ci-apply-workload、tabp-admin-ci-apply-workload-2、tabp-admin-ci-apply-workload-read、tabp-admin-ci-apply-workload-read-2、x"},
	} {
		t.Run(name+"で、NG の確認を持つ", func(t *testing.T) {
			t.Parallel()

			g, err := workloadGate(newQuery(verifyFake(t, map[string]awsResult{attachedApplyKey: tc.r}, nil).fn, testRegion), n)

			require.NoError(t, err)
			assert.Equal(t, gateUnknown, g.state)

			v, _ := g.ng.eval(nil)
			assert.Equal(t, tc.wantDesc, g.ng.desc)
			assert.Equal(t, verdict{reason: tc.wantReason}, v)
		})
	}

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		_, err := workloadGate(newQuery(func(...string) awsResult { return awsResult{err: os.ErrNotExist} }, testRegion), n)

		require.ErrorIs(t, err, errAWSStart)
	})
}

func Test_governanceGateOf(t *testing.T) {
	t.Parallel()

	n := testNames("")

	for name, tc := range map[string]struct {
		got              []string
		state, delegated gateState
	}{
		"統制・メンバー・委任管理者が付いていれば attached": {[]string{"tabp-admin-ci-apply-identity-governance", "tabp-admin-ci-apply-identity-governance-2", "tabp-admin-ci-apply-identity-members"}, gateAttached, gateAttached},
		"委任管理者だけなら統制は absent":           {[]string{"tabp-admin-ci-apply-identity-governance-2"}, gateAbsent, gateAttached},
		"統制だけなら unknown":                {[]string{"tabp-admin-ci-apply-identity-governance"}, gateUnknown, gateAbsent},
		"空なら absent":                    {nil, gateAbsent, gateAbsent},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, d := governanceGateOf(n, tc.got)

			assert.Equal(t, tc.state, g.state)
			assert.Equal(t, tc.delegated, d.state)
		})
	}

	t.Run("メンバーの role の policy だけなら unknown で、名前を理由に添えた NG を持つ", func(t *testing.T) {
		t.Parallel()

		g, d := governanceGateOf(n, []string{"tabp-admin-ci-apply-identity-members"})

		assert.Equal(t, gateUnknown, g.state)
		assert.Equal(t, gateAbsent, d.state)

		v, _ := g.ng.eval(nil)
		assert.Equal(t, "apply-identity に、統制の policy とメンバーの role の policy の片方だけが付いている", g.ng.desc)
		assert.Equal(t, verdict{reason: "tabp-admin-ci-apply-identity-members"}, v)
	})

	t.Run("片方だけなら、名前を理由に添えた NG を持つ", func(t *testing.T) {
		t.Parallel()

		g, _ := governanceGateOf(n, []string{"tabp-admin-ci-apply-identity-manage", "tabp-admin-ci-apply-identity-members"})

		v, _ := g.ng.eval(nil)
		assert.Equal(t, "apply-identity に、統制の policy とメンバーの role の policy の片方だけが付いている", g.ng.desc)
		assert.Equal(t, verdict{reason: "tabp-admin-ci-apply-identity-manage、tabp-admin-ci-apply-identity-members"}, v)
	})
}

func Test_workloadGateOf(t *testing.T) {
	t.Parallel()

	n := testNames("")

	for name, tc := range map[string]struct {
		got   []string
		state gateState
	}{
		"5つちょうどなら attached":             {[]string{"tabp-admin-ci-apply-workload", "tabp-admin-ci-apply-workload-2", "tabp-admin-ci-apply-workload-3", "tabp-admin-ci-apply-workload-read", "tabp-admin-ci-apply-workload-read-2"}, gateAttached},
		"並べ替えていなければ unknown":            {[]string{"tabp-admin-ci-apply-workload-read", "tabp-admin-ci-apply-workload-read-2", "tabp-admin-ci-apply-workload", "tabp-admin-ci-apply-workload-2", "tabp-admin-ci-apply-workload-3"}, gateUnknown},
		"workload-3 が無ければ unknown":      {[]string{"tabp-admin-ci-apply-workload", "tabp-admin-ci-apply-workload-2", "tabp-admin-ci-apply-workload-read", "tabp-admin-ci-apply-workload-read-2"}, gateUnknown},
		"workload-read-2 が無ければ unknown": {[]string{"tabp-admin-ci-apply-workload", "tabp-admin-ci-apply-workload-2", "tabp-admin-ci-apply-workload-read"}, gateUnknown},
		"空なら absent":                    {nil, gateAbsent},
		"1つだけなら unknown":                {[]string{"tabp-admin-ci-apply-workload"}, gateUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.state, workloadGateOf(n, tc.got).state)
		})
	}
}

// testOrg は、fake の組織の security のアカウントと、その親の OU の ARN。
var testOrg = orgRef{
	account: "arn:aws:organizations::" + testAccount + ":account/o-exampleorg1/111111111111",
	ou:      "arn:aws:organizations::" + testAccount + ":ou/o-exampleorg1/ou-ab12-10000001",
}

func Test_permissionSections(t *testing.T) {
	t.Parallel()

	n := testNames("")
	sections := permissionSections(n, testKeyARN, "", testInstance, testOrg)

	t.Run("context の型は ContextKeyType の enum の値だけを使う（arn を使うと simulate-custom-policy が ValidationError で拒む）", func(t *testing.T) {
		t.Parallel()

		enum := []string{"string", "stringList", "numeric", "numericList", "boolean", "booleanList", "ip", "ipList", "binary", "binaryList", "date", "dateList"}

		require.Positive(t, assertContextTypes(t, allRows(n, testKeyARN), enum))
	})

	t.Run("どの行も action を1つ以上持ち、判定・role・resource が決まっている", func(t *testing.T) {
		t.Parallel()

		rows := allRows(n, testKeyARN)

		require.Len(t, rows, permissionsBase+governanceGated+delegatedGated+identityCenterGated+workloadGatedCount+budgetsGatedCount+keyPropertyGated)
		assertRowsComplete(t, n, rows)
	})

	t.Run("ダミーの鍵の ARN は、アカウント ID の伏せ字の後も2種類を区別できる", func(t *testing.T) {
		t.Parallel()

		masked := maskedDummyKeys(allRows(n, testKeyARN))

		a0 := "arn:aws:kms:ap-northeast-1:<account>:key/00000000-0000-0000-0000-0000000000a0"
		a1 := "arn:aws:kms:ap-northeast-1:<account>:key/00000000-0000-0000-0000-0000000000a1"

		require.Len(t, masked, 9)
		assert.Equal(t, []string{a0, a0, a1, a1, a1, a1, a1, a1, a0}, masked)
	})

	t.Run("各行の role・resource・context・判定・action の数が、表と独立に書いた desc の一覧と一致する", func(t *testing.T) {
		t.Parallel()

		descs := expandAll(
			permS3Descs, permKeyDescs, permGovernanceDescs, permGovernanceGatedDescs, permDelegatedDescs, permDelegatedGatedDescs,
			permIdentityCenterDescs, permIdentityCenterGatedDescs, permSLRDescs, permWorkloadDescs, permWorkloadGatedDescs,
			permBudgetsDescs, permBudgetsGatedDescs, permUnlockIdentityDescs, permUnlockDescs, permKeyPropertyGatedDescs, permKeyPropertyDescs,
		)

		assertRowDescs(t, descs, allRows(n, testKeyARN))
	})

	t.Run("区分の中で desc が重ならず、NG の行がどの行かを区別できる", func(t *testing.T) {
		t.Parallel()

		require.NotEmpty(t, sections)
		assertSectionDescsUnique(t, sections)
	})

	t.Run("各行の action の並びと context が、表と独立に書いた一覧と一致する", func(t *testing.T) {
		t.Parallel()

		assertRowActions(t, permRowActions, allRows(n, testKeyARN))
	})

	t.Run("条件つきの区分は、行と注記を持つ", func(t *testing.T) {
		t.Parallel()

		assertGatedSections(t, sections)
	})

	t.Run("state の鍵を読めなければ、鍵の区分の先頭にその NG を置く", func(t *testing.T) {
		t.Parallel()

		got := permissionSections(n, "arn:unknown", "呼び出しが失敗: x", testInstance, testOrg)

		require.Len(t, got[1].lead, 1)
		assert.Equal(t, "state の鍵の ARN（alias/tabp-admin-tfstate）を読めない", got[1].lead[0].check.desc)
		assert.Empty(t, sections[1].lead)
	})
}

func Test_permissionSections_regions(t *testing.T) {
	t.Parallel()

	t.Run("region が us-west-2 なら", func(t *testing.T) {
		t.Parallel()

		w := newNames(verifyOptions{project: testProject, region: "us-west-2"}, testAccount)
		got := permissionSections(w, testKeyARN, "", testInstance, testOrg)

		t.Run("及ばない region の SNS の行に eu-west-1 を使う", func(t *testing.T) {
			t.Parallel()

			workload := sectionByHeading(t, got, "# workload の権限の policy と permissions boundary")

			assert.True(t, slices.ContainsFunc(workload.rows, func(r simRow) bool {
				return r.want == implicitDeny && r.resource == "arn:aws:sns:eu-west-1:123456789012:tabp-admin-ops-notification"
			}))
		})

		t.Run("stack instance の行は、TargetRegion の一覧を us-west-2 と eu-west-1 で組み、stackset の ARN に us-west-2 を持つ", func(t *testing.T) {
			t.Parallel()

			ss := "arn:aws:cloudformation:us-west-2:123456789012:stackset/tabp-break-glass:00000000-0000-0000-0000-0000000000b0"
			st := "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass:00000000-0000-0000-0000-0000000000b0/r-abcd"
			ity := "arn:aws:cloudformation:us-west-2::type/resource/AWS-IAM-Role"
			oty := "arn:aws:cloudformation:eu-west-1::type/resource/AWS-IAM-Role"
			xss := "arn:aws:cloudformation:us-west-2:123456789012:stackset/tabp-other:00000000-0000-0000-0000-0000000000b0"
			xst := "arn:aws:cloudformation::123456789012:stackset-target/tabp-other:00000000-0000-0000-0000-0000000000b0/r-abcd"
			yss := "arn:aws:cloudformation:us-west-2:123456789012:stackset/tabp-break-glass-x:00000000-0000-0000-0000-0000000000b0"
			yst := "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass-x:00000000-0000-0000-0000-0000000000b0/r-abcd"
			rss := "arn:aws:cloudformation:us-west-2:" + testAccount + ":stackset/tabp-bootstrap-read:00000000-0000-0000-0000-0000000000b0"
			rst := "arn:aws:cloudformation::" + testAccount + ":stackset-target/tabp-bootstrap-read:00000000-0000-0000-0000-0000000000b0/r-abcd"
			zss := "arn:aws:cloudformation:us-west-2:" + testAccount + ":stackset/tabp-bootstrap-read-x:00000000-0000-0000-0000-0000000000b0"
			zst := "arn:aws:cloudformation::" + testAccount + ":stackset-target/tabp-bootstrap-read-x:00000000-0000-0000-0000-0000000000b0/r-abcd"

			assert.Equal(t, []targetRegionRow{
				{allowed, ss, ""}, {allowed, st, ""},
				{allowed, ity, "us-west-2"}, {allowed, ity, "us-west-2,us-west-2"},
				{implicitDeny, ity, "us-west-2,eu-west-1"}, {implicitDeny, ity, "eu-west-1"}, {implicitDeny, ity, ""},
				{implicitDeny, oty, "us-west-2"},
				{implicitDeny, xss, ""}, {implicitDeny, xst, ""}, {implicitDeny, yss, ""}, {implicitDeny, yst, ""},
				{allowed, rss, ""}, {allowed, rst, ""}, {implicitDeny, zss, ""}, {implicitDeny, zst, ""},
			}, stackInstanceRegionRows(sectionByHeading(t, got, "# 統制の構成物と ").gated))
		})
	})

	t.Run("region が us-east-1 なら、Identity Center の role の path に region を置かない", func(t *testing.T) {
		t.Parallel()

		e := newNames(verifyOptions{project: testProject, region: "us-east-1"}, testAccount)

		assert.Equal(t, []string{
			"arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_other-read-only_0123456789abcdef",
			"arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_tabp-read-only_0123456789abcdef",
		}, reservedRoleResources(permissionSections(e, testKeyARN, "", testInstance, testOrg)))
	})
}

// assertContextTypes は、rows の各行の context の ContextKeyType が enum の値であることを確かめ、見た context の数を返す。
func assertContextTypes(t *testing.T, rows []simRow, enum []string) int {
	t.Helper()

	seen := 0

	for _, r := range rows {
		for _, c := range r.context {
			i := strings.LastIndex(c, ",ContextKeyType=")
			require.GreaterOrEqual(t, i, 0, c)
			assert.Contains(t, enum, c[i+len(",ContextKeyType="):], r.desc())

			seen++
		}
	}

	return seen
}

// assertRowsComplete は、rows のどの行も action を1つ以上持ち、判定・role・resource が決まっていることを確かめる。
func assertRowsComplete(t *testing.T, n names, rows []simRow) {
	t.Helper()

	for _, r := range rows {
		assert.NotEmpty(t, r.actions, r.desc())
		assert.Contains(t, []string{allowed, implicitDeny, explicitDeny}, r.want, r.desc())
		assert.Contains(t, n.ciRoles(), r.role, r.desc())
		assert.NotEmpty(t, r.resource, r.desc())
	}
}

// maskedDummyKeys は、rows のうちダミーの鍵を resource にする行の resource を、アカウント ID を伏せて並べたもの。
func maskedDummyKeys(rows []simRow) []string {
	var masked []string

	for _, r := range rows {
		if strings.Contains(r.resource, ":key/00000000-") {
			masked = append(masked, maskAllAccounts(r.resource))
		}
	}

	return masked
}

// expandAll は、lists のそれぞれを expand して順につないだ desc の一覧。
func expandAll(lists ...[]string) []string {
	var descs []string
	for _, l := range lists {
		descs = append(descs, expand(l, "")...)
	}

	return descs
}

// assertRowDescs は、rows の各行の desc が descs の同じ位置の値であることを確かめる。
func assertRowDescs(t *testing.T, descs []string, rows []simRow) {
	t.Helper()

	require.Len(t, descs, len(rows))

	for i, r := range rows {
		assert.Equal(t, descs[i], r.desc(), "%d 行目", i)
	}
}

// assertSectionDescsUnique は、どの区分も行を持ち、区分の中で行の desc が重ならないことを確かめる。
func assertSectionDescsUnique(t *testing.T, sections []section) {
	t.Helper()

	for _, s := range sections {
		var descs []string
		for _, r := range append(append(slices.Clone(s.rows), s.gated...), s.absentRows...) {
			descs = append(descs, r.desc())
		}

		require.NotEmpty(t, descs, s.heading)

		sorted := slices.Sorted(slices.Values(descs))
		assert.Len(t, slices.Compact(sorted), len(descs), s.heading)
	}
}

// assertRowActions は、rows の各行の action の並びと context が、want の同じ位置の一覧と一致することを確かめる。
func assertRowActions(t *testing.T, want []string, rows []simRow) {
	t.Helper()

	require.Len(t, want, len(rows))

	for i, r := range rows {
		actions, context := parseRowActions(t, want[i])

		assert.Equal(t, actions, r.actions, "%d 行目 %s", i, r.desc())
		assert.Equal(t, context, r.context, "%d 行目 %s", i, r.desc())
	}
}

// assertGatedSections は、条件つきの区分が行と注記を持ち、条件の無い区分が条件つきの行を持たないことを確かめる。
func assertGatedSections(t *testing.T, sections []section) {
	t.Helper()

	for _, s := range sections {
		if s.gate == gateNone {
			assert.Empty(t, s.gated, s.heading)

			continue
		}

		// 付いていないときの行を持つ区分は、付いているときの注記を持つ。
		if len(s.absentRows) > 0 {
			assert.NotEmpty(t, s.attachedNote, s.heading)
			assert.True(t, s.reportGate || s.unknownNote != "", s.heading)

			continue
		}

		assert.NotEmpty(t, s.gated, s.heading)
		assert.NotEmpty(t, s.absentNote, s.heading)
		assert.True(t, s.reportGate || s.unknownNote != "", s.heading)
	}
}

// sectionByHeading は、sections のうち見出しが prefix で始まる最初の区分。
func sectionByHeading(t *testing.T, sections []section, prefix string) section {
	t.Helper()

	i := slices.IndexFunc(sections, func(s section) bool { return strings.HasPrefix(s.heading, prefix) })
	require.GreaterOrEqual(t, i, 0, prefix)

	return sections[i]
}

// targetRegionRow は、stack instance の行の判定・resource と、cloudformation:TargetRegion の値の一覧。
type targetRegionRow struct{ want, resource, regions string }

// stackInstanceRegionRows は、rows のうち cloudformation:CreateStackInstances を持つ行の targetRegionRow。
func stackInstanceRegionRows(rows []simRow) []targetRegionRow {
	var out []targetRegionRow

	for _, r := range rows {
		if !slices.Contains(r.actions, "cloudformation:CreateStackInstances") {
			continue
		}

		out = append(out, targetRegionRow{r.want, r.resource, targetRegionsOf(r.context)})
	}

	return out
}

// targetRegionsOf は、context の cloudformation:TargetRegion の値の一覧（`,` で区切ったもの）。無ければ空。
func targetRegionsOf(context []string) string {
	regions := ""

	for _, c := range context {
		if v, ok := strings.CutPrefix(c, "ContextKeyName=cloudformation:TargetRegion,ContextKeyValues="); ok {
			regions = strings.TrimSuffix(v, ",ContextKeyType=stringList")
		}
	}

	return regions
}

// reservedRoleResources は、sections の rows と gated のうち、Identity Center の role を resource にする行の resource（重複を
// 除いて並べ替えたもの）。
func reservedRoleResources(sections []section) []string {
	var got []string

	for _, s := range sections {
		for _, r := range append(slices.Clone(s.rows), s.gated...) {
			if strings.Contains(r.resource, ":role/aws-reserved/") && !slices.Contains(got, r.resource) {
				got = append(got, r.resource)
			}
		}
	}

	slices.Sort(got)

	return got
}

func Test_otherRegion(t *testing.T) {
	t.Parallel()

	for region, want := range map[string]string{
		"ap-northeast-1": "us-west-2",
		"us-east-1":      "us-west-2",
		"eu-west-1":      "us-west-2",
		"us-west-2":      "eu-west-1",
	} {
		t.Run("provider の region が "+region+" なら、それとも us-east-1 とも違う "+want, func(t *testing.T) {
			t.Parallel()

			got := otherRegion(newNames(verifyOptions{project: testProject, region: region}, testAccount))

			assert.Equal(t, want, got)
			assert.NotEqual(t, region, got)
			assert.NotEqual(t, "us-east-1", got)
		})
	}
}

func Test_stackSetARNs(t *testing.T) {
	t.Parallel()

	t.Run("stackset は provider の region を持ち、stackset-target は region を持たず、type はアカウントを持たず、UpdateStackSet では region が *、stack instance の操作では provider の region", func(t *testing.T) {
		t.Parallel()

		ss, st, ty, ity := stackSetARNs(testNames(""), "tabp-break-glass")

		assert.Equal(t, "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass:00000000-0000-0000-0000-0000000000b0", ss)
		assert.Equal(t, "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass:00000000-0000-0000-0000-0000000000b0/r-abcd", st)
		assert.Equal(t, "arn:aws:cloudformation:*::type/resource/AWS-IAM-Role", ty)
		assert.Equal(t, "arn:aws:cloudformation:ap-northeast-1::type/resource/AWS-IAM-Role", ity)
	})

	t.Run("region が us-west-2 なら、stackset と stack instance の操作の type が us-west-2 を持つ", func(t *testing.T) {
		t.Parallel()

		ss, st, ty, ity := stackSetARNs(newNames(verifyOptions{project: testProject, region: "us-west-2"}, testAccount), "tabp-break-glass")

		assert.Equal(t, "arn:aws:cloudformation:us-west-2:123456789012:stackset/tabp-break-glass:00000000-0000-0000-0000-0000000000b0", ss)
		assert.Equal(t, "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass:00000000-0000-0000-0000-0000000000b0/r-abcd", st)
		assert.Equal(t, "arn:aws:cloudformation:*::type/resource/AWS-IAM-Role", ty)
		assert.Equal(t, "arn:aws:cloudformation:us-west-2::type/resource/AWS-IAM-Role", ity)
	})

	t.Run("名前は stackset と stackset-target にだけ入り、type には入らない", func(t *testing.T) {
		t.Parallel()

		ss, st, ty, ity := stackSetARNs(testNames(""), "tabp-other")

		assert.Equal(t, "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-other:00000000-0000-0000-0000-0000000000b0", ss)
		assert.Equal(t, "arn:aws:cloudformation::123456789012:stackset-target/tabp-other:00000000-0000-0000-0000-0000000000b0/r-abcd", st)
		assert.Equal(t, "arn:aws:cloudformation:*::type/resource/AWS-IAM-Role", ty)
		assert.Equal(t, "arn:aws:cloudformation:ap-northeast-1::type/resource/AWS-IAM-Role", ity)
	})
}

func Test_stackInstanceRows(t *testing.T) {
	t.Parallel()

	n := testNames("")
	rows := stackInstanceRows(n, "us-west-2")

	ss := "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass:00000000-0000-0000-0000-0000000000b0"
	st := "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass:00000000-0000-0000-0000-0000000000b0/r-abcd"
	ty := "arn:aws:cloudformation:*::type/resource/AWS-IAM-Role"
	ity := "arn:aws:cloudformation:ap-northeast-1::type/resource/AWS-IAM-Role"
	oty := "arn:aws:cloudformation:us-west-2::type/resource/AWS-IAM-Role"
	xss := "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-other:00000000-0000-0000-0000-0000000000b0"
	xst := "arn:aws:cloudformation::123456789012:stackset-target/tabp-other:00000000-0000-0000-0000-0000000000b0/r-abcd"
	yss := "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass-x:00000000-0000-0000-0000-0000000000b0"
	yst := "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass-x:00000000-0000-0000-0000-0000000000b0/r-abcd"
	rss := "arn:aws:cloudformation:ap-northeast-1:" + testAccount + ":stackset/tabp-bootstrap-read:00000000-0000-0000-0000-0000000000b0"
	rst := "arn:aws:cloudformation::" + testAccount + ":stackset-target/tabp-bootstrap-read:00000000-0000-0000-0000-0000000000b0/r-abcd"
	zss := "arn:aws:cloudformation:ap-northeast-1:" + testAccount + ":stackset/tabp-bootstrap-read-x:00000000-0000-0000-0000-0000000000b0"
	zst := "arn:aws:cloudformation::" + testAccount + ":stackset-target/tabp-bootstrap-read-x:00000000-0000-0000-0000-0000000000b0/r-abcd"
	inst := []string{"cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"}
	tr := func(v string) []string {
		return []string{"ContextKeyName=cloudformation:TargetRegion,ContextKeyValues=" + v + ",ContextKeyType=stringList"}
	}
	row := func(want, resource string, context []string, actions ...string) simRow {
		return simRow{want: want, role: "apply-identity", resource: resource, context: context, actions: actions}
	}

	t.Run("作成と更新は stackset と stackset-target でキー無しで allowed、type で provider の region だけの一覧で allowed・"+
		"別の region を含む一覧・別の region だけの一覧・キー無しで implicitDeny、UpdateStackSet は allowed、"+
		"DeleteStackInstances と別の名前・名前の prefix を共有する名前の StackSet は implicitDeny、"+
		"立ち上げの読み取りの StackSet は作成と更新が allowed で DeleteStackInstances が implicitDeny", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []simRow{
			row(allowed, ss, nil, inst...),
			row(allowed, st, nil, inst...),
			row(allowed, ity, tr("ap-northeast-1"), inst...),
			row(allowed, ity, tr("ap-northeast-1,ap-northeast-1"), inst...),
			row(implicitDeny, ity, tr("ap-northeast-1,us-west-2"), inst...),
			row(implicitDeny, ity, tr("us-west-2"), inst...),
			row(implicitDeny, ity, nil, inst...),
			row(implicitDeny, oty, tr("ap-northeast-1"), inst...),
			row(allowed, ss, nil, "cloudformation:UpdateStackSet"),
			row(allowed, st, nil, "cloudformation:UpdateStackSet"),
			row(allowed, ty, nil, "cloudformation:UpdateStackSet"),
			row(implicitDeny, ss, nil, "cloudformation:DeleteStackInstances"),
			row(implicitDeny, xss, nil, inst...),
			row(implicitDeny, xst, nil, inst...),
			row(implicitDeny, yss, nil, inst...),
			row(implicitDeny, yst, nil, inst...),
			row(implicitDeny, xss, nil, "cloudformation:UpdateStackSet"),
			row(implicitDeny, xst, nil, "cloudformation:UpdateStackSet"),
			row(implicitDeny, yss, nil, "cloudformation:UpdateStackSet"),
			row(implicitDeny, yst, nil, "cloudformation:UpdateStackSet"),
			row(allowed, rss, nil, inst...),
			row(allowed, rst, nil, inst...),
			row(allowed, rss, nil, "cloudformation:UpdateStackSet"),
			row(implicitDeny, rss, nil, "cloudformation:DeleteStackInstances"),
			row(implicitDeny, zss, nil, inst...),
			row(implicitDeny, zst, nil, inst...),
			row(implicitDeny, zss, nil, "cloudformation:UpdateStackSet"),
			row(implicitDeny, zst, nil, "cloudformation:UpdateStackSet"),
		}, rows)
	})

	t.Run("TargetRegion の context は type の行にだけ与え、stackset と stackset-target の行には与えない", func(t *testing.T) {
		t.Parallel()

		require.NotEmpty(t, rows)

		for _, r := range rows {
			if r.resource != ity && r.resource != oty {
				assert.Empty(t, r.context, r.resource)
			}
		}
	})
}

func Test_permissionsSteps(t *testing.T) {
	t.Parallel()

	run := runPermissionsSteps

	for name, tc := range map[string]struct {
		identity, apply                                        string
		governance, delegated, identityCenter, workload, budgt []string
		count                                                  int
		skipped                                                string
	}{
		"条件つきの確認がすべて走る":      {governanceAttached, workloadAttached, nil, nil, nil, nil, nil, permissionsBase + governanceGated + delegatedGated + identityCenterGated + workloadGatedCount + budgetsGatedCount, ""},
		"統制の policy が付いていない": {noneAttached, workloadAttached, []string{governanceAbsent}, []string{delegatedAbsent}, []string{identityCenterAbsent}, nil, nil, permissionsBase + workloadGatedCount + budgetsGatedCount, "（確かめていない区分 3）"},
		"Identity Center の policy だけが付いていない": {`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-identity-manage","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage"},{"PolicyName":"tabp-admin-ci-apply-identity-members","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members"},{"PolicyName":"tabp-admin-ci-apply-identity-governance","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance"},{"PolicyName":"tabp-admin-ci-apply-identity-governance-2","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2"}]}`, workloadAttached,
			nil, nil, []string{identityCenterAbsent}, nil, nil, permissionsBase + governanceGated + delegatedGated + workloadGatedCount + budgetsGatedCount, "（確かめていない区分 1）"},
		"委任管理者の policy だけが付いていない": {`{"AttachedPolicies":[{"PolicyName":"tabp-admin-ci-apply-identity-manage","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage"},{"PolicyName":"tabp-admin-ci-apply-identity-members","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members"},{"PolicyName":"tabp-admin-ci-apply-identity-governance","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance"}]}`, workloadAttached,
			nil, []string{delegatedAbsent}, []string{identityCenterAbsent}, nil, nil, permissionsBase + governanceGated + workloadGatedCount + budgetsGatedCount, "（確かめていない区分 2）"},
		"workload の policy が付いていない": {governanceAttached, noneAttached, nil, nil, nil, []string{workloadAbsent}, []string{budgetsAbsent},
			permissionsBase + governanceGated + delegatedGated + identityCenterGated, "（確かめていない区分 2）"},
		"どちらも付いていない": {noneAttached, noneAttached, []string{governanceAbsent}, []string{delegatedAbsent}, []string{identityCenterAbsent}, []string{workloadAbsent}, []string{budgetsAbsent}, permissionsBase, "（確かめていない区分 5）"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			lines, err := run(t, permFake(t, okResult(tc.identity), okResult(tc.apply)))

			require.NoError(t, err)
			assert.Equal(t, append(permExpected(tc.governance, tc.delegated, tc.identityCenter, tc.workload, tc.budgt), "# 結果: "+strconv.Itoa(tc.count)+" 件のうち NG 0 件"+tc.skipped), lines)
		})
	}

	t.Run("account status report の policy が付いていれば、鍵の性質の条件で限った作成と設定を許さない行を確かめず、作成を対称暗号の鍵に限る行と注記を出す", func(t *testing.T) {
		t.Parallel()

		f := permFake(t, okResult(governance4Attached), okResult(workloadAttached))
		lines, err := run(t, f)

		require.NoError(t, err)
		assert.Equal(t, append(permExpected(nil, nil, nil, nil, nil, append(expand(permKeyPropertyGatedDescs, "ok  "), keyPropertyAttached)...),
			"# 結果: "+strconv.Itoa(permissionsBase-keyPropertyRows+keyPropertyGated+governanceGated+delegatedGated+identityCenterGated+workloadGatedCount+budgetsGatedCount)+" 件のうち NG 0 件"), lines)
	})

	for name, tc := range map[string]struct {
		wrong, right int
		decision     string
	}{
		"account status report の policy が付いていて、apply-identity が対称暗号の鍵の作成を許されていなければ、その行を NG": {0, 1, implicitDeny},
		"account status report の policy が付いていて、apply-identity が非対称の署名の鍵の作成を許されていれば、その行を NG": {1, 0, allowed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			n := testNames("")
			rows := keyPropertyGatedRows(n)
			require.Len(t, rows, keyPropertyGated)

			wrong := rows[tc.wrong]
			require.NotEqual(t, tc.decision, wrong.want)

			f := permFake(t, okResult(governance4Attached), okResult(workloadAttached))
			f.handler = orElse(rowDecision(n, wrong, tc.decision), f.handler)

			lines, err := run(t, f)

			require.ErrorIs(t, err, errMismatch)
			assert.Contains(t, lines, "NG  "+wrong.desc()+"（違う判定: kms:CreateKey="+tc.decision+"）")
			assert.Contains(t, lines, "ok  "+rows[tc.right].desc())
			assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase-keyPropertyRows+keyPropertyGated+governanceGated+delegatedGated+identityCenterGated+workloadGatedCount+budgetsGatedCount)+" 件のうち NG 1 件", lines[len(lines)-1])
		})
	}

	t.Run("apply-identity に Identity Center の読み取りの policy が付いていれば、名前を添えて NG とし、インスタンスを読まない", func(t *testing.T) {
		t.Parallel()

		f := permFake(t, okResult(strings.Replace(governanceAttached, `]}`, `,{"PolicyName":"tabp-admin-ci-governance-read-2","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2"}]}`, 1)), okResult(workloadAttached))
		lines, err := run(t, f)

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, lines, "NG  apply-identity に、plan の role にだけ付く IAM Identity Center の読み取りの policy が付いている（tabp-admin-ci-apply-identity-governance、tabp-admin-ci-apply-identity-governance-2、tabp-admin-ci-apply-identity-governance-3、tabp-admin-ci-apply-identity-manage、tabp-admin-ci-apply-identity-members、tabp-admin-ci-governance-read-2）")
		assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase+governanceGated+delegatedGated+1+workloadGatedCount+budgetsGatedCount)+" 件のうち NG 1 件", lines[len(lines)-1])
		assert.NotContains(t, f.calls, listInstancesKey)
	})

	t.Run("Identity Center のインスタンスを読めなければ NG を数え、インスタンスに当たる行も NG", func(t *testing.T) {
		t.Parallel()

		f := permFake(t, okResult(governanceAttached), okResult(workloadAttached))
		f.responses[listInstancesKey] = okResult(`{"Instances":[]}`)

		lines, err := run(t, f)

		require.ErrorIs(t, err, errMismatch)

		i := slices.Index(lines, "# IAM Identity Center の permission set と割当（deployment-identity/ADR-0201 決定3・4・5・7・21）")
		require.GreaterOrEqual(t, i, 0)
		assert.Equal(t, "NG  IAM Identity Center のインスタンスの ARN を読めない（インスタンスが 0 個）", lines[i+1])
		// インスタンスを読めない NG 1 と、インスタンスに当たる行（permission set の plan の4行と apply-identity の12行、
		// インスタンスの1行）。
		assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase+governanceGated+delegatedGated+identityCenterGated+workloadGatedCount+budgetsGatedCount+1)+" 件のうち NG 23 件", lines[len(lines)-1])
		assertNoCallContains(t, f.calls, "ssoins-0000000000000000")
	})

	t.Run("Identity Center のインスタンスの読み取りが拒まれれば、理由を添えて NG を数え、インスタンスに当たる行も NG", func(t *testing.T) {
		t.Parallel()

		f := permFake(t, okResult(governanceAttached), okResult(workloadAttached))
		f.responses[listInstancesKey] = failed("denied")

		lines, err := run(t, f)

		require.ErrorIs(t, err, errMismatch)

		i := slices.Index(lines, "# IAM Identity Center の permission set と割当（deployment-identity/ADR-0201 決定3・4・5・7・21）")
		require.GreaterOrEqual(t, i, 0)
		assert.Equal(t, "NG  IAM Identity Center のインスタンスの ARN を読めない（呼び出しが失敗: denied）", lines[i+1])
		assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase+governanceGated+delegatedGated+identityCenterGated+workloadGatedCount+budgetsGatedCount+1)+" 件のうち NG 23 件", lines[len(lines)-1])
	})

	for name, identity := range map[string]awsResult{
		"absent（governance-3 が付いていない）":  okResult(strings.Replace(governanceAttached, `,{"PolicyName":"tabp-admin-ci-apply-identity-governance-3","PolicyArn":"arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3"}`, "", 1)),
		"unknown（managed policy を読めない）": failed("denied"),
	} {
		t.Run("Identity Center の gate が "+name+" なら、インスタンスを読まない", func(t *testing.T) {
			t.Parallel()

			f := permFake(t, identity, okResult(workloadAttached))
			_, _ = run(t, f)

			assert.NotContains(t, f.calls, listInstancesKey)
		})
	}

	t.Run("managed policy を読めなければ、条件つきの確認を飛ばさずに NG として数える", func(t *testing.T) {
		t.Parallel()

		lines, err := run(t, permFake(t, failed("denied"), failed("denied")))

		require.ErrorIs(t, err, errMismatch)
		// managed policy の一覧を読めない2つの role は、文書も読めない。
		assert.Equal(t, append(append([]string{docsUnreadable("apply", "呼び出しが失敗: denied"), docsUnreadable("apply-identity", "呼び出しが失敗: denied")}, permExpected(
			[]string{"NG  apply-identity: list-attached-role-policies を読めないので、統制の policy とメンバーの role の policy が付いているかを決められない（呼び出しが失敗: denied）"},
			[]string{delegatedUnknown},
			[]string{"NG  apply-identity: list-attached-role-policies を読めないので、IAM Identity Center の policy が付いているかを決められない（呼び出しが失敗: denied）"},
			[]string{"NG  apply: list-attached-role-policies を読めないので、workload の5つの policy が付いているかを決められない（呼び出しが失敗: denied）"},
			[]string{budgetsUnknown},
			keyPropertyUnknown,
		)...), "# 結果: "+strconv.Itoa(permissionsBase-keyPropertyRows+5)+" 件のうち NG 5 件（確かめていない区分 3）"), lines)
	})

	t.Run("統制の policy を読めなければ NG を数え、委任管理者の区分だけを確かめていない区分に数える", func(t *testing.T) {
		t.Parallel()

		lines, err := run(t, permFake(t, failed("denied"), okResult(workloadAttached)))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, lines, delegatedUnknown)
		// 統制の NG と、同じ一覧を読めないので apply-identity の文書を読めない NG。
		assert.Contains(t, lines, docsUnreadable("apply-identity", "呼び出しが失敗: denied"))
		assert.Contains(t, lines, keyPropertyUnknown)
		assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase-keyPropertyRows+workloadGatedCount+budgetsGatedCount+3)+" 件のうち NG 3 件（確かめていない区分 2）", lines[len(lines)-1])
	})

	t.Run("workload の policy を読めなければ NG を数え、budgets の注記だけを確かめていない区分に数える", func(t *testing.T) {
		t.Parallel()

		lines, err := run(t, permFake(t, okResult(governanceAttached), failed("denied")))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, lines, budgetsUnknown)
		// workload の NG と、同じ一覧を読めないので apply の文書を読めない NG。
		assert.Contains(t, lines, docsUnreadable("apply", "呼び出しが失敗: denied"))
		assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase+governanceGated+delegatedGated+identityCenterGated+2)+" 件のうち NG 2 件（確かめていない区分 1）", lines[len(lines)-1])
	})

	t.Run("apply の managed policy が想定と違えば、名前を添えて NG", func(t *testing.T) {
		t.Parallel()

		lines, err := run(t, permFake(t, okResult(governanceAttached), okResult(`{"AttachedPolicies":[{"PolicyName":"x","PolicyArn":"arn:aws:iam::123456789012:policy/x"}]}`)))

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, lines, "NG  apply の role に付く managed policy が workload の5つの policy ではない（x）")
		assert.Contains(t, lines, budgetsUnknown)
		assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase+governanceGated+delegatedGated+identityCenterGated+1)+" 件のうち NG 1 件（確かめていない区分 1）", lines[len(lines)-1])
	})

	t.Run("state の鍵の ARN を読めなければ NG を数え、その鍵の行は aws を呼ばずに NG", func(t *testing.T) {
		t.Parallel()

		f := permFake(t, okResult(governanceAttached), okResult(workloadAttached))
		f.responses[jsonKey("kms", "describe-key", "--key-id", testAlias)] = failed("NotFoundException")

		lines, err := run(t, f)

		require.ErrorIs(t, err, errMismatch)

		i := slices.Index(lines, "# state の鍵")
		require.GreaterOrEqual(t, i, 0)
		assert.Equal(t, "NG  state の鍵の ARN（alias/tabp-admin-tfstate）を読めない（呼び出しが失敗: NotFoundException）", lines[i+1])
		assert.Equal(t, "NG  apply-identity arn:aws:kms:ap-northeast-1:123456789012:key/unknown: 6 件が allowed（state の鍵の ARN を読めない）", lines[i+2])
		// 鍵を読めない NG 1 と、鍵を使う行（鍵の区分 6、unlock-identity と unlock の各 1）。
		assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase+governanceGated+delegatedGated+identityCenterGated+workloadGatedCount+budgetsGatedCount+1)+" 件のうち NG 9 件", lines[len(lines)-1])
		assertNoCallContains(t, f.calls, "key/unknown")
	})
}

func Test_permissionsSteps_contextDocs(t *testing.T) {
	t.Parallel()

	run := runPermissionsSteps
	n := testNames("")
	planInline := jsonKey("iam", "list-role-policies", "--role-name", "tabp-admin-ci-plan")

	t.Run("role の文書を読めなければ、その role の行だけ足りない context を絞らずに NG とし、読めないことも NG に数える", func(t *testing.T) {
		t.Parallel()

		f := permFake(t, okResult(governanceAttached), okResult(workloadAttached))
		f.responses[planInline] = failed("denied")
		f.handler = withMissing(t, f.handler, "aws:unrelated")

		lines, err := run(t, f)

		require.ErrorIs(t, err, errMismatch)
		assert.Equal(t, docsUnreadable("plan", "呼び出しが失敗: denied"), lines[0])

		ctxRows, planCtxRows := assertUnreadRoleContextRows(t, n, lines, "plan", "aws:unrelated")

		require.Positive(t, planCtxRows)
		require.Greater(t, ctxRows, planCtxRows)
		assert.Len(t, ngLinesOf(strings.Join(lines, "\n")), 1+planCtxRows)
		assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase+governanceGated+delegatedGated+identityCenterGated+workloadGatedCount+budgetsGatedCount+1)+" 件のうち NG "+strconv.Itoa(1+planCtxRows)+" 件", lines[len(lines)-1])
	})

	// plan の inline policy の、securityhub:ListOrganizationAdminAccounts に当たる文は aws:PrincipalTag/team を、
	// 当たらない文は aws:MultiFactorAuthPresent を条件に持つ。
	planDoc := `{"Version":"2012-10-17","Statement":[` +
		`{"Effect":"Allow","Action":"securityhub:ListOrganizationAdminAccounts","Resource":"*","Condition":{"StringEquals":{"aws:RequestedRegion":"ap-northeast-1","aws:PrincipalTag/team":"x"}}},` +
		`{"Effect":"Allow","Action":"ec2:DescribeInstances","Resource":"*","Condition":{"Bool":{"aws:MultiFactorAuthPresent":"true"}}}]}`

	i := slices.IndexFunc(allRows(n, testKeyARN), func(r simRow) bool {
		return r.role == "plan" && r.resource == "arn:aws:securityhub:"+testRegion+":"+testAccount+":hub/default" &&
			slices.Equal(r.actions, []string{"securityhub:ListOrganizationAdminAccounts"})
	})
	require.GreaterOrEqual(t, i, 0)

	hubRow := allRows(n, testKeyARN)[i]
	require.NotEmpty(t, hubRow.context)

	for name, tc := range map[string]struct {
		missing string
		line    string
		ng      int
	}{
		"context を与えた行は、role の文書の当たらない文のキーだけが足りなければ ok": {"aws:MultiFactorAuthPresent", "ok  " + hubRow.desc(), 0},
		"context を与えた行は、role の文書の当たる文のキーが足りなければ NG": {"aws:PrincipalTag/team",
			"NG  " + hubRow.desc() + "（評価に足りない context: aws:PrincipalTag/team）", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := permFake(t, okResult(governanceAttached), okResult(workloadAttached))
			f.responses[planInline] = okResult(`{"PolicyNames":["plan"]}`)
			f.responses[jsonKey("iam", "get-role-policy", "--role-name", "tabp-admin-ci-plan", "--policy-name", "plan")] = okResult(`{"PolicyDocument":` + planDoc + `}`)
			f.responses[jsonKey(hubRow.args(n)...)] = okResult(`{"EvaluationResults":[{"EvalActionName":"securityhub:ListOrganizationAdminAccounts","EvalDecision":"allowed",` +
				`"MissingContextValues":["` + tc.missing + `"]}]}`)

			lines, err := run(t, f)

			assert.Contains(t, lines, tc.line)
			assert.Equal(t, "# 結果: "+strconv.Itoa(permissionsBase+governanceGated+delegatedGated+identityCenterGated+workloadGatedCount+budgetsGatedCount)+" 件のうち NG "+strconv.Itoa(tc.ng)+" 件", lines[len(lines)-1])

			if tc.ng == 0 {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, errMismatch)
			}
		})
	}

	t.Run("表のどの行も、want と違う判定が返れば NG", func(t *testing.T) {
		t.Parallel()

		assertRowsRejectDecision(t, testNames(""), "x")
	})

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		for _, failing := range []string{"describe-key", "--role-name tabp-admin-ci-apply-identity ", "--role-name tabp-admin-ci-apply ",
			"list-role-policies --role-name tabp-admin-ci-plan ", "get-policy-version"} {
			f := permFake(t, okResult(governanceAttached), okResult(workloadAttached))
			q := newQuery(startFailingOn(f.fn, failing), testRegion)

			_, err := permissionsSteps(q, testNames(""))

			require.ErrorIs(t, err, errAWSStart, failing)
		}
	})
}

// runPermissionsSteps は、f の応答で permissionsSteps の表を作って走らせた出力の行。
func runPermissionsSteps(t *testing.T, f *fakeAWS) ([]string, error) {
	t.Helper()

	q := newQuery(f.fn, testRegion)

	steps, err := permissionsSteps(q, testNames(""))
	require.NoError(t, err)

	return runStepLines(t, f, steps)
}

// rowDecision は、行 row の simulate だけに、すべての action を decision とする結果を返す handler。
func rowDecision(n names, row simRow, decision string) func(args []string) (awsResult, bool) {
	return func(args []string) (awsResult, bool) {
		if strings.Join(args[:len(args)-4], " ") != strings.Join(row.args(n), " ") {
			return awsResult{}, false
		}

		return simResult(simActions(args), decision), true
	}
}

// assertNoCallContains は、calls のどれも sub を含まないことを確かめる。
func assertNoCallContains(t *testing.T, calls []string, sub string) {
	t.Helper()

	for _, c := range calls {
		assert.NotContains(t, c, sub)
	}
}

// assertUnreadRoleContextRows は、context を与える行（governance-4 の付いていない構成で評価しない、鍵の性質の条件の区分の
// 条件つきの行を除く）のうち、文書を読めない role の行が key の足りない context で NG になり、ほかの role の行が ok である
// ことを確かめ、context を与える行の数と、そのうち role の行の数を返す。
func assertUnreadRoleContextRows(t *testing.T, n names, lines []string, role, key string) (int, int) {
	t.Helper()

	notRun := map[string]bool{}
	for _, r := range keyPropertyGatedRows(n) {
		notRun[r.desc()] = true
	}

	var ctxRows, roleCtxRows int

	for _, r := range allRows(n, testKeyARN) {
		if len(r.context) == 0 || notRun[r.desc()] {
			continue
		}

		ctxRows++

		if r.role != role {
			assert.Contains(t, lines, "ok  "+r.desc(), "文書を読めた role の行は、文に当たらないキーを数えない")

			continue
		}

		roleCtxRows++

		assert.Contains(t, lines, "NG  "+r.desc()+"（評価に足りない context: "+strings.TrimSpace(strings.Repeat(key+" ", len(r.actions)))+"）")
	}

	return ctxRows, roleCtxRows
}

// assertRowsRejectDecision は、表のどの行も、すべての action に decision が返れば、want と違う判定として NG になることを
// 確かめる。
func assertRowsRejectDecision(t *testing.T, n names, decision string) {
	t.Helper()

	for _, r := range allRows(n, testKeyARN) {
		f := &fakeAWS{t: t, handler: func(args []string) (awsResult, bool) { return simResult(simActions(args), decision), true }}

		v, err := simCheck(r, n).eval(newQuery(f.fn, testRegion))

		require.NoError(t, err)
		assert.False(t, v.ok, r.desc())
		assert.Contains(t, v.reason, "違う判定: "+r.actions[0]+"="+decision, r.desc())
	}
}

// startFailingOn は、引数をつないだ文字列が failing を含む呼び出しだけを起動の失敗にし、ほかを fn に委ねる awsFunc。
func startFailingOn(fn awsFunc, failing string) awsFunc {
	return func(args ...string) awsResult {
		if strings.Contains(strings.Join(args, " "), failing) {
			return awsResult{err: os.ErrNotExist}
		}

		return fn(args...)
	}
}

// testReferenceDir は、make tf-policy の -out。plans.txt と inputs/ を持つ。
const testReferenceDir = "tmp/tf-policy/run"

var (
	testReferenceList = testReferenceDir + "/plans.txt"
	testReferencePlan = testReferenceDir + "/inputs/state-backend.json"
)

// referenceFiles は、plans.txt に state-backend の plan を挙げ、inputs に plan を置いた tf-policy の出力を読む。
func referenceFiles(plan string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		switch p {
		case testReferenceList:
			return []byte(testReferenceDir + "/runs/finops.jsonl\n" + testReferenceDir + "/runs/state-backend.jsonl\n"), nil
		case testReferencePlan:
			return []byte(plan), nil
		}

		return nil, os.ErrNotExist
	}
}

func referencePlanJSON(t *testing.T) string {
	t.Helper()

	b, err := json.Marshal(map[string]any{"resource_changes": []any{
		map[string]any{"address": "module.state_backend.module.plan_output.aws_s3_bucket_policy.this",
			"change": map[string]any{"after": map[string]any{"policy": `{"Statement":[{"Effect":"Deny","Principal":"arn:aws:iam::123456789012:root"}]}`}}},
		map[string]any{"address": "module.state_backend.module.apply_output.aws_s3_bucket_policy.this",
			"change": map[string]any{"after": map[string]any{"policy": `{"Statement":[{"Sid":"apply"}]}`}}},
		map[string]any{"address": "module.other", "change": map[string]any{"after": nil}},
	}})
	require.NoError(t, err)

	return string(b)
}

func Test_referencePolicy(t *testing.T) {
	t.Parallel()

	t.Run("module の文書を読み、アカウント ID を置き換える", func(t *testing.T) {
		t.Parallel()

		doc, reason := referencePolicy(referenceFiles(referencePlanJSON(t)), testReferenceDir, "plan_output", "999999999999")

		assert.Empty(t, reason)
		assert.Equal(t, `{"Statement":[{"Effect":"Deny","Principal":"arn:aws:iam::999999999999:root"}]}`, doc)
	})

	dup := strings.Replace(referencePlanJSON(t), `{"address":"module.other"`,
		`{"address":"module.state_backend.module.apply_output.aws_s3_bucket_policy.this","change":{"after":{"policy":"{}"}}},{"address":"module.other"`, 1)

	for name, tc := range map[string]struct {
		content string
		module  string
		want    string
	}{
		"JSON でない": {"x", "plan_output", testReferencePlan + " を JSON の object として読めない"},
		"null":     {"null", "plan_output", testReferencePlan + " を JSON の object として読めない"},
		"空":        {"", "plan_output", testReferencePlan + " を JSON の object として読めない"},
		"配列":       {"[{}]", "plan_output", testReferencePlan + " を JSON の object として読めない"},
		"resource_changes が空の配列": {`{"resource_changes":[]}`, "plan_output",
			testReferencePlan + " に module.state_backend.module.plan_output.aws_s3_bucket_policy.this の policy が1つではない（0 個）"},
		"resource_changes が配列でない": {`{"resource_changes":{}}`, "plan_output", testReferencePlan + " に resource_changes の配列が無い"},
		"resource_changes が無い":    {`{}`, "plan_output", testReferencePlan + " に resource_changes の配列が無い"},
		"address が無い": {referencePlanJSON(t), "none",
			testReferencePlan + " に module.state_backend.module.none.aws_s3_bucket_policy.this の policy が1つではない（0 個）"},
		"address が2つ": {dup, "apply_output",
			testReferencePlan + " に module.state_backend.module.apply_output.aws_s3_bucket_policy.this の policy が1つではない（2 個）"},
		"policy が null": {`{"resource_changes":[{"address":"module.state_backend.module.plan_output.aws_s3_bucket_policy.this","change":{"after":{"policy":null}}}]}`, "plan_output",
			testReferencePlan + " に module.state_backend.module.plan_output.aws_s3_bucket_policy.this の policy が1つではない（1 個）"},
		"after が null": {`{"resource_changes":[{"address":"module.state_backend.module.plan_output.aws_s3_bucket_policy.this","change":{"after":null}}]}`, "plan_output",
			testReferencePlan + " に module.state_backend.module.plan_output.aws_s3_bucket_policy.this の policy が1つではない（1 個）"},
		"policy が無い": {`{"resource_changes":[{"address":"module.state_backend.module.plan_output.aws_s3_bucket_policy.this","change":{"after":{}}}]}`, "plan_output",
			testReferencePlan + " に module.state_backend.module.plan_output.aws_s3_bucket_policy.this の policy が1つではない（1 個）"},
		"policy が空": {`{"resource_changes":[{"address":"module.state_backend.module.plan_output.aws_s3_bucket_policy.this","change":{"after":{"policy":""}}}]}`, "plan_output",
			testReferencePlan + " に module.state_backend.module.plan_output.aws_s3_bucket_policy.this の policy が1つではない（1 個）"},
		"policy が文字列でない": {`{"resource_changes":[{"address":"module.state_backend.module.plan_output.aws_s3_bucket_policy.this","change":{"after":{"policy":{"Statement":[]}}}}]}`, "plan_output",
			testReferencePlan + " に module.state_backend.module.plan_output.aws_s3_bucket_policy.this の policy が1つではない（1 個）"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			doc, reason := referencePolicy(referenceFiles(tc.content), testReferenceDir, tc.module, testAccount)

			assert.Empty(t, doc)
			assert.Equal(t, tc.want, reason)
		})
	}

	t.Run("plans.txt の行の CRLF と前後の空白を外して state-backend の plan を見つける", func(t *testing.T) {
		t.Parallel()

		files := referenceFiles(referencePlanJSON(t))

		doc, reason := referencePolicy(func(p string) ([]byte, error) {
			if p == testReferenceList {
				return []byte(testReferenceDir + "/runs/finops.jsonl\r\n  " + testReferenceDir + "/runs/state-backend.jsonl \r\n"), nil
			}

			return files(p)
		}, testReferenceDir, "plan_output", testAccount)

		assert.Empty(t, reason)
		assert.NotEmpty(t, doc)
	})

	t.Run("plans.txt を読めなければ、inputs を読まずに理由を返す", func(t *testing.T) {
		t.Parallel()

		var read []string

		doc, reason := referencePolicy(func(p string) ([]byte, error) {
			read = append(read, p)

			return nil, os.ErrNotExist
		}, testReferenceDir, "plan_output", testAccount)

		assert.Empty(t, doc)
		assert.Equal(t, testReferenceList+" を読めない（make tf-policy を走らせてください）: "+os.ErrNotExist.Error(), reason)
		assert.Equal(t, []string{testReferenceList}, read)
	})

	for name, list := range map[string]string{
		"空":           "",
		"ほかの root だけ": testReferenceDir + "/runs/finops.jsonl\n",
		"空行と空白だけ":     "\n  \r\n\t\n",
		"拡張子が違う":      testReferenceDir + "/runs/state-backend.json\n",
		"名前が state-backend を含むだけ": testReferenceDir + "/runs/state-backend-x.jsonl\n" + testReferenceDir + "/runs/x-state-backend.jsonl\n",
	} {
		t.Run("plans.txt が"+name+"なら、今回の出力ではないので inputs を読まない", func(t *testing.T) {
			t.Parallel()

			doc, reason := referencePolicy(func(p string) ([]byte, error) {
				if p == testReferenceList {
					return []byte(list), nil
				}

				require.Fail(t, "plans.txt のほかを読んだ", p)

				return nil, os.ErrNotExist
			}, testReferenceDir, "plan_output", testAccount)

			assert.Empty(t, doc)
			assert.Equal(t, testReferenceList+" に state-backend の plan が無い（make tf-policy で state-backend の plan が落ちた）", reason)
		})
	}

	t.Run("plans.txt にあっても inputs の plan を読めなければ理由を返す", func(t *testing.T) {
		t.Parallel()

		files := referenceFiles("")

		_, reason := referencePolicy(func(p string) ([]byte, error) {
			if p == testReferencePlan {
				return nil, os.ErrNotExist
			}

			return files(p)
		}, testReferenceDir, "plan_output", testAccount)

		assert.Equal(t, testReferencePlan+" を読めない: "+os.ErrNotExist.Error(), reason)
	})

	t.Run("置き場は渡された dir から組む", func(t *testing.T) {
		t.Parallel()

		var read []string

		_, _ = referencePolicy(func(p string) ([]byte, error) {
			read = append(read, p)

			if p == "x/y/plans.txt" {
				return []byte("x/y/runs/state-backend.jsonl\n"), nil
			}

			return nil, os.ErrNotExist
		}, "x/y", "plan_output", testAccount)

		assert.Equal(t, []string{"x/y/plans.txt", "x/y/inputs/state-backend.json"}, read)
	})
}

func Test_outputDocument(t *testing.T) {
	t.Parallel()

	env := func(t *testing.T, source string, r awsResult) verifyEnv {
		t.Helper()

		f := verifyFake(t, map[string]awsResult{s3Key("get-bucket-policy", testPlanBucket): r}, nil)

		return verifyEnv{q: newQuery(f.fn, testRegion), n: testNames(""), source: source, referenceDir: testReferenceDir,
			readFile: referenceFiles(referencePlanJSON(t))}
	}

	for name, tc := range map[string]struct {
		source     string
		r          awsResult
		want       string
		wantReason string
	}{
		"live は Bucket に付いている文書":   {sourceLive, okResult(`{"Policy":"{\"a\":1}"}`), `{"a":1}`, ""},
		"live の呼び出しの失敗":            {sourceLive, failed("NoSuchBucketPolicy"), "", "呼び出しが失敗: NoSuchBucketPolicy"},
		"live の Policy が無い":        {sourceLive, okResult(`{}`), "", "文書を JSON の object として読めない"},
		"live の Policy が JSON でない": {sourceLive, okResult(`{"Policy":"[1]"}`), "", "文書を JSON の object として読めない"},
		"reference は plan の文書":     {sourceReference, okResult(""), `{"Statement":[{"Effect":"Deny","Principal":"arn:aws:iam::123456789012:root"}]}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			doc, reason, err := outputDocument(env(t, tc.source, tc.r), testPlanBucket, "plan_output")

			require.NoError(t, err)
			assert.Equal(t, tc.want, doc)
			assert.Equal(t, tc.wantReason, reason)
		})
	}

	t.Run("live で aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		e := env(t, sourceLive, okResult(""))
		e.q = newQuery(func(...string) awsResult { return awsResult{err: os.ErrNotExist} }, testRegion)

		_, _, err := outputDocument(e, testPlanBucket, "plan_output")

		require.ErrorIs(t, err, errAWSStart)
	})

	for _, policy := range []string{"x", "[1]"} {
		t.Run("reference の policy が "+policy+" なら読めない理由を返す", func(t *testing.T) {
			t.Parallel()

			b, err := json.Marshal(map[string]any{"resource_changes": []any{map[string]any{
				"address": "module.state_backend.module.plan_output.aws_s3_bucket_policy.this",
				"change":  map[string]any{"after": map[string]any{"policy": policy}},
			}}})
			require.NoError(t, err)

			e := env(t, sourceReference, okResult(""))
			e.readFile = referenceFiles(string(b))

			doc, reason, err := outputDocument(e, testPlanBucket, "plan_output")

			require.NoError(t, err)
			assert.Empty(t, doc)
			assert.Equal(t, "文書を JSON の object として読めない", reason)
		})
	}
}

// outputPolicyHandler は、出力の Bucket の表の行（Bucket Policy に docs の plan と apply の文書を含めたもの）の simulate に、
// 行の want を返す handler。
func outputPolicyHandler(n names, docs map[string]string) func(args []string) (awsResult, bool) {
	wants := map[string]string{}
	planRows, applyRows := outputPolicyRows(n)

	for doc, rows := range map[string][]simRow{docs["plan"]: planRows, docs["apply"]: applyRows} {
		for _, r := range rows {
			r.bucketPolicy, r.doc = true, doc
			wants[strings.Join(r.args(n), " ")] = r.want
		}
	}

	return func(args []string) (awsResult, bool) {
		want, ok := wants[strings.Join(args[:len(args)-4], " ")]
		if !ok {
			return awsResult{}, false
		}

		return simResult(simActions(args), want), true
	}
}

// withSuffix は、lines の各行の後ろに suffix を足したもの。
func withSuffix(lines []string, suffix string) []string {
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, l+suffix)
	}

	return out
}

// withoutFile は、missing だけを読めないことにし、ほかを readFile に委ねる。
func withoutFile(readFile func(string) ([]byte, error), missing string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if p == missing {
			return nil, os.ErrNotExist
		}

		return readFile(p)
	}
}

// startFailingOnArg は、引数に arg を持つ呼び出しだけを起動の失敗にし、ほかを fn に委ねる awsFunc。
func startFailingOnArg(fn awsFunc, arg string) awsFunc {
	return func(args ...string) awsResult {
		if slices.Contains(args, arg) {
			return awsResult{err: os.ErrNotExist}
		}

		return fn(args...)
	}
}

func Test_outputPolicySteps(t *testing.T) {
	t.Parallel()

	n := testNames("")
	pdoc := `{"Statement":[{"Sid":"plan"}]}`
	adoc := `{"Statement":[{"Sid":"apply"}]}`

	handler := func(docs map[string]string) func(args []string) (awsResult, bool) {
		return outputPolicyHandler(n, docs)
	}
	expected := func(source string, readable []string) []string {
		out := append([]string{"# 文書の出所: " + source}, readable...)
		out = append(append(out, "# plan の出力の Bucket"), expand(outputPolicyPlanDescs, "ok  ")...)
		out = append(append(out, "# apply の出力の Bucket"), expand(outputPolicyApplyDescs, "ok  ")...)

		return append(out, "# 結果: 14 件のうち NG 0 件")
	}
	readableOK := []string{"ok  plan の出力の Bucket の Bucket Policy の文書を読めた", "ok  apply の出力の Bucket の Bucket Policy の文書を読めた"}

	run := func(t *testing.T, e verifyEnv, f *fakeAWS) ([]string, error) {
		t.Helper()

		steps, err := outputPolicySteps(e)
		require.NoError(t, err)

		return runStepLines(t, f, steps)
	}

	t.Run("live の文書を含めて評価する", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: map[string]awsResult{
			s3Key("get-bucket-policy", testPlanBucket):  policyResult(t, pdoc),
			s3Key("get-bucket-policy", testApplyBucket): policyResult(t, adoc),
		}, handler: handler(map[string]string{"plan": pdoc, "apply": adoc})}

		lines, err := run(t, verifyEnv{q: newQuery(f.fn, testRegion), n: n, source: sourceLive}, f)

		require.NoError(t, err)
		assert.Equal(t, expected("live", readableOK), lines)
	})

	t.Run("reference の文書を、アカウント ID を置き換えて評価する", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, handler: handler(map[string]string{
			"plan":  `{"Statement":[{"Effect":"Deny","Principal":"arn:aws:iam::123456789012:root"}]}`,
			"apply": `{"Statement":[{"Sid":"apply"}]}`,
		})}
		e := verifyEnv{q: newQuery(f.fn, testRegion), n: n, source: sourceReference, referenceDir: testReferenceDir,
			readFile: referenceFiles(referencePlanJSON(t))}

		lines, err := run(t, e, f)

		require.NoError(t, err)
		assert.Equal(t, expected("reference", readableOK), lines)
	})

	t.Run("文書を読めなければ、その Bucket の行は aws を呼ばずにすべて NG", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: map[string]awsResult{
			s3Key("get-bucket-policy", testPlanBucket):  awsError("NoSuchBucketPolicy"),
			s3Key("get-bucket-policy", testApplyBucket): policyResult(t, adoc),
		}, handler: handler(map[string]string{"apply": adoc})}

		lines, err := run(t, verifyEnv{q: newQuery(f.fn, testRegion), n: n, source: sourceLive}, f)

		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, lines, "NG  plan の出力の Bucket の Bucket Policy の文書を読めた（呼び出しが失敗: An error occurred (NoSuchBucketPolicy) when calling the X operation: detail）")

		assert.Subset(t, lines, withSuffix(expand(outputPolicyPlanDescs, "NG  "), "（Bucket Policy の文書を読めない）"))
		assert.Equal(t, "# 結果: 14 件のうち NG 9 件", lines[len(lines)-1])
	})

	t.Run("reference の文書は、実際のアカウント ID に置き換えて評価する", func(t *testing.T) {
		t.Parallel()

		other := newNames(verifyOptions{project: testProject, region: testRegion}, "210987654321")
		f := &fakeAWS{t: t, handler: outputPolicyHandler(other, map[string]string{
			"plan":  `{"Statement":[{"Effect":"Deny","Principal":"arn:aws:iam::210987654321:root"}]}`,
			"apply": `{"Statement":[{"Sid":"apply"}]}`,
		})}
		e := verifyEnv{q: newQuery(f.fn, testRegion), n: other, source: sourceReference, referenceDir: testReferenceDir,
			readFile: referenceFiles(referencePlanJSON(t))}

		lines, err := run(t, e, f)

		require.NoError(t, err)
		assert.Equal(t, "# 結果: 14 件のうち NG 0 件", lines[len(lines)-1])
		assert.Len(t, f.calls, 12)
		assertNoCallContains(t, f.calls, testAccount)
	})

	t.Run("apply の文書だけ読めなければ、apply の側だけ NG", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: map[string]awsResult{
			s3Key("get-bucket-policy", testPlanBucket):  policyResult(t, pdoc),
			s3Key("get-bucket-policy", testApplyBucket): failed("denied"),
		}, handler: handler(map[string]string{"plan": pdoc})}

		lines, err := run(t, verifyEnv{q: newQuery(f.fn, testRegion), n: n, source: sourceLive}, f)

		require.ErrorIs(t, err, errMismatch)
		assert.Equal(t, "ok  plan の出力の Bucket の Bucket Policy の文書を読めた", lines[1])
		assert.Equal(t, "NG  apply の出力の Bucket の Bucket Policy の文書を読めた（呼び出しが失敗: denied）", lines[2])
		assert.Equal(t, "# 結果: 14 件のうち NG 5 件", lines[len(lines)-1])
	})

	t.Run("Policy が JSON でなければ、読めた確認とその Bucket の行が NG", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: map[string]awsResult{
			s3Key("get-bucket-policy", testPlanBucket):  okResult(`{"Policy":"x"}`),
			s3Key("get-bucket-policy", testApplyBucket): policyResult(t, adoc),
		}, handler: handler(map[string]string{"apply": adoc})}

		lines, err := run(t, verifyEnv{q: newQuery(f.fn, testRegion), n: n, source: sourceLive}, f)

		require.ErrorIs(t, err, errMismatch)
		assert.Equal(t, "NG  plan の出力の Bucket の Bucket Policy の文書を読めた（文書を JSON の object として読めない）", lines[1])
		assert.Equal(t, "# 結果: 14 件のうち NG 9 件", lines[len(lines)-1])
	})

	for name, tc := range map[string]struct {
		readFile func(t *testing.T) func(string) ([]byte, error)
		result   string
	}{
		"tf-policy の出力が無い": {func(*testing.T) func(string) ([]byte, error) {
			return func(string) ([]byte, error) { return nil, os.ErrNotExist }
		}, "# 結果: 14 件のうち NG 14 件"},
		"plans.txt はあるが inputs の plan が無い": {func(t *testing.T) func(string) ([]byte, error) {
			return withoutFile(referenceFiles(referencePlanJSON(t)), testReferencePlan)
		}, "# 結果: 14 件のうち NG 14 件"},
		"reference の plan に apply_output だけ無い": {func(t *testing.T) func(string) ([]byte, error) {
			return referenceFiles(strings.Replace(referencePlanJSON(t), "module.state_backend.module.apply_output", "module.x", 1))
		}, "# 結果: 14 件のうち NG 5 件"},
	} {
		t.Run(name+"なら、読めない側が NG", func(t *testing.T) {
			t.Parallel()

			f := &fakeAWS{t: t, handler: handler(map[string]string{
				"plan": `{"Statement":[{"Effect":"Deny","Principal":"arn:aws:iam::123456789012:root"}]}`,
			})}
			e := verifyEnv{q: newQuery(f.fn, testRegion), n: n, source: sourceReference, referenceDir: testReferenceDir, readFile: tc.readFile(t)}

			lines, err := run(t, e, f)

			require.ErrorIs(t, err, errMismatch)
			assert.Equal(t, tc.result, lines[len(lines)-1])
		})
	}

	t.Run("文書の Statement が1文の object なら読めた", func(t *testing.T) {
		t.Parallel()

		doc := `{"Statement":{"Effect":"Deny"}}`
		f := &fakeAWS{t: t, responses: map[string]awsResult{
			s3Key("get-bucket-policy", testPlanBucket):  policyResult(t, doc),
			s3Key("get-bucket-policy", testApplyBucket): policyResult(t, adoc),
		}, handler: handler(map[string]string{"plan": doc, "apply": adoc})}

		lines, err := run(t, verifyEnv{q: newQuery(f.fn, testRegion), n: n, source: sourceLive}, f)

		require.NoError(t, err)
		assert.Equal(t, "ok  plan の出力の Bucket の Bucket Policy の文書を読めた", lines[1])
	})

	for name, doc := range map[string]string{
		"文が無い":           `{"Statement":[]}`,
		"1文の object が空":  `{"Statement":{}}`,
		"Statement が無い":  `{}`,
		"Statement が真偽値": `{"Statement":true}`,
	} {
		t.Run("文書の"+name+"なら、読めた確認が NG", func(t *testing.T) {
			t.Parallel()

			f := &fakeAWS{t: t, responses: map[string]awsResult{
				s3Key("get-bucket-policy", testPlanBucket):  policyResult(t, doc),
				s3Key("get-bucket-policy", testApplyBucket): policyResult(t, adoc),
			}, handler: handler(map[string]string{"plan": doc, "apply": adoc})}

			lines, err := run(t, verifyEnv{q: newQuery(f.fn, testRegion), n: n, source: sourceLive}, f)

			require.ErrorIs(t, err, errMismatch)
			assert.Equal(t, "NG  plan の出力の Bucket の Bucket Policy の文書を読めた", lines[1])
		})
	}

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		for _, bucket := range []string{testPlanBucket, testApplyBucket} {
			f := &fakeAWS{t: t, responses: map[string]awsResult{
				s3Key("get-bucket-policy", testPlanBucket):  policyResult(t, pdoc),
				s3Key("get-bucket-policy", testApplyBucket): policyResult(t, adoc),
			}}
			q := newQuery(startFailingOnArg(f.fn, bucket), testRegion)

			_, err := outputPolicySteps(verifyEnv{q: q, n: n, source: sourceLive})

			require.ErrorIs(t, err, errAWSStart, bucket)
		}
	})
}

func Test_outputPolicyRows(t *testing.T) {
	t.Parallel()

	planRows, applyRows := outputPolicyRows(testNames(""))

	require.Len(t, planRows, len(outputPolicyPlanDescs))
	require.Len(t, applyRows, len(outputPolicyApplyDescs))
	assert.Equal(t, outputPolicyCount, len(planRows)+len(applyRows)+2, "文書を読めた確認の2件を足して14件")

	for _, r := range append(planRows, applyRows...) {
		assert.NotEmpty(t, r.actions, r.desc())
		assert.Contains(t, []string{allowed, explicitDeny}, r.want, r.desc())
		assert.Empty(t, r.context, "Bucket Policy の行の context は args が組む")
	}

	// apply の出力の Bucket の行の action は、表と独立に書いた一覧と同じ。desc は action の件数しか持たない。
	var applyActions [][]string
	for _, r := range applyRows {
		applyActions = append(applyActions, r.actions)
	}

	assert.Equal(t, [][]string{
		{"s3:PutObject"},
		{"s3:PutObject"},
		{"s3:PutObject"},
		{"s3:DeleteObject", "s3:DeleteObjectVersion"},
	}, applyActions)
}

func Test_identityCenterGate(t *testing.T) {
	t.Parallel()

	n := testNames("")

	for name, tc := range map[string]struct {
		r     awsResult
		state gateState
	}{
		"governance-3 が付いていれば attached": {okResult(governanceAttached), gateAttached},
		"付いていなければ absent":               {okResult(noneAttached), gateAbsent},
		"一覧が配列でなければ unknown":            {okResult(`{"AttachedPolicies":{"PolicyName":"tabp-admin-ci-governance-read-2"}}`), gateUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, err := identityCenterGate(newQuery(verifyFake(t, map[string]awsResult{attachedIdentityKey: tc.r}, nil).fn, testRegion), n)

			require.NoError(t, err)
			assert.Equal(t, tc.state, g.state)
		})
	}

	t.Run("読めなければ unknown で、NG の確認を持つ", func(t *testing.T) {
		t.Parallel()

		g, err := identityCenterGate(newQuery(verifyFake(t, map[string]awsResult{attachedIdentityKey: failed("denied")}, nil).fn, testRegion), n)

		require.NoError(t, err)
		assert.Equal(t, gateUnknown, g.state)

		v, _ := g.ng.eval(nil)
		assert.Equal(t, "apply-identity: list-attached-role-policies を読めないので、IAM Identity Center の policy が付いているかを決められない", g.ng.desc)
		assert.Equal(t, verdict{reason: "呼び出しが失敗: denied"}, v)
	})

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		_, err := identityCenterGate(newQuery(func(...string) awsResult { return awsResult{err: os.ErrNotExist} }, testRegion), n)

		require.ErrorIs(t, err, errAWSStart)
	})
}

func Test_ec2ReportGate(t *testing.T) {
	t.Parallel()

	n := testNames("")

	for name, tc := range map[string]struct {
		r     awsResult
		state gateState
	}{
		"governance-4 が付いていれば attached": {okResult(governance4Attached), gateAttached},
		"付いていなければ absent":               {okResult(governanceAttached), gateAbsent},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			g, err := ec2ReportGate(newQuery(verifyFake(t, map[string]awsResult{attachedIdentityKey: tc.r}, nil).fn, testRegion), n)

			require.NoError(t, err)
			assert.Equal(t, tc.state, g.state)
		})
	}

	t.Run("読めなければ unknown で、NG の確認を持つ", func(t *testing.T) {
		t.Parallel()

		g, err := ec2ReportGate(newQuery(verifyFake(t, map[string]awsResult{attachedIdentityKey: failed("denied")}, nil).fn, testRegion), n)

		require.NoError(t, err)
		assert.Equal(t, gateUnknown, g.state)
		assert.Equal(t, "apply-identity: list-attached-role-policies を読めないので、account status report の policy が付いているかを決められない", g.ng.desc)
	})
}

func Test_ec2ReportGateOf(t *testing.T) {
	t.Parallel()

	n := testNames("")

	for name, tc := range map[string]struct {
		got   []string
		state gateState
	}{
		"governance-4 が在れば attached": {[]string{"tabp-admin-ci-apply-identity-manage", "tabp-admin-ci-apply-identity-governance-4"}, gateAttached},
		"governance-4 が無ければ absent":  {[]string{"tabp-admin-ci-apply-identity-manage", "tabp-admin-ci-apply-identity-governance-3"}, gateAbsent},
		"空なら absent":                 {nil, gateAbsent},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.state, ec2ReportGateOf(n, tc.got).state)
		})
	}
}

func Test_identityCenterGateOf(t *testing.T) {
	t.Parallel()

	n := testNames("")

	for name, tc := range map[string]struct {
		got   []string
		state gateState
	}{
		"governance-3 が在れば attached":     {[]string{"tabp-admin-ci-apply-identity-governance-3"}, gateAttached},
		"1つ目の統制の読み取りは数えない":               {[]string{"tabp-admin-ci-apply-identity-governance-3", "tabp-admin-ci-governance-read"}, gateAttached},
		"governance-3 が無ければ absent":      {[]string{"tabp-admin-ci-apply-identity-manage"}, gateAbsent},
		"空なら absent":                     {nil, gateAbsent},
		"governance-read-2 が在れば unknown": {[]string{"tabp-admin-ci-apply-identity-governance-3", "tabp-admin-ci-governance-read-2"}, gateUnknown},
		"governance-read-2 だけでも unknown": {[]string{"tabp-admin-ci-governance-read-2"}, gateUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.state, identityCenterGateOf(n, tc.got).state)
		})
	}

	t.Run("governance-read-2 が付いていれば、付いている名前を理由に持つ NG", func(t *testing.T) {
		t.Parallel()

		g := identityCenterGateOf(n, []string{"tabp-admin-ci-apply-identity-manage", "tabp-admin-ci-governance-read-2"})
		v, _ := g.ng.eval(nil)

		assert.Equal(t, "apply-identity に、plan の role にだけ付く IAM Identity Center の読み取りの policy が付いている", g.ng.desc)
		assert.Equal(t, verdict{reason: "tabp-admin-ci-apply-identity-manage、tabp-admin-ci-governance-read-2"}, v)
	})
}

func Test_identityCenterInstance(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		r    awsResult
		want instanceRef
	}{
		"1つなら、その ARN": {okResult(listInstancesBody), testInstance},
		"0個なら理由を持つ":   {okResult(`{"Instances":[]}`), instanceRef{arn: unreadInstance.arn, reason: "インスタンスが 0 個"}},
		"2つなら理由を持つ": {okResult(`{"Instances":[{"InstanceArn":"arn:aws:sso:::instance/ssoins-1111111111111111"},{"InstanceArn":"arn:aws:sso:::instance/ssoins-2222222222222222"}]}`),
			instanceRef{arn: unreadInstance.arn, reason: "インスタンスが 2 個"}},
		"一覧が配列でなければ理由を持つ":         {okResult(`{"Instances":{}}`), instanceRef{arn: unreadInstance.arn, reason: "応答を読めない"}},
		"ARN が文字列でなければ理由を持つ":      {okResult(`{"Instances":[{"InstanceArn":1}]}`), instanceRef{arn: unreadInstance.arn, reason: "応答を読めない"}},
		"ARN がインスタンスの形でなければ理由を持つ": {okResult(`{"Instances":[{"InstanceArn":"arn:aws:sso:::permissionSet/x"}]}`), instanceRef{arn: unreadInstance.arn, reason: "応答を読めない"}},
		"呼び出しが失敗すれば理由を持つ":         {failed("denied"), instanceRef{arn: unreadInstance.arn, reason: "呼び出しが失敗: denied"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := identityCenterInstance(newQuery(verifyFake(t, map[string]awsResult{listInstancesKey: tc.r}, nil).fn, testRegion))

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		_, err := identityCenterInstance(newQuery(func(...string) awsResult { return awsResult{err: os.ErrNotExist} }, testRegion))

		require.ErrorIs(t, err, errAWSStart)
	})
}

func Test_organizationRef(t *testing.T) {
	t.Parallel()

	n := newNames(verifyOptions{project: testProject, region: testRegion}, testAccount)
	key := func(args ...string) string { return jsonKey(append([]string{"organizations"}, args...)...) }
	describeKey, accountsKey, parentsKey := key("describe-organization"), key("list-accounts"), key("list-parents", "--child-id", "111111111111")
	org := okResult(`{"Organization":{"Id":"o-exampleorg1","MasterAccountId":"` + testAccount + `"}}`)
	accounts := okResult(`{"Accounts":[{"Name":"tabp-security","Id":"111111111111"},{"Name":"tabp-dev","Id":"222222222222"}]}`)
	parents := okResult(`{"Parents":[{"Id":"ou-ab12-10000001","Type":"ORGANIZATIONAL_UNIT"}]}`)
	unread := func(reason string) orgRef {
		return orgRef{account: unreadOrg.account, ou: unreadOrg.ou, reason: reason}
	}

	for name, tc := range map[string]struct {
		r    map[string]awsResult
		want orgRef
	}{
		"組織と security とその親の OU を読めば、その ARN": {map[string]awsResult{describeKey: org, accountsKey: accounts, parentsKey: parents}, testOrg},
		"組織を読めなければ理由を持つ":                    {map[string]awsResult{describeKey: failed("denied")}, unread("組織を読めない: 呼び出しが失敗: denied")},
		"組織 ID の形でなければ理由を持つ":                {map[string]awsResult{describeKey: okResult(`{"Organization":{"Id":"x","MasterAccountId":"` + testAccount + `"}}`)}, unread("組織の応答を読めない")},
		"管理アカウントが12桁でなければ理由を持つ":             {map[string]awsResult{describeKey: okResult(`{"Organization":{"Id":"o-exampleorg1","MasterAccountId":"1"}}`)}, unread("組織の応答を読めない")},
		"アカウントの一覧を読めなければ理由を持つ":              {map[string]awsResult{describeKey: org, accountsKey: failed("denied")}, unread("アカウントの一覧を読めない: 呼び出しが失敗: denied")},
		"一覧が配列でなければ理由を持つ":                   {map[string]awsResult{describeKey: org, accountsKey: okResult(`{"Accounts":{}}`)}, unread("アカウントの一覧の応答を読めない")},
		"security が無ければ理由を持つ":               {map[string]awsResult{describeKey: org, accountsKey: okResult(`{"Accounts":[{"Name":"tabp-dev","Id":"222222222222"}]}`)}, unread("アカウント tabp-security が 0 個")},
		"security が2つなら理由を持つ": {map[string]awsResult{describeKey: org, accountsKey: okResult(`{"Accounts":[{"Name":"tabp-security","Id":"111111111111"},{"Name":"tabp-security","Id":"333333333333"}]}`)},
			unread("アカウント tabp-security が 2 個")},
		"security の ID が12桁でなければ数えない": {map[string]awsResult{describeKey: org, accountsKey: okResult(`{"Accounts":[{"Name":"tabp-security","Id":"x"}]}`)}, unread("アカウント tabp-security が 0 個")},
		"親を読めなければ理由を持つ":               {map[string]awsResult{describeKey: org, accountsKey: accounts, parentsKey: failed("denied")}, unread("アカウント tabp-security の親を読めない: 呼び出しが失敗: denied")},
		"親が2つなら理由を持つ":                 {map[string]awsResult{describeKey: org, accountsKey: accounts, parentsKey: okResult(`{"Parents":[{"Id":"ou-ab12-10000001"},{"Id":"ou-ab12-10000002"}]}`)}, unread("アカウント tabp-security の親の応答を読めない")},
		"親が Root なら理由を持つ":             {map[string]awsResult{describeKey: org, accountsKey: accounts, parentsKey: okResult(`{"Parents":[{"Id":"r-ab12","Type":"ROOT"}]}`)}, unread("アカウント tabp-security の親が OU ではない")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := organizationRef(newQuery(verifyFake(t, tc.r, nil).fn, testRegion), n)

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			// 理由に組織 ID とアカウント ID を入れない。
			for _, id := range []string{"o-exampleorg1", testAccount, "111111111111", "333333333333", "ou-ab12-10000001"} {
				assert.NotContains(t, got.reason, id)
			}
		})
	}

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		_, err := organizationRef(newQuery(func(...string) awsResult { return awsResult{err: os.ErrNotExist} }, testRegion), n)

		require.ErrorIs(t, err, errAWSStart)
	})

	t.Run("組織の ARN を読めなければ、それを Resource にする行を評価しない", func(t *testing.T) {
		t.Parallel()

		var marked int

		for _, s := range permissionSections(n, testKeyARN, "", testInstance, unread("組織を読めない: x")) {
			for _, r := range slices.Concat(s.rows, s.gated) {
				if r.resource == unreadOrg.account || r.resource == unreadOrg.ou {
					assert.Equal(t, "組織の ARN を読めない: 組織を読めない: x", r.unresolved)

					marked++
				}
			}
		}

		// 委任管理者の指定の6行と、組織のアカウントと OU の読み取りの2行。
		assert.Equal(t, 8, marked)
	})
}

func Test_simEval(t *testing.T) {
	t.Parallel()

	n := testNames("")
	row := sim(allowed, "plan", "arn:x", "s3:A")
	key := jsonKey(row.args(n)...)

	for name, tc := range map[string]struct {
		r    awsResult
		want verdict
	}{
		"すべて want なら ok":   {simResult([]string{"s3:A"}, allowed), verdict{ok: true}},
		"違う判定なら NG":        {simResult([]string{"s3:A"}, implicitDeny), verdict{reason: "違う判定: s3:A=implicitDeny"}},
		"結果の配列が無ければ読めない":   {okResult(`{}`), verdict{reason: "応答を読めない"}},
		"結果の要素を読めなければ読めない": {okResult(`{"EvaluationResults":["x"]}`), verdict{reason: "応答を読めない"}},
		"呼び出しの失敗は理由にする":    {failed("NoSuchEntity"), verdict{reason: "呼び出しが失敗: NoSuchEntity"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := verifyFake(t, map[string]awsResult{key: tc.r}, nil)

			v, err := simEval(newQuery(f.fn, testRegion), row, n)

			require.NoError(t, err)
			assert.Equal(t, tc.want, v)
		})
	}

	t.Run("unresolved なら aws を呼ばずに、それを理由とする NG", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, nil, nil)
		r := row
		r.unresolved = "読めない"

		v, err := simEval(newQuery(f.fn, testRegion), r, n)

		require.NoError(t, err)
		assert.Equal(t, verdict{reason: "読めない"}, v)
		assert.Empty(t, f.calls)
	})

	t.Run("Bucket Policy と docs を併せ持つ行は、aws を呼ばずに NG", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, nil, nil)
		r := row
		r.bucketPolicy, r.docs = true, []string{"{}"}

		v, err := simEval(newQuery(f.fn, testRegion), r, n)

		require.NoError(t, err)
		assert.Equal(t, verdict{reason: "Bucket Policy を含む行は、plan の文書では評価しない"}, v)
		assert.Empty(t, f.calls)
	})

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, map[string]awsResult{key: {err: os.ErrNotExist}}, nil)

		_, err := simEval(newQuery(f.fn, testRegion), row, n)

		require.ErrorIs(t, err, errAWSStart)
	})
}

func Test_collectSimResults(t *testing.T) {
	t.Parallel()

	results := func(t *testing.T, body string) []any {
		t.Helper()

		var list []any
		require.NoError(t, json.Unmarshal([]byte(body), &list))

		return list
	}

	t.Run("返った action・want と違う判定・足りない context を、結果の順に集める", func(t *testing.T) {
		t.Parallel()

		row := sim(allowed, "plan", "arn:x", "s3:A", "s3:B")
		row.omitted = []string{"AWS:Omitted"}

		got, ok := collectSimResults(row, results(t, `[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":["aws:x","aws:omitted"]},`+
			`{"EvalActionName":"s3:B","EvalDecision":"implicitDeny","MissingContextValues":null}]`))

		require.True(t, ok)
		assert.Equal(t, simOutcome{got: []string{"s3:A", "s3:B"}, bad: []string{"s3:B=implicitDeny"}, missing: []string{"aws:x"}}, got)
	})

	t.Run("docs を持つ行は、行に関わる文の条件キーだけを足りない context に数える", func(t *testing.T) {
		t.Parallel()

		row := sim(allowed, "plan", "arn:x", "s3:A")
		row.docs = []string{`{"Statement":[{"Effect":"Allow","Action":"s3:B","Resource":"*","Condition":{"Bool":{"aws:x":"true"}}}]}`}

		got, ok := collectSimResults(row, results(t, `[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":["aws:x"]}]`))

		require.True(t, ok)
		assert.Empty(t, got.missing)
	})

	for name, body := range map[string]string{
		"要素が object でない":     `["x"]`,
		"action が無い":         `[{"EvalDecision":"allowed"}]`,
		"判定が文字列でない":          `[{"EvalActionName":"s3:A","EvalDecision":1}]`,
		"足りない context が文字列":  `[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":"aws:x"}]`,
		"足りない context の要素が数": `[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":[1]}]`,
	} {
		t.Run(name+"なら読めない", func(t *testing.T) {
			t.Parallel()

			_, ok := collectSimResults(sim(allowed, "plan", "arn:x", "s3:A"), results(t, body))

			assert.False(t, ok)
		})
	}
}

func Test_simVerdict(t *testing.T) {
	t.Parallel()

	plain := sim(allowed, "plan", "arn:x", "s3:A", "s3:B")
	withContext := simCtx(allowed, "plan", "arn:x", []string{ctxEntry("aws:x", "1", "string")}, "s3:A", "s3:B")

	for name, tc := range map[string]struct {
		row  simRow
		out  simOutcome
		want verdict
	}{
		"action が一致し、すべて want なら ok":            {plain, simOutcome{got: []string{"s3:B", "s3:A"}}, verdict{ok: true}},
		"context を与えない行は、足りない context を判定に使わない": {plain, simOutcome{got: []string{"s3:A", "s3:B"}, missing: []string{"aws:y"}}, verdict{ok: true}},
		"context を与える行は、足りない context で NG": {withContext, simOutcome{got: []string{"s3:A", "s3:B"}, bad: []string{"s3:A=implicitDeny"}, missing: []string{"aws:y"}},
			verdict{reason: "評価に足りない context: aws:y"}},
		"action が一致しなければ、返った件数と action を出す": {plain, simOutcome{got: []string{"s3:A"}}, verdict{reason: "返った action が要求と一致しない（返った件数 1 / 2: s3:A）"}},
		"0件なら、返った action を「なし」とする":          {plain, simOutcome{}, verdict{reason: "返った action が要求と一致しない（返った件数 0 / 2: なし）"}},
		"違う判定は、context を与えない行の足りない context を添える": {plain, simOutcome{got: []string{"s3:A", "s3:B"}, bad: []string{"s3:A=implicitDeny"}, missing: []string{"aws:y"}},
			verdict{reason: "違う判定: s3:A=implicitDeny、足りない context: aws:y"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, simVerdict(tc.row, tc.out))
		})
	}
}

func Test_accountIDsNamed(t *testing.T) {
	t.Parallel()

	list := []any{
		map[string]any{"Name": "tabp-security", "Id": "111111111111"},
		map[string]any{"Name": "tabp-log-archive", "Id": "222222222222"},
		map[string]any{"Name": "tabp-security", "Id": "x"},
		map[string]any{"Name": "tabp-security"},
		"x",
		map[string]any{"Name": "tabp-security", "Id": "333333333333"},
	}

	assert.Equal(t, []string{"111111111111", "333333333333"}, accountIDsNamed(list, "tabp-security"), "名前が一致し、ID が12桁のものだけ")
	assert.Empty(t, accountIDsNamed(list, "tabp-other"))
}

func Test_inlineRoleDocuments(t *testing.T) {
	t.Parallel()

	listInline := jsonKey("iam", "list-role-policies", "--role-name", "r")
	getInline := func(name string) string {
		return jsonKey("iam", "get-role-policy", "--role-name", "r", "--policy-name", name)
	}

	t.Run("inline policy の文書を、一覧の順に返す", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, map[string]awsResult{
			listInline:     okResult(`{"PolicyNames":["b","a"]}`),
			getInline("b"): okResult(`{"PolicyDocument":{"Sid":"b"}}`),
			getInline("a"): okResult(`{"PolicyDocument":{"Sid":"a"}}`),
		}, nil)

		docs, reason, err := inlineRoleDocuments(newQuery(f.fn, testRegion), "r")

		require.NoError(t, err)
		assert.Empty(t, reason)
		assert.Equal(t, []string{`{"Sid":"b"}`, `{"Sid":"a"}`}, docs)
	})

	for name, tc := range map[string]struct {
		responses map[string]awsResult
		reason    string
	}{
		"一覧の呼び出しの失敗": {map[string]awsResult{listInline: failed("denied")}, "呼び出しが失敗: denied"},
		"一覧が読めない":    {map[string]awsResult{listInline: okResult(`{"PolicyNames":[1]}`)}, "list-role-policies の応答を読めない"},
		"文書の呼び出しの失敗": {map[string]awsResult{listInline: okResult(`{"PolicyNames":["a"]}`), getInline("a"): failed("NoSuchEntity")}, "呼び出しが失敗: NoSuchEntity"},
		"文書が読めない":    {map[string]awsResult{listInline: okResult(`{"PolicyNames":["a"]}`), getInline("a"): okResult(`{}`)}, "get-role-policy の応答を読めない"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			docs, reason, err := inlineRoleDocuments(newQuery(verifyFake(t, tc.responses, nil).fn, testRegion), "r")

			require.NoError(t, err)
			assert.Nil(t, docs)
			assert.Equal(t, tc.reason, reason)
		})
	}
}

func Test_managedRoleDocuments(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:iam::123456789012:policy/m"

	listManaged := jsonKey("iam", "list-attached-role-policies", "--role-name", "r")
	good := map[string]awsResult{
		listManaged: okResult(`{"AttachedPolicies":[{"PolicyName":"m","PolicyArn":"` + arn + `"}]}`),
		jsonKey("iam", "get-policy", "--policy-arn", arn):                               okResult(`{"Policy":{"DefaultVersionId":"v2"}}`),
		jsonKey("iam", "get-policy-version", "--policy-arn", arn, "--version-id", "v2"): okResult(`{"PolicyVersion":{"Document":{"Sid":"m"}}}`),
	}

	t.Run("managed policy の既定の版の文書を返す", func(t *testing.T) {
		t.Parallel()

		docs, reason, err := managedRoleDocuments(newQuery(verifyFake(t, good, nil).fn, testRegion), "r")

		require.NoError(t, err)
		assert.Empty(t, reason)
		assert.Equal(t, []string{`{"Sid":"m"}`}, docs)
	})

	for name, tc := range map[string]struct {
		r      awsResult
		reason string
	}{
		"一覧の呼び出しの失敗": {failed("denied"), "呼び出しが失敗: denied"},
		"一覧が無い":      {okResult(`{}`), "list-attached-role-policies の応答を読めない"},
		"ARN が無い":    {okResult(`{"AttachedPolicies":[{"PolicyName":"m"}]}`), "list-attached-role-policies の応答を読めない"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			f := verifyFake(t, good, map[string]awsResult{listManaged: tc.r})

			docs, reason, err := managedRoleDocuments(newQuery(f.fn, testRegion), "r")

			require.NoError(t, err)
			assert.Nil(t, docs)
			assert.Equal(t, tc.reason, reason)
		})
	}

	t.Run("既定の版を読めなければ、その理由を返す", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, good, map[string]awsResult{jsonKey("iam", "get-policy", "--policy-arn", arn): failed("denied")})

		docs, reason, err := managedRoleDocuments(newQuery(f.fn, testRegion), "r")

		require.NoError(t, err)
		assert.Nil(t, docs)
		assert.Equal(t, "呼び出しが失敗: denied", reason)
	})
}

func Test_defaultVersionDocument(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:iam::123456789012:policy/m"

	getPolicy := jsonKey("iam", "get-policy", "--policy-arn", arn)
	getVersion := jsonKey("iam", "get-policy-version", "--policy-arn", arn, "--version-id", "v2")
	good := map[string]awsResult{
		getPolicy:  okResult(`{"Policy":{"DefaultVersionId":"v2"}}`),
		getVersion: okResult(`{"PolicyVersion":{"Document":{"Sid":"m"}}}`),
	}

	t.Run("既定の版の文書を返す", func(t *testing.T) {
		t.Parallel()

		doc, reason, err := defaultVersionDocument(newQuery(verifyFake(t, good, nil).fn, testRegion), arn)

		require.NoError(t, err)
		assert.Empty(t, reason)
		assert.JSONEq(t, `{"Sid":"m"}`, doc)
	})

	for name, tc := range map[string]struct {
		key    string
		r      awsResult
		reason string
	}{
		"get-policy の失敗":         {getPolicy, failed("denied"), "呼び出しが失敗: denied"},
		"既定の版が無い":                {getPolicy, okResult(`{"Policy":{}}`), "get-policy の応答を読めない"},
		"get-policy-version の失敗": {getVersion, failed("NoSuchEntity"), "呼び出しが失敗: NoSuchEntity"},
		"文書が object でない":         {getVersion, okResult(`{"PolicyVersion":{"Document":"x"}}`), "get-policy-version の応答を読めない"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()

			doc, reason, err := defaultVersionDocument(newQuery(verifyFake(t, good, map[string]awsResult{tc.key: tc.r}).fn, testRegion), arn)

			require.NoError(t, err)
			assert.Empty(t, doc)
			assert.Equal(t, tc.reason, reason)
		})
	}
}

func Test_roleContextDocs(t *testing.T) {
	t.Parallel()

	n := testNames("")
	empty := map[string][]string{}

	t.Run("どの role の文書も読めれば、確認を置かずに role ごとの文書を返す", func(t *testing.T) {
		t.Parallel()

		inline := map[string][]string{}
		want := map[string][]string{n.unlock: {}}

		for _, role := range n.ciRoles() {
			if role == n.unlock {
				continue
			}

			doc := `{"Statement":[{"Sid":"` + role + `"}]}`
			inline[role] = []string{doc}
			want[role] = []string{doc}
		}

		f := &fakeAWS{t: t, handler: liveHandler(n, inline, empty)}

		steps, docs, err := roleContextDocs(newQuery(f.fn, testRegion), n)

		require.NoError(t, err)
		assert.Empty(t, steps)
		assert.Equal(t, want, docs)
		assert.NotNil(t, docs[n.unlock], "policy の無い role の文書は nil ではない空の一覧")
	})

	t.Run("文書を読めない role は一覧に入れず、読めないことを NG とする確認を置く", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: map[string]awsResult{
			jsonKey("iam", "list-role-policies", "--role-name", n.roleName(n.plan)): failed("denied"),
		}, handler: liveHandler(n, empty, empty)}

		steps, docs, err := roleContextDocs(newQuery(f.fn, testRegion), n)

		require.NoError(t, err)
		require.Len(t, steps, 1)
		assert.Equal(t, n.plan+": policy の文書を読めないので、足りない context を行に関わる文に絞れない", steps[0].check.desc)

		v, err := steps[0].check.eval(nil)
		require.NoError(t, err)
		assert.Equal(t, verdict{reason: "呼び出しが失敗: denied"}, v)
		assert.NotContains(t, docs, n.plan)
		assert.Len(t, docs, len(n.ciRoles())-1)
	})

	t.Run("aws を起動できなければ errAWSStart", func(t *testing.T) {
		t.Parallel()

		f := &fakeAWS{t: t, responses: map[string]awsResult{
			jsonKey("iam", "list-role-policies", "--role-name", n.roleName(n.plan)): {err: os.ErrNotExist},
		}, handler: liveHandler(n, empty, empty)}

		_, _, err := roleContextDocs(newQuery(f.fn, testRegion), n)

		require.ErrorIs(t, err, errAWSStart)
	})
}

func Test_permissionRowSteps(t *testing.T) {
	t.Parallel()

	n := testNames("")
	keyRow := sim(allowed, "plan", testKeyARN, "kms:Decrypt")
	ctxRow := simCtx(allowed, "apply", "arn:x", []string{ctxEntry("aws:x", "1", "string")}, "s3:A")
	missing := okResult(`{"EvaluationResults":[{"EvalActionName":"s3:A","EvalDecision":"allowed","MissingContextValues":["aws:x"]}]}`)

	t.Run("行ごとに1つの確認を、行の順に置く", func(t *testing.T) {
		t.Parallel()

		steps := permissionRowSteps([]simRow{keyRow, ctxRow}, n, testKeyARN, "", nil)

		require.Len(t, steps, 2)
		assert.Equal(t, keyRow.desc(), steps[0].check.desc)
		assert.Equal(t, ctxRow.desc(), steps[1].check.desc)
	})

	t.Run("state の鍵の ARN を読めなければ、それを resource とする行は aws を呼ばずに NG", func(t *testing.T) {
		t.Parallel()

		steps := permissionRowSteps([]simRow{keyRow}, n, testKeyARN, "読めない", nil)
		f := verifyFake(t, nil, nil)

		v, err := steps[0].check.eval(newQuery(f.fn, testRegion))

		require.NoError(t, err)
		assert.Equal(t, verdict{reason: "state の鍵の ARN を読めない"}, v)
		assert.Empty(t, steps[0].check.calls)
		assert.Empty(t, f.calls)
	})

	t.Run("role の文書を持つ行は、行に関わらない足りない context を数えない", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, map[string]awsResult{jsonKey(ctxRow.args(n)...): missing}, nil)
		docs := map[string][]string{"apply": {`{"Statement":[{"Effect":"Allow","Action":"s3:B","Resource":"*"}]}`}}

		v, err := permissionRowSteps([]simRow{ctxRow}, n, testKeyARN, "", docs)[0].check.eval(newQuery(f.fn, testRegion))

		require.NoError(t, err)
		assert.Equal(t, verdict{ok: true}, v)
	})

	t.Run("role の文書を持たない行は、足りない context を絞らない", func(t *testing.T) {
		t.Parallel()

		f := verifyFake(t, map[string]awsResult{jsonKey(ctxRow.args(n)...): missing}, nil)

		v, err := permissionRowSteps([]simRow{ctxRow}, n, testKeyARN, "", nil)[0].check.eval(newQuery(f.fn, testRegion))

		require.NoError(t, err)
		assert.Equal(t, verdict{reason: "評価に足りない context: aws:x"}, v)
	})
}

func Test_gatedSectionSteps(t *testing.T) {
	t.Parallel()

	ng := fixedCheck("gate の NG", verdict{reason: "x"})
	s := section{
		gate: gateGovernance, gated: []simRow{sim(allowed, "plan", "arn:g", "s3:A")}, absentNote: "付いていない", unknownNote: "決められない",
	}
	withAbsentRows := s
	withAbsentRows.absentRows = []simRow{sim(implicitDeny, "plan", "arn:a", "s3:A")}
	withAbsentRows.attachedNote = "付いている"
	reporting := s
	reporting.reportGate = true

	for name, tc := range map[string]struct {
		s    section
		g    gateResult
		want []string
	}{
		"gate の無い区分は何も置かない":           {section{gate: gateNone, gated: s.gated}, gateResult{state: gateAttached}, nil},
		"付いていれば、条件つきの行を置く":            {s, gateResult{state: gateAttached}, []string{"note row arn:g"}},
		"付いていて注記があれば、行の後に注記を置く":       {withAbsentRows, gateResult{state: gateAttached}, []string{"note row arn:g", "note 付いている"}},
		"付いていなければ、付いていないときの行を置く":      {withAbsentRows, gateResult{state: gateAbsent}, []string{"note row arn:a"}},
		"付いていず、付いていないときの行が無ければ注記で飛ばす": {s, gateResult{state: gateAbsent}, []string{"skip 付いていない"}},
		"決められず、gate の NG を出す区分なら NG":  {reporting, gateResult{state: gateUnknown, ng: ng}, []string{"check gate の NG"}},
		"決められなければ注記で飛ばす":              {s, gateResult{state: gateUnknown, ng: ng}, []string{"skip 決められない"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, stepSummaries(gatedSectionSteps(tc.s, tc.g, rowNoteSteps)))
		})
	}
}

// rowNoteSteps は、行ごとに `row <resource>` の注記を置く、gatedSectionSteps の rowSteps の代わり。
func rowNoteSteps(rows []simRow) []step {
	steps := make([]step, 0, len(rows))
	for _, r := range rows {
		steps = append(steps, noteStep("row "+r.resource))
	}

	return steps
}

// stepSummaries は、steps を種類（note・skip・check）と、注記か確認の説明で縮めたもの。
func stepSummaries(steps []step) []string {
	var out []string

	for _, s := range steps {
		switch {
		case s.skipped:
			out = append(out, "skip "+s.note)
		case s.check.eval != nil:
			out = append(out, "check "+s.check.desc)
		default:
			out = append(out, "note "+s.note)
		}
	}

	return out
}

func Test_markUnreadOrgRows(t *testing.T) {
	t.Parallel()

	org := orgRef{account: "arn:account", ou: "arn:ou"}

	sectionsOf := func() []section {
		return []section{
			{rows: []simRow{{resource: "arn:account"}, {resource: "arn:other"}}, gated: []simRow{{resource: "arn:ou"}}},
			{absentRows: []simRow{{resource: "arn:account"}}},
		}
	}

	t.Run("組織の ARN を読めれば、どの行も変えない", func(t *testing.T) {
		t.Parallel()

		sections := sectionsOf()
		markUnreadOrgRows(sections, org)

		assert.Equal(t, sectionsOf(), sections)
	})

	t.Run("組織の ARN を読めなければ、rows と gated のうちそれを Resource にする行に理由を置く", func(t *testing.T) {
		t.Parallel()

		unread := org
		unread.reason = "x"
		sections := sectionsOf()

		markUnreadOrgRows(sections, unread)

		assert.Equal(t, "組織の ARN を読めない: x", sections[0].rows[0].unresolved)
		assert.Empty(t, sections[0].rows[1].unresolved)
		assert.Equal(t, "組織の ARN を読めない: x", sections[0].gated[0].unresolved)
		assert.Empty(t, sections[1].absentRows[0].unresolved, "absentRows は変えない")
	})
}
