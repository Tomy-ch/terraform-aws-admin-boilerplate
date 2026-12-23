// Package main は、Terraform の構成の知識グラフ（make graphify の出力）を公開ブランチごとに共有する道具。
//
//	graphify-share publish -graph <graph.json> -out <dir> -in <graphify.in>
//	    公開の workflow の中で、知識グラフと生成元のメタデータを artifact の置き場へ書く。公開ブランチ以外の ref では落とす
//	graphify-share fetch [-branch <公開ブランチ>]
//	    作業ツリーのベースに当たる公開ブランチの、最後に成功した公開の実行の共有グラフを tmp/graphify/shared/ へ取得する
//
// 公開ブランチは、分岐のパターンの宣言（`.github/settings/branches.json`、ADR-0603 決定1）の release_base の
// デプロイブランチと、版の形の線である。公開の workflow の起動条件（branch-set: release-base-lines）と同じ宣言から読み、
// 起動条件のグロブには当たるが版の形でない線の ref では publish が落ちる。
//
// fetch は git と gh を利用者の端末の認証のまま使うので、ホストで実行する。
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/workdir"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// sharedDir は、取得した共有グラフの置き場（リポジトリ直下から）。artifact ごとの下位のディレクトリに置く。
const sharedDir = "tmp/graphify/shared"

var (
	errUsage      = xerrors.New("❌ usage: graphify-share publish -graph <graph.json> -out <dir> -in <graphify.in> | graphify-share fetch [-branch <公開ブランチ>]")
	errNotBranch  = xerrors.New("❌ 公開の workflow がブランチ以外の ref で起動されました")
	errMissingEnv = xerrors.New("❌ 公開の workflow の環境変数がありません")
	errNoRun      = xerrors.New("❌ 取得できる共有グラフがありません。公開の workflow をそのブランチで実行してください")
	errMismatch   = xerrors.New("❌ 共有グラフのメタデータが公開の実行と食い違います")
)

func main() {
	log.SetFlags(0)

	gh := github{git: gitOutput, gh: ghOutput}
	if err := run(context.Background(), os.Args[1:], os.Getwd, os.Getenv, gh, time.Now, os.Stdout); err != nil {
		log.Fatalf("%v", err)
	}
}

// run は、サブコマンドを振り分けます。wd はリポジトリ直下を返す。
func run(ctx context.Context, args []string, wd func() (string, error), getenv func(string) string, gh github, now func() time.Time, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}

	root, err := wd()
	if err != nil {
		return xerrors.Wrap(err, "作業ディレクトリの取得")
	}

	decl, err := branchdecl.Read(filepath.Join(root, branchdecl.File))
	if err != nil {
		return err
	}

	switch args[0] {
	case "publish":
		return publish(args[1:], decl, getenv, now)
	case "fetch":
		fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
		branch := fs.String("branch", "", "取得元の公開ブランチ（空なら作業ツリーから判定する）")

		if err := fs.Parse(args[1:]); err != nil {
			return xerrors.Wrap(err, "failed to parse flags")
		}

		if fs.NArg() > 0 {
			return xerrors.Wrapf(errUsage, "fetch の余分な引数: %v", fs.Args())
		}

		return fetch(ctx, root, decl, *branch, gh, out)
	default:
		return xerrors.Wrapf(errUsage, "知らないサブコマンド %q", args[0])
	}
}

// publish は、公開の workflow の中で知識グラフとメタデータを out へ書きます。ref が公開ブランチでなければ書かずに落とす。
func publish(args []string, decl branchdecl.Branches, getenv func(string) string, now func() time.Time) error {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	graphPath := fs.String("graph", "", "make graphify が書いた graph.json")
	outDir := fs.String("out", "", "artifact に上げるファイルの置き場")
	inPath := fs.String("in", "", "PyPI の道具の宣言（graphify の版を読む）")

	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(err, "failed to parse flags")
	}

	if fs.NArg() > 0 || *graphPath == "" || *outDir == "" || *inPath == "" {
		return errUsage
	}

	ref := getenv("GITHUB_REF")
	m := metadata{
		SourceCommit: getenv("GITHUB_SHA"),
		RunID:        getenv("GITHUB_RUN_ID"),
		RunAttempt:   getenv("GITHUB_RUN_ATTEMPT"),
		GeneratedAt:  now().UTC().Format(time.RFC3339),
	}
	if ref == "" || m.SourceCommit == "" || m.RunID == "" || m.RunAttempt == "" {
		return xerrors.Wrap(errMissingEnv, "GITHUB_REF・GITHUB_SHA・GITHUB_RUN_ID・GITHUB_RUN_ATTEMPT")
	}

	// 手動の起動はタグでもできる。公開ブランチと同じ名前のタグの木を、そのブランチの共有グラフとして上げない。
	name, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok {
		return xerrors.Wrapf(errNotBranch, "%q", ref)
	}

	m.Branch = name

	if !publishes(decl, m.Branch) {
		return xerrors.Wrapf(errNotPublishing, "ref %q", m.Branch)
	}

	pin, err := graphifyPin(*inPath)
	if err != nil {
		return err
	}

	m.Graphify = pin

	graph, err := os.ReadFile(*graphPath)
	if err != nil {
		return xerrors.Wrap(err, "知識グラフ")
	}

	return writeShared(*outDir, graph, m)
}

// fetch は、作業ツリーのベースに当たる公開ブランチの共有グラフを取得し、取得元と置き場と問い方を out へ書きます。
func fetch(ctx context.Context, root string, decl branchdecl.Branches, explicit string, gh github, out io.Writer) error {
	repo, err := gh.originRepo(ctx)
	if err != nil {
		return err
	}

	gh.repo = repo

	branch, err := resolve(decl, explicit, sources{
		current:  func() (string, error) { return gh.currentBranch(ctx) },
		prBases:  func(head string) ([]string, error) { return gh.prBases(ctx, head) },
		upstream: func(b string) (string, error) { return gh.upstream(ctx, b) },
	})
	if err != nil {
		return err
	}

	r, ok, err := gh.latestRun(ctx, branch)
	if err != nil {
		return err
	}

	if !ok {
		return xerrors.Wrapf(errNoRun, "%s に成功した実行がありません", branch)
	}

	id, ok, err := gh.artifactID(ctx, r.ID)
	if err != nil {
		return err
	}

	if !ok {
		return xerrors.Wrapf(errNoRun, "%s の実行 %d の artifact が無いか失効しています", branch, r.ID)
	}

	parent := filepath.Join(root, sharedDir)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return xerrors.Wrap(err, parent)
	}

	staging, cleanup, err := workdir.Temp(parent, ".download-")
	if err != nil {
		return xerrors.Wrap(err, "取得の一時ディレクトリ")
	}
	defer cleanup()

	if err := gh.download(ctx, r.ID, staging); err != nil {
		return err
	}

	if err := onlySharedFiles(staging, false); err != nil {
		return err
	}

	m, err := readShared(staging)
	if err != nil {
		return err
	}

	if m.Branch != branch || m.SourceCommit != r.HeadSHA {
		return xerrors.Wrapf(errMismatch, "メタデータ %q@%q、実行 %s@%s", m.Branch, m.SourceCommit, branch, r.HeadSHA)
	}

	target := filepath.Join(parent, strconv.FormatInt(id, 10))
	if err := place(staging, target); err != nil {
		return err
	}

	rel := filepath.Join(sharedDir, strconv.FormatInt(id, 10), graphFile)
	_, err = fmt.Fprintf(out, "取得元: %s のブランチ %s\n生成元の commit: %s\n実行: %d（生成 %q、%q）\n保存先: %s\n問い合わせ: make graphify-query GRAPH=%s Q='問い'\n",
		repo, branch, m.SourceCommit, r.ID, m.GeneratedAt, m.Graphify, rel, rel)

	return err
}
