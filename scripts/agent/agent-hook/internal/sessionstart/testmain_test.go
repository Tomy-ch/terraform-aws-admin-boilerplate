package sessionstart

import (
	"os"
	"testing"

	"scripts/lib/testenv"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.RunGitIsolated(m))
}
