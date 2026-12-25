// Package main は、Terraform の構成の知識グラフ（make graphify-update の出力）を公開ブランチごとに共有する道具。
//
//	graphify-share publish -graph <graph.json> -out <dir> -in <graphify.in>
//	    公開の workflow の中で、知識グラフと生成元の情報を artifact の置き場へ書く。公開ブランチ以外の ref では落とす
//	graphify-share fetch [-branch <公開ブランチ>]
//	    作業ツリーのベースに当たる公開ブランチの、共有グラフの artifact が残る最も新しい公開の実行から tmp/graphify/shared/ へ取得し、
//	    手元の HEAD との関係を出す
//	graphify-share source-branch [-branch <公開ブランチ>]
//	    fetch が取得元にする公開ブランチの名前だけを出す
//
// 公開ブランチは、分岐のパターンの宣言（`.github/settings/branches.json`、ADR-0603 決定1）の release_base の
// デプロイブランチと、版の形の線である。公開の workflow の起動条件（branch-set: release-base-lines）と同じ宣言から読み、
// 起動条件のグロブには当たるが版の形でない線の ref では publish が落ちる。
//
// fetch と source-branch は git と gh を利用者の端末の認証のまま使うので、ホストで実行する。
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

	"scripts/lib/branchdecl"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

// sharedDir は、取得した共有グラフの置き場（リポジトリ直下から）。artifact ごとの下位のディレクトリに置く。
const sharedDir = "tmp/graphify/shared"

var (
	errUsage      = xerrors.New("❌ usage: graphify-share publish -graph <graph.json> -out <dir> -in <graphify.in> | graphify-share fetch [-branch <公開ブランチ>] | graphify-share source-branch [-branch <公開ブランチ>]")
	errNotBranch  = xerrors.New("❌ 公開の workflow がブランチ以外の ref で起動されました")
	errMissingEnv = xerrors.New("❌ 公開の workflow の環境変数がありません")
	errNoRun      = xerrors.New("❌ 取得できる共有グラフがありません。公開の workflow をそのブランチで実行してください")
	errMismatch   = xerrors.New("❌ 共有グラフの生成元の情報が食い違います")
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
		fs, branch := branchFlags("fetch")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}

		return fetch(ctx, root, decl, *branch, gh, out)
	case "source-branch":
		fs, branch := branchFlags("source-branch")
		if err := parseFlags(fs, args[1:]); err != nil {
			return err
		}

		return printSourceBranch(ctx, decl, *branch, gh, out)
	default:
		return xerrors.Wrapf(errUsage, "知らないサブコマンド %q", args[0])
	}
}

// branchFlags は、取得元の公開ブランチを受け取るサブコマンド name のフラグと、その値の置き場を返します。
func branchFlags(name string) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)

	return fs, fs.String("branch", "", "取得元の公開ブランチ（空なら作業ツリーから判定する）")
}

// parseFlags は、args を fs で読みます。位置引数は拒む。
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(err, "failed to parse flags")
	}

	if fs.NArg() > 0 {
		return xerrors.Wrapf(errUsage, "%s の余分な引数: %v", fs.Name(), fs.Args())
	}

	return nil
}

// publish は、公開の workflow の中で知識グラフと生成元の情報を out へ書きます。ref が公開ブランチでなければ書かずに落とす。
func publish(args []string, decl branchdecl.Branches, getenv func(string) string, now func() time.Time) error {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	graphPath := fs.String("graph", "", "make graphify-update が書いた graph.json")
	outDir := fs.String("out", "", "artifact に上げるファイルの置き場")
	inPath := fs.String("in", "", "PyPI の道具の宣言（graphify の版を読む）")

	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(err, "failed to parse flags")
	}

	if fs.NArg() > 0 || *graphPath == "" || *outDir == "" || *inPath == "" {
		return errUsage
	}

	p, ref, err := runProvenance(getenv)
	if err != nil {
		return err
	}

	// 手動の起動はタグでもできる。公開ブランチと同じ名前のタグの木を、そのブランチの共有グラフとして上げない。
	name, ok := strings.CutPrefix(ref, "refs/heads/")
	if !ok {
		return xerrors.Wrapf(errNotBranch, "%q", ref)
	}

	p.Branch = name

	if !publishes(decl, p.Branch) {
		return xerrors.Wrapf(errNotPublishing, "ref %q", p.Branch)
	}

	p.GraphifyVersion, err = graphifyVersion(*inPath)
	if err != nil {
		return err
	}

	graph, err := os.ReadFile(*graphPath)
	if err != nil {
		return xerrors.Wrap(err, "知識グラフ")
	}

	p.GraphCommit, err = readGraph(graph)
	if err != nil {
		return err
	}

	p.GeneratedAt = now().UTC().Format(generatedAtLayout)

	return writeShared(*outDir, graph, p)
}

// sourceBranch は、照会先のリポジトリを origin から決め、resolve が選ぶ公開ブランチと一緒に返します。
func sourceBranch(ctx context.Context, decl branchdecl.Branches, explicit string, gh github) (repo repoRef, branch string, err error) {
	repo, err = gh.originRepo(ctx)
	if err != nil {
		return repoRef{}, "", err
	}

	gh.repo = repo

	branch, err = resolve(decl, explicit, sources{
		current:  func() (string, error) { return gh.currentBranch(ctx) },
		prBases:  func(head string) ([]string, error) { return gh.prBases(ctx, head) },
		upstream: func(b string) (string, error) { return gh.upstream(ctx, b) },
	})

	return repo, branch, err
}

// printSourceBranch は、fetch が取得元にする公開ブランチの名前だけを out へ書きます。
func printSourceBranch(ctx context.Context, decl branchdecl.Branches, explicit string, gh github, out io.Writer) error {
	_, branch, err := sourceBranch(ctx, decl, explicit, gh)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(out, branch)

	return err
}

// fetch は、作業ツリーのベースに当たる公開ブランチの共有グラフを sharedDir の下へ置き、その素性と問い方を out へ書きます。
func fetch(ctx context.Context, root string, decl branchdecl.Branches, explicit string, gh github, out io.Writer) error {
	repo, branch, err := sourceBranch(ctx, decl, explicit, gh)
	if err != nil {
		return err
	}

	gh.repo = repo

	r, id, skipped, err := gh.newestShared(ctx, branch)

	// 照会か後の段で落ちても、どの実行を飛ばしたかが分かるように、先に出す。
	for _, s := range skipped {
		if _, outErr := fmt.Fprintf(out, "飛ばした実行: %d の試行 %d（%s が無いか失効している）\n", s.ID, s.Attempt, artifactName(s.Attempt)); outErr != nil {
			return xerrors.Join(err, outErr)
		}
	}

	if err != nil {
		return err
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

	if err := gh.download(ctx, r, staging); err != nil {
		return err
	}

	if err := onlySharedFiles(staging, false); err != nil {
		return err
	}

	p, err := readShared(staging)
	if err != nil {
		return err
	}

	if err := p.matchRun(repo, branch, r); err != nil {
		return err
	}

	target := filepath.Join(parent, strconv.FormatInt(id, 10))
	if err := place(staging, target); err != nil {
		return err
	}

	rel := filepath.Join(sharedDir, strconv.FormatInt(id, 10), graphFile)
	_, err = fmt.Fprintf(out, "取得元: %s のブランチ %s\n生成元の commit: %s\n鮮度: %s\n実行: %d の試行 %d（生成 %s、graphify %s）\n保存先: %s\n問い合わせ: make graphify-query GRAPH=%s Q='問い'\n",
		repo, branch, p.SourceCommit, gh.freshness(ctx, p.GraphCommit), r.ID, r.Attempt, p.GeneratedAt, p.GraphifyVersion, rel, rel)

	return err
}
