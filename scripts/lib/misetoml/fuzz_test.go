package misetoml

import "testing"

// FuzzParse は、Parse・ParseLock・MinVersion・DisableTools・LockfilePlatforms が panic せずに返ることと、Parse と
// ParseLock がエラーを返さないとき、同じ道具を2度返さないことを見る（2度目はエラーにする約束である）。
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"",
		"[tools]\ngo = \"1.27.5\"\n",
		"min_version = \"2026.1.0\"\n[settings]\ndisable_tools = [\"node\"]\n[tools]\nterraform = { version = \"1.17.2\" }\n",
		"lockfile_version = 3\n\n[[tools.go]]\nversion = \"1.27.5\"\nbackend = \"core:go\"\n\n[[tools.uv]]\nversion = \"0.9.0\"\nbackend = \"aqua:astral-sh/uv\"\n",
		"[tools]\ngo = [\"1\", \"2\"]\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, content string) {
		b := []byte(content)
		if entries, err := Parse(b); err == nil {
			seen := map[string]bool{}
			for _, e := range entries {
				if seen[e.Key] {
					t.Fatalf("Parse が道具 %q を2度返しました", e.Key)
				}
				seen[e.Key] = true
			}
		}
		if entries, err := ParseLock(b); err == nil {
			seen := map[string]bool{}
			for _, e := range entries {
				if seen[e.Key] {
					t.Fatalf("ParseLock が道具 %q を2度返しました", e.Key)
				}
				seen[e.Key] = true
			}
		}
		_, _, _ = MinVersion(b)
		_, _, _ = DisableTools(b)
		_, _, _ = LockfilePlatforms(b)
	})
}
