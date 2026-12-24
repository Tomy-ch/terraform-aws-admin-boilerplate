package main

import (
	"context"
	"os"
	"testing"

	"terraform-aws-boilerplate/scripts/agent-hook/internal/hookpayload"
	"terraform-aws-boilerplate/scripts/lib/testenv"
)

// TestMain は、実行ファイルを通した検査（Test_main）のときは、テストの binary を agent-hook として走らせる。その子は
// buildID を、渡された木の今の source の hash（AGENT_HOOK_TEST_BUILD_ID が在ればその値）にする。AGENT_HOOK_TEST_PANIC が
// 在れば、command-guard を panic する下位コマンドに替える（panic の終了値と出力を実行ファイルで見るため）。
func TestMain(m *testing.M) {
	if os.Getenv("AGENT_HOOK_TEST_EXEC") == "1" {
		buildID = os.Getenv("AGENT_HOOK_TEST_BUILD_ID")
		if buildID == "" {
			h, err := sourceHash(context.Background(), os.Getenv("CLAUDE_PROJECT_DIR"))
			if err != nil {
				os.Exit(3)
			}
			buildID = h
		}
		// 実行ファイルを通した検査では、作り直しと fetch を切り離して起動しても何もしない（テストの木で make や network を走らせない）。
		noop := handler{run: func(context.Context, []string, hookpayload.Payload, env) int { return exitOK }}
		handlers["rebuild"], handlers["fetch-release"] = noop, noop
		if os.Getenv("AGENT_HOOK_TEST_PANIC") == "1" {
			handlers["command-guard"] = handler{payload: true, run: func(context.Context, []string, hookpayload.Payload, env) int {
				panic("MARKER-7f3a-not-a-secret")
			}}
		}
		main()
	}
	os.Exit(testenv.RunGitIsolated(m))
}
