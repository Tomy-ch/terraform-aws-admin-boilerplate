// Package cooldown は、供給網の窓の日数を持ちます。
//
// **窓を読む実装は複数ある**（scripts/toolchain/tool-cooldown と scripts/toolchain/go-cooldown の gate、
// scripts/toolchain/versions が docker/tools/node/pnpm-workspace.yaml へ書く pnpm の minimumReleaseAge、
// scripts/toolchain/pin-images と scripts/toolchain/pin-actions の resolve、scripts/repo/repo-settings が Dependabot の cooldown と比べる下限）。
// 同じ日数を各々が定数で持つと、片方だけを変えたときに窓が黙って割れる。
package cooldown

const (
	// ReleaseWindowDays は、GitHub Release から取る道具の窓（日）。
	ReleaseWindowDays = 14
	// RegistryWindowDays は、パッケージレジストリから取る道具の窓（日）。
	RegistryWindowDays = 7
	// PinWindowDays は、Docker image の digest と GitHub Actions の SHA の固定を解決し直すときの窓（日）。
	PinWindowDays = 14
)
