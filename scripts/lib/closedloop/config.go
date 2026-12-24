package closedloop

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ConfigFile は、リポジトリ直下から見た設定の置き場（決定9）。
const ConfigFile = ".agents/closed-loop/config.json"

// BaseLabel は、Feedback Issue が必ず持つ label（決定16）。
const BaseLabel = "feedback"

// Signals は、分類の規則が名指せる件数の閉じた一覧。
var Signals = []string{"toolFailures", "interrupts"}

var (
	// ErrConfig は、設定が読めないか、形が誤っていることを表します。
	ErrConfig = xerrors.New("closed-loop の設定が誤っています")

	categoryLabel = regexp.MustCompile(`^feedback/[a-z][a-z-]{0,40}$`)
)

// Config は、段の名前の一覧と分類の規則です。
type Config struct {
	Marks []string `json:"marks"`
	Rules []Rule   `json:"rules"`
}

// Rule は、件数 Signal が Min 以上の窓に Label を付ける規則です。
type Rule struct {
	Signal string `json:"signal"`
	Min    int    `json:"min"`
	Label  string `json:"label"`
}

// LoadConfig は、リポジトリ直下 repo の設定を読み、形を確かめます。知らない欄・空の一覧・重複は誤りです。
func LoadConfig(repo string) (Config, error) {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(repo, ConfigFile)))
	if err != nil {
		return Config{}, xerrors.Wrapf(ErrConfig, "%s: %v", ConfigFile, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c Config
	if err := dec.Decode(&c); err != nil {
		return Config{}, xerrors.Wrapf(ErrConfig, "%s: %v", ConfigFile, err)
	}
	if err := c.validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c Config) validate() error {
	if len(c.Marks) == 0 || len(c.Rules) == 0 {
		return xerrors.Wrap(ErrConfig, "marks と rules は空にできません")
	}
	for i, m := range c.Marks {
		if !markName.MatchString(m) || slices.Contains(c.Marks[:i], m) {
			return xerrors.Wrapf(ErrConfig, "段の名前 %q", m)
		}
	}
	for _, r := range c.Rules {
		if !slices.Contains(Signals, r.Signal) || r.Min < 1 || !categoryLabel.MatchString(r.Label) {
			return xerrors.Wrapf(ErrConfig, "規則 signal=%q min=%d label=%q", r.Signal, r.Min, r.Label)
		}
	}
	return nil
}
