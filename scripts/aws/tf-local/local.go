package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"scripts/lib/awsenv"
	"scripts/lib/cientry"
	"scripts/lib/tfoutput"
	"scripts/lib/toolrun"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

// 人の手元の入口（local.mk）の段。1回の起動は1つの目的を持ち、その目的の道具だけを起動する（ADR-0702 決定24）。
// 段ごとの目的は localPrepare・localInit・localPlan の doc が、起動の引数と値の渡し方は command の doc が持つ。

const (
	stepCallerIdentity = "sts-caller-identity"
	stepListAliases    = "kms-list-aliases"
	stepBucketEncrypt  = "s3api-get-bucket-encryption"
	stepLocalInit      = "terraform-init"
	stepLocalPlan      = "terraform-plan"
)

// 道具の起動の引数の部品。aws の可変の値は作業ディレクトリの inputFile で渡す（command）。
const (
	inputFile       = "input.json"
	awsInputFileURL = "file://" + inputFile
	awsCLIInputJSON = "--cli-input-json"
	awsOutput       = "--output"
	tfNoInput       = "-input=false"
	tfNoColor       = "-no-color"
	// gitNoHooks は、git の hook を走らせない `-c` の値です。
	gitNoHooks = "core.hooksPath=/dev/null"
	// projectFlag と regionFlag は、bootstrap-check の project と region の option の、値の前に置く部分です。
	projectFlag = "-project="
	regionFlag  = "-region="
)

// workDirDetail は、作業ディレクトリを用意できないときの誤りの詳細です。
const workDirDetail = "作業ディレクトリ"

var (
	errLocalState = xerrors.New("❌ init の値の state を読めません")
	errLocalAWS   = xerrors.New("❌ aws の呼び出しが失敗しました")
	errLocalInit  = xerrors.New("❌ terraform init が失敗しました")
	errLocalPlan  = xerrors.New("❌ terraform plan が失敗しました")
	errLocalLog   = xerrors.New("❌ plan の log を書けません")
	// errStepTool は、段が、渡された道具のものでないことです。
	errStepTool = xerrors.New("❌ 道具の段ではありません")
)

type toolFunc = toolrun.Func

// command は toolFunc の実物です。aws の可変の値は、作業ディレクトリに置いた input.json（--cli-input-json）と
// AWS_REGION で、terraform の可変の値は TF_CLI_ARGS_<サブコマンド> で渡します。
func command(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
	var cmd *exec.Cmd
	switch step {
	case stepCIPermissions, stepCIAppliedPermissions, stepCILiveDrift, stepCILivePermissions, stepCILiveLegacy:
		// bootstrap-check の置き場はリポジトリ直下を知る commandAt が決める。
		cmd = errorCommand(ctx, xerrors.New("bootstrap-check の置き場を決められません（commandAt を使ってください）"))
	case stepCIConftest:
		cmd = exec.CommandContext(ctx, "conftest", "test", "--combine", "--all-namespaces", "--no-color", "-o", "json",
			"--policy", "rego", "--data", "decl.json", "--data", "layer.json", policyInputDir)
	case stepLiveGoBuild:
		// 版の木の scripts で起動し、作業ディレクトリ（木の親）の bootstrap-check へ書く（ciRunLive）。
		switch {
		case slices.Equal(operands, []string{liveCheckDir}):
			cmd = exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", "../../bootstrap-check", "./"+liveCheckDir)
		case slices.Equal(operands, []string{liveCheckDirFlat}):
			cmd = exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", "../../bootstrap-check", "./"+liveCheckDirFlat)
		default:
			cmd = errorCommand(ctx, xerrors.Newf("%s の operand が置き場の候補でない: %q", step, operands))
		}
	case stepGitFetch, stepGitArchive, stepGitRevParse, stepRetryHead, stepRetryRemote,
		stepGitCatFile:
		cmd = gitCommand(ctx, step)
	case stepCallerIdentity, stepListAliases, stepBucketEncrypt, stepAssumeRole, stepCIPutObject,
		stepS3List, stepS3GetObject, stepSSOLogin, stepS3Delete, stepCICloseVPC,
		stepBPADescribe, stepPermissionSet, stepPermissionSetTag, stepKMSDescribeKey:
		cmd = awsCommand(ctx, step, operands)
	default:
		cmd = terraformCommand(ctx, step)
	}
	cmd.Dir = dir
	cmd.Env = env

	return cmd
}

// gitCommand は、git を起動する段のコマンドです。ほかの段は起動できないコマンドを返します。
func gitCommand(ctx context.Context, step string) *exec.Cmd {
	switch step {
	case stepGitFetch:
		// refspec は stdin の1行（refs/heads/<デプロイブランチ>）。hook を走らせない。
		return exec.CommandContext(ctx, "git", "-c", gitNoHooks, "fetch", "--depth=1", "--no-tags", "--no-recurse-submodules", "--quiet", "--stdin", "origin")
	case stepGitArchive:
		return exec.CommandContext(ctx, "git", "-c", gitNoHooks, "archive", "--format=tar", "FETCH_HEAD")
	case stepGitRevParse:
		return exec.CommandContext(ctx, "git", "-c", gitNoHooks, "rev-parse", "--verify", "--end-of-options", "FETCH_HEAD^{commit}")
	case stepRetryHead:
		return exec.CommandContext(ctx, "git", "-c", gitNoHooks, "rev-parse", "--verify", "--end-of-options", "HEAD^{commit}")
	case stepRetryRemote:
		// checkout が残した origin（資格情報を持たない）の、ブランチの先頭の一覧。
		return exec.CommandContext(ctx, "git", "-c", gitNoHooks, "ls-remote", "--heads", "origin")
	case stepGitCatFile:
		// object の名前は stdin の1行（<commit>:<path>）。
		return exec.CommandContext(ctx, "git", "-c", gitNoHooks, "cat-file", "--batch")
	default:
		return errorCommand(ctx, xerrors.Wrapf(errStepTool, "git: %s", step))
	}
}

// awsCommand は、aws を起動する段のコマンドです。ほかの段は起動できないコマンドを返します。
func awsCommand(ctx context.Context, step string, operands []string) *exec.Cmd {
	switch step {
	case stepCallerIdentity:
		return exec.CommandContext(ctx, "aws", "sts", "get-caller-identity", "--query", "[Account,Arn]", awsOutput, "text")
	case stepListAliases:
		return exec.CommandContext(ctx, "aws", "kms", "list-aliases", awsOutput, "json")
	case stepBucketEncrypt:
		return exec.CommandContext(ctx, "aws", "s3api", "get-bucket-encryption", awsCLIInputJSON, awsInputFileURL, awsOutput, "json")
	case stepAssumeRole:
		return exec.CommandContext(ctx, "aws", "sts", "assume-role-with-web-identity", awsCLIInputJSON, awsInputFileURL, awsOutput, "json")
	case stepCIPutObject:
		return exec.CommandContext(ctx, "aws", "s3api", "put-object", awsCLIInputJSON, awsInputFileURL, "--body", "body.txt", awsOutput, "json")
	case stepS3List:
		return exec.CommandContext(ctx, "aws", "s3api", "list-objects-v2", awsCLIInputJSON, awsInputFileURL, "--no-paginate", awsOutput, "json")
	case stepS3GetObject:
		return getObjectCommand(ctx, operands)
	case stepSSOLogin:
		return ssoLoginCommand(ctx, operands)
	case stepS3Delete:
		return exec.CommandContext(ctx, "aws", "s3api", "delete-object", awsCLIInputJSON, awsInputFileURL, awsOutput, "json")
	// VPC BPA を取り込み直す段（cireimport.go）。region は AWS_REGION で渡す。
	case stepCICloseVPC:
		return exec.CommandContext(ctx, "aws", "ec2", "describe-vpcs", "--filters", "Name=is-default,Values=true", "--query", "length(Vpcs)", awsOutput, "text")
	case stepBPADescribe:
		return exec.CommandContext(ctx, "aws", "ec2", "describe-vpc-block-public-access-options", awsOutput, "json")
	case stepPermissionSet:
		return exec.CommandContext(ctx, "aws", "sso-admin", "describe-permission-set", awsCLIInputJSON, awsInputFileURL, awsOutput, "json")
	case stepPermissionSetTag:
		return exec.CommandContext(ctx, "aws", "sso-admin", "list-tags-for-resource", awsCLIInputJSON, awsInputFileURL, awsOutput, "json")
	case stepKMSDescribeKey:
		return exec.CommandContext(ctx, "aws", "kms", "describe-key", awsCLIInputJSON, awsInputFileURL, awsOutput, "json")
	default:
		return errorCommand(ctx, xerrors.Wrapf(errStepTool, "aws: %s", step))
	}
}

// terraformCommand は、terraform を起動する段のコマンドです。名指しの無い段は、手元の plan（lock なし）になります。
func terraformCommand(ctx context.Context, step string) *exec.Cmd {
	switch step {
	case stepCIInit:
		return exec.CommandContext(ctx, "terraform", "init", tfNoInput, tfNoColor, "-json", "-lockfile=readonly")
	case stepCIPlanNoLock:
		return exec.CommandContext(ctx, "terraform", "plan", "-lock=false", tfNoInput, tfNoColor, "-json", "-detailed-exitcode")
	case stepCIPlanLock:
		return exec.CommandContext(ctx, "terraform", "plan", tfNoInput, tfNoColor, "-json", "-detailed-exitcode")
	case stepCIShow:
		return exec.CommandContext(ctx, "terraform", "show")
	case stepCIStateJSON:
		return exec.CommandContext(ctx, "terraform", "show", "-json", tfNoColor)
	case stepCIShowText:
		return exec.CommandContext(ctx, "terraform", "show")
	case stepCIApply:
		return exec.CommandContext(ctx, "terraform", "apply")
	case stepCIPlanHold:
		return exec.CommandContext(ctx, "terraform", "plan", tfNoInput, tfNoColor, "-parallelism=1")
	case stepLocalInit:
		return exec.CommandContext(ctx, "terraform", "init", tfNoInput, "-lockfile=readonly")
	// VPC BPA を取り込み直す段（cireimport.go）。address と import の ID は TF_CLI_ARGS_state_rm と TF_CLI_ARGS_import で
	// 渡す（bpaCLIArgs）。
	case stepBPAStateList:
		return exec.CommandContext(ctx, "terraform", "state", "list")
	case stepBPAStateRm:
		return exec.CommandContext(ctx, "terraform", "state", "rm")
	case stepBPAImport:
		// terraform は TF_CLI_ARGS_import をサブコマンドの直後へ差し込むので、option も値の側に置く。
		return exec.CommandContext(ctx, "terraform", "import")
	case stepBPAShow:
		return exec.CommandContext(ctx, "terraform", "show", "-json", tfNoColor)
	// 管理アカウントの identity root で taint を外す段（identity_recovery.go）。address は TF_CLI_ARGS_untaint で渡す。
	case stepIdentityUntaint:
		return exec.CommandContext(ctx, "terraform", "untaint")
	default:
		return exec.CommandContext(ctx, "terraform", "plan", "-lock=false", tfNoInput, tfNoColor)
	}
}

// commandAt は、root をリポジトリ直下とする toolFunc の実物です。bootstrap-check の段は、置き場を root か作業ディレクトリ
// から段ごとの関数が固定の形で組む。
func commandAt(root string) toolFunc {
	return func(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
		var cmd *exec.Cmd
		switch step {
		case stepCIPermissions:
			cmd = permissionsCommand(ctx, root, operands)
		case stepCIAppliedPermissions:
			cmd = appliedCommand(ctx, root, operands)
		case stepCILiveDrift:
			cmd = liveDriftCommand(ctx, root, operands)
		case stepCILivePermissions, stepCILiveLegacy:
			cmd = liveToolCommand(ctx, dir, step, operands)
		default:
			return command(ctx, dir, env, step, operands...)
		}
		cmd.Dir, cmd.Env = dir, env

		return cmd
	}
}

// getObjectCommand は、lock file を lock.json へ読む get-object です。aws CLI の get-object は、出力の file の引数を
// 持つので --cli-input-json の Bucket と Key を必須の引数として受けず、引数の検査で落ちる。operand は Bucket・Key・
// 読んだ版の ETag・Bucket の所有者のアカウントで、`--<名前>=<値>` の1つの引数にし、option と読ませません。
func getObjectCommand(ctx context.Context, operands []string) *exec.Cmd {
	if len(operands) != 4 {
		cmd := exec.CommandContext(ctx, "aws")
		cmd.Err = xerrors.Newf("get-object の operand は Bucket・Key・ETag・所有者の4つです（%d 個）", len(operands))

		return cmd
	}

	return exec.CommandContext(ctx, "aws", "s3api", "get-object", "--bucket="+operands[0], "--key="+operands[1], "--if-match="+operands[2], "--expected-bucket-owner="+operands[3], awsOutput, "json", "lock.json") //nolint:gosec // G204: 道具は aws、option はリテラルで、値は option の値にだけ置く
}

// permissionsCommand は、bootstrap-check の plan-permissions を起動するコマンドです。bootstrap-check は make が build した
// root の tmp/bin の下のものです。operand は project と region で、option の値として `-<名前>=<値>` の1つの引数にし、
// option と読ませません。組み立てられなければ、起動せずに道具を起動できない（toolrun.ErrTool）とするコマンドを返します。
func permissionsCommand(ctx context.Context, root string, operands []string) *exec.Cmd {
	bin, err := filepath.Abs(filepath.Join(root, bootstrapCheckBin))
	if err == nil && (len(operands) < 2 || len(operands) > 3 || (len(operands) == 3 && operands[2] != permissionsAllowDeferral)) {
		err = xerrors.Newf("bootstrap-check の operand は project と region の2つと、延期を許すときの %s です（%d 個）", permissionsAllowDeferral, len(operands))
	}
	if err != nil {
		return errorCommand(ctx, err)
	}

	args := []string{"plan-permissions", "-plan", "plan.json", "-decl", "decl.json", "-detail", permissionsDetail, projectFlag + operands[0], regionFlag + operands[1]}
	if len(operands) == 3 {
		args = append(args, "-allow-deferral")
	}

	return exec.CommandContext(ctx, bin, args...) //nolint:gosec // G204: 道具は tmp/bin の bootstrap-check、option はリテラルで、project と region は呼び出し側が形を確かめた値を option の値にだけ置く
}

// localEnv は、aws と terraform に渡す環境です。資格情報・引数・対象の state・provider を変える変数を外し
// （envUnset と同じ集合）、bootstrap の profile と、provider の差し替えを封じる設定を足します。
// TF_CLI_CONFIG_FILE=/dev/null は dev_overrides による provider の差し替えを封じる（docs/setup/bootstrap.md 2-0b）。
func localEnv(environ []string, profile string, extra ...string) []string {
	env := make([]string, 0, len(environ)+4+len(extra))
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if !awsenv.Unset(name) {
			env = append(env, kv)
		}
	}
	env = append(env, "AWS_PROFILE="+profile, "TF_CLI_CONFIG_FILE=/dev/null", "AWS_EC2_METADATA_DISABLED=true", "CHECKPOINT_DISABLE=1")

	return append(env, extra...)
}

// localState は、local-prepare が書き、local-init が読む値です。アカウント ID を含むので、所有者だけが読める
// 権限で書きます。
type localState struct {
	Dir      string   `json:"dir"`
	Region   string   `json:"region"`
	InitArgs []string `json:"init_args"`
}

// localRoot は、env と root（identity か workload）から root のディレクトリを返します（ADR-0604 決定5）。
func localRoot(base, env, root string) (string, error) {
	if !cientry.ValidEnv(env) {
		return "", errToken
	}
	switch r := cientry.Root(root); r {
	case cientry.RootIdentity, cientry.RootWorkload:
		return filepath.Join(base, filepath.FromSlash(r.Dir(env))), nil
	default:
		return "", xerrors.Wrap(errUsage, "root は identity か workload です")
	}
}

// runTool は、道具を起動して stdout を返します。stderr は人の端末へ出します。
func runTool(tool toolFunc, dir string, env []string, step string, stderr io.Writer, operands ...string) ([]byte, error) {
	var out bytes.Buffer
	cmd := tool(context.Background(), dir, env, step, operands...)
	cmd.Stdout, cmd.Stderr = &out, stderr
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return nil, xerrors.Wrap(err, step)
	}
	if code != 0 {
		return nil, xerrors.Wrapf(errLocalAWS, "%s: exit status %d", step, code)
	}

	return out.Bytes(), nil
}

// localPrepare は、aws を起動して init に渡す値（Bucket 名と state の鍵）を算出し、out へ書きます。値を決められなければ何も書きません。
func localPrepare(args []string, d deps, stderr io.Writer) (string, error) {
	fs := flag.NewFlagSet("local-prepare", flag.ContinueOnError)
	fs.SetOutput(stderr)
	project := fs.String("project", "", "")
	profile := fs.String("profile", "", "")
	env := fs.String("env", "", "")
	root := fs.String("root", "", "")
	base := fs.String("base", "", "")
	missing := fs.String("missing", missingFail, "")
	out := fs.String("out", "", "")
	if err := fs.Parse(args); err != nil {
		return "", xerrors.Wrap(errUsage, err.Error())
	}
	if *project == "" || *profile == "" || *base == "" || *out == "" || fs.NArg() > 0 {
		return "", errUsage
	}
	dir, err := localRoot(*base, *env, *root)
	if err != nil {
		return "", err
	}
	region, err := rootRegion(dir, d.readFile)
	if err != nil {
		return "", err
	}
	work, cleanup, err := workdir.Temp("", "tf-local-prepare-")
	if err != nil {
		return "", xerrors.Wrap(err, workDirDetail)
	}
	defer cleanup()
	awsEnv := localEnv(d.environ, *profile, "AWS_REGION="+region)

	identityOut, err := runTool(d.tool, work, awsEnv, stepCallerIdentity, stderr)
	if err != nil {
		return "", err
	}
	identity := strings.TrimSpace(string(identityOut))
	account, err := accountOf(identity)
	if err != nil {
		return "", err
	}
	bucket, err := bucketName(*project, *env, tfoutput.BucketState, account, region)
	if err != nil {
		return "", err
	}
	aliases, err := runTool(d.tool, work, awsEnv, stepListAliases, stderr)
	if err != nil {
		return "", err
	}
	input, err := json.Marshal(map[string]string{"Bucket": bucket, "ExpectedBucketOwner": account})
	if err != nil {
		return "", xerrors.Wrap(err, inputFile)
	}
	if err := os.WriteFile(filepath.Join(work, inputFile), input, 0o600); err != nil {
		return "", xerrors.Wrap(err, inputFile)
	}
	encryption, err := runTool(d.tool, work, awsEnv, stepBucketEncrypt, stderr)
	if err != nil {
		return "", err
	}
	kms, err := stateKey(*project, *env, region, account, aliases, encryption, *missing)
	if err != nil {
		return "", err
	}
	initArgs := []string{"-backend-config=bucket=" + bucket}
	if kms == "" {
		log.Print("⚠️ state の鍵が無いので、init に鍵を渡さず SSE-S3 で書きます（-missing sse-s3）")
	} else {
		initArgs = append(initArgs, kms)
	}
	raw, err := json.Marshal(localState{Dir: dir, Region: region, InitArgs: initArgs})
	if err != nil {
		return "", xerrors.Wrap(err, "state")
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o700); err != nil {
		return "", xerrors.Wrapf(err, "%s の作成", filepath.Dir(*out))
	}
	if err := os.WriteFile(filepath.Clean(*out), raw, 0o600); err != nil {
		return "", xerrors.Wrapf(err, "%s の書き込み", *out)
	}

	return "✅ init の値を " + *out + " に書きました", nil
}

// localInit は、local-prepare の値で terraform init を起動します。init の引数は TF_CLI_ARGS_init で渡します
// （外す変数に TF_CLI_ARGS を含めているので、渡すのはここで組んだ値だけです）。
func localInit(args []string, d deps, stdout, stderr io.Writer) (string, error) {
	fs := flag.NewFlagSet("local-init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profile := fs.String("profile", "", "")
	statePath := fs.String("state", "", "")
	if err := fs.Parse(args); err != nil {
		return "", xerrors.Wrap(errUsage, err.Error())
	}
	if *profile == "" || *statePath == "" || fs.NArg() > 0 {
		return "", errUsage
	}
	raw, err := d.readFile(*statePath)
	if err != nil {
		return "", xerrors.Wrap(errLocalState, err.Error())
	}
	var s localState
	if err := json.Unmarshal(raw, &s); err != nil || s.Dir == "" || len(s.InitArgs) == 0 {
		return "", xerrors.Wrap(errLocalState, *statePath)
	}
	cmd := d.tool(context.Background(), s.Dir, localEnv(d.environ, *profile, "TF_CLI_ARGS_init="+strings.Join(s.InitArgs, " ")), stepLocalInit)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return "", xerrors.Wrap(err, "init")
	}
	if code != 0 {
		return "", xerrors.Wrapf(errLocalInit, "exit status %d", code)
	}

	return "✅ " + s.Dir + " を init しました", nil
}

// localPlan は、lock を取らずに plan を起動し（ADR-0604 決定8）、header と出力を log に書き、端末にも出します。
// log はアカウント ID を含むので、所有者だけが読める権限で毎回作り直します。
func localPlan(args []string, d deps, stdout, stderr io.Writer) (string, error) {
	fs := flag.NewFlagSet("local-plan", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profile := fs.String("profile", "", "")
	env := fs.String("env", "", "")
	root := fs.String("root", "", "")
	base := fs.String("base", "", "")
	headerPath := fs.String("header", "", "")
	logPath := fs.String("log", "", "")
	if err := fs.Parse(args); err != nil {
		return "", xerrors.Wrap(errUsage, err.Error())
	}
	if *profile == "" || *base == "" || *headerPath == "" || *logPath == "" || fs.NArg() > 0 {
		return "", errUsage
	}
	dir, err := localRoot(*base, *env, *root)
	if err != nil {
		return "", err
	}
	header, err := d.readFile(*headerPath)
	if err != nil {
		return "", xerrors.Wrap(errLocalLog, err.Error())
	}
	if err := os.MkdirAll(filepath.Dir(*logPath), 0o700); err != nil {
		return "", xerrors.Wrap(errLocalLog, err.Error())
	}
	if err := os.Remove(*logPath); err != nil && !os.IsNotExist(err) {
		return "", xerrors.Wrap(errLocalLog, err.Error())
	}
	f, err := os.OpenFile(filepath.Clean(*logPath), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", xerrors.Wrap(errLocalLog, err.Error())
	}
	defer func() { _ = f.Close() }()
	w := io.MultiWriter(stdout, f)
	if _, err := fmt.Fprintf(w, "%s\n", strings.TrimSpace(string(header))); err != nil {
		return "", xerrors.Wrap(errLocalLog, err.Error())
	}
	cmd := d.tool(context.Background(), dir, localEnv(d.environ, *profile), stepLocalPlan)
	cmd.Stdout, cmd.Stderr = w, w
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return "", xerrors.Wrap(err, "plan")
	}
	if code != 0 {
		return "", xerrors.Wrapf(errLocalPlan, "exit status %d", code)
	}

	return "✅ plan の出力を " + *logPath + " に残しました", nil
}
