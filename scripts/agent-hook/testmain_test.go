package main

import (
	"context"
	"os"
	"testing"

	"terraform-aws-boilerplate/scripts/lib/testenv"
)

// TestMain は、実行ファイルを通した検査（Test_main）のときは、テストの binary を agent-hook として走らせる。その子は
// buildID を、渡された木の今の source の hash（AGENT_HOOK_TEST_BUILD_ID が在ればその値）にする。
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
		main()
	}
	os.Exit(testenv.RunGitIsolated(m))
}
