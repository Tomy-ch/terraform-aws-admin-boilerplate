package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
}

// soundTree は、印の付いたホストの入口と、コンテナの入口と、hook から呼ぶ入口を持つ木です。
func soundTree() map[string]string {
	return map[string]string{
		"Makefile":             "include .makefiles/runner.mk\ninclude .makefiles/a.mk\n",
		".makefiles/runner.mk": "RUN_SCRIPT_HOST = sh -c 'go -C scripts build -o x ./$(1)'\n",
		".makefiles/a.mk": "# 説明の文。\n# host(g/dk): docker — docker を起動する\n.PHONY: scan ## 走査\nscan:\n\t@$(call RUN_SCRIPT_HOST,g/dk,run)\n\n" +
			".PHONY: local ## コンテナ\nlocal:\n\t@$(call RUN_SCRIPT,g/dk,run)\n\n" +
			"# host(g/mk): agent-hook — hook から毎回起動する\nmark:\n\t@$(call RUN_SCRIPT_HOST,g/mk,mark)\n",
		".lefthook.yaml": "post-commit:\n  commands:\n    m:\n      run: make -s mark NAME=x\n",
	}
}

// fakeDeps は、道具ごとに Go のソースを1つだけ持つ package を t.TempDir に置いて返す depsFunc です。
func fakeDeps(t *testing.T, srcs map[string]string) depsFunc {
	t.Helper()
	return func(tool string) ([]pkgFiles, error) {
		src, ok := srcs[tool]
		if !ok {
			return nil, errDeps
		}
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.go"), []byte(src), 0o600))
		return []pkgFiles{{Dir: dir, Files: []string{"a.go"}}}, nil
	}
}

const dockerSrc = "package main\nimport \"os/exec\"\nfunc f() { _ = exec.Command(\"docker\", \"run\") }\n"

const plainSrc = "package main\nfunc f() {}\n"
