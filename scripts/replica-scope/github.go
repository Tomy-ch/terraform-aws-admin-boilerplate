package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	apiRoot    = "https://api.github.com"
	apiTimeout = 30 * time.Second
	// workflowFile は、成功した run を探す workflow。
	workflowFile = "terraform-test-sandbox.yaml"
)

var (
	errAPI = xerrors.New("GitHub の REST を読めません")
	errEnv = xerrors.New("起動の環境変数が足りません")
	// errOffDefault は、push のブランチがデフォルトブランチでないこと。
	errOffDefault = xerrors.New("デフォルトブランチでないブランチへの push です")

	repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	refPattern  = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// getFunc は、GitHub の REST の u を読み、本文を返します。
type getFunc func(u string) ([]byte, error)

// httpGet は、token を付けて GitHub の REST を1回読む getFunc を返します。200 でなければ errAPI。
func httpGet(token string) getFunc {
	client := &http.Client{Timeout: apiTimeout}

	return func(u string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), apiTimeout)
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, xerrors.Wrapf(errAPI, "%v", err)
		}

		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		req.Header.Set("Authorization", "Bearer "+token)

		resp, err := client.Do(req)
		if err != nil {
			return nil, xerrors.Wrapf(errAPI, "%v", err)
		}

		defer func() { _ = resp.Body.Close() }()

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, xerrors.Wrapf(errAPI, "%v", err)
		}

		if resp.StatusCode != http.StatusOK {
			return nil, xerrors.Wrapf(errAPI, "HTTP %d", resp.StatusCode)
		}

		return body, nil
	}
}

// pick は、比べる相手（この workflow が起動したブランチで最後に成功した run の head の SHA）を outPath へ書きます。
// push のほかの起動か、成功した run が無ければ空のファイルを書く（すべての use case を走らせる）。REST を読めないか
// 形が違えば、警告を出して空のファイルを書く（判定を読めなければ全件。ADR-0401 決定8）。環境変数が欠けるか、push の
// ブランチがデフォルトブランチでなければ落とし、何も書かない —— 線でない push の run は、concurrency の group で
// デフォルトブランチの待っている run を置き換えうるので、黙って成功させずに失敗の通知へ回す。
func pick(getenv func(string) string, get getFunc, outPath string, out io.Writer) error {
	event := getenv("GITHUB_EVENT_NAME")
	if event == "" {
		return xerrors.Wrap(errEnv, "GITHUB_EVENT_NAME")
	}

	sha, why := "", "比べる相手が無い（すべての use case）"

	if event == "push" {
		repo, ref := getenv("GITHUB_REPOSITORY"), getenv("GITHUB_REF_NAME")
		if !repoPattern.MatchString(repo) || !refPattern.MatchString(ref) {
			return xerrors.Wrap(errEnv, "GITHUB_REPOSITORY と GITHUB_REF_NAME")
		}

		var err error

		sha, err = lastSuccess(get, repo, ref)

		switch {
		case errors.Is(err, errOffDefault):
			return err
		case err != nil:
			sha, why = "", "比べる相手を読めない（すべての use case）"
			if _, werr := fmt.Fprintf(out, "::warning::replica-scope pick: %v。すべての use case を走らせます\n", err); werr != nil {
				return xerrors.Wrap(werr, "出力")
			}
		case sha != "":
			why = "比べる相手 " + sha
		}
	}

	if err := os.WriteFile(outPath, []byte(sha), 0o600); err != nil { //nolint:gosec // G703: make の入口が渡す、この道具の出力の置き場
		return xerrors.Wrap(errInput, err.Error())
	}

	_, err := fmt.Fprintf(out, "✅ replica-scope pick: %s\n", why)

	return xerrors.Wrap(err, "出力")
}

// lastSuccess は、ref がデフォルトブランチであることを確かめ、ref で最後に成功した run の head の SHA を返します。
// 成功した run が無ければ空。ref がデフォルトブランチでなければ errOffDefault、REST を読めないか形が違えば errAPI。
func lastSuccess(get getFunc, repo, ref string) (string, error) {
	raw, err := get(fmt.Sprintf("%s/repos/%s", apiRoot, repo))
	if err != nil {
		return "", err
	}

	var meta struct {
		DefaultBranch string `json:"default_branch"`
	}

	if err := json.Unmarshal(raw, &meta); err != nil || meta.DefaultBranch == "" {
		return "", xerrors.Wrap(errAPI, "リポジトリの形でない")
	}

	if meta.DefaultBranch != ref {
		return "", xerrors.Wrapf(errOffDefault, "%s（デフォルトブランチは %s）", ref, meta.DefaultBranch)
	}

	raw, err = get(fmt.Sprintf("%s/repos/%s/actions/workflows/%s/runs?status=success&branch=%s&per_page=1",
		apiRoot, repo, workflowFile, url.QueryEscape(ref)))
	if err != nil {
		return "", err
	}

	var body struct {
		Runs *[]struct {
			HeadSHA string `json:"head_sha"`
		} `json:"workflow_runs"`
	}

	if err := json.Unmarshal(raw, &body); err != nil || body.Runs == nil {
		return "", xerrors.Wrap(errAPI, "workflow の run の一覧の形でない")
	}

	if len(*body.Runs) == 0 {
		return "", nil
	}

	sha := (*body.Runs)[0].HeadSHA
	if !shaPattern.MatchString(sha) {
		return "", xerrors.Wrap(errAPI, "head_sha が SHA の形でない")
	}

	return sha, nil
}

// publish は、選んだ use case の配列（inPath）を確かめ、GITHUB_OUTPUT へ targets=<JSON> として書きます。配列でないか、
// use case の名前の形でない要素が在るか、GITHUB_OUTPUT が無ければ落とす。
func publish(getenv func(string) string, inPath string, out io.Writer) error {
	raw, err := os.ReadFile(inPath) //nolint:gosec // G304: make の入口が渡す、この道具の出力の置き場のファイル
	if err != nil {
		return xerrors.Wrap(errInput, err.Error())
	}

	var usecases []string
	if err := json.Unmarshal(raw, &usecases); err != nil || usecases == nil {
		return xerrors.Wrapf(errInput, "%s が use case の配列でない", inPath)
	}

	for _, u := range usecases {
		if !usecasePattern.MatchString(u) {
			return xerrors.Wrapf(errInput, "use case の名前の形でない: %q", u)
		}
	}

	target := getenv("GITHUB_OUTPUT")
	if target == "" {
		return xerrors.Wrap(errEnv, "GITHUB_OUTPUT")
	}

	compact, err := json.Marshal(usecases)
	if err != nil {
		return xerrors.Wrap(errInput, err.Error())
	}

	f, err := os.OpenFile(target, os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // G304: Actions が渡す GITHUB_OUTPUT
	if err != nil {
		return xerrors.Wrap(errEnv, err.Error())
	}

	_, werr := fmt.Fprintf(f, "targets=%s\n", compact)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}

	if werr != nil {
		return xerrors.Wrap(errEnv, werr.Error())
	}

	_, err = fmt.Fprintf(out, "✅ replica-scope publish: %s\n", strings.Join(usecases, " "))

	return xerrors.Wrap(err, "出力")
}
