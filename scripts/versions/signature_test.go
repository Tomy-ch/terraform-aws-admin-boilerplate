package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/toolrun/tooltest"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// passSignature は、署名の照合を通し、git を起動しない signatureDeps。
var passSignature = signatureDeps{verify: passVerify, git: tooltest.Missing}

// sigNow は、テストの鍵を作り、照らす時刻。
var sigNow = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

// testKey は、テストのために作った署名の鍵と、その公開鍵（バイナリ）と指紋。
type testKey struct {
	entity *openpgp.Entity
	key    pgpKey
}

func newTestKey(t *testing.T, lifetime uint32) testKey {
	t.Helper()
	cfg := &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA, Time: func() time.Time { return sigNow.Add(-time.Hour) }, KeyLifetimeSecs: lifetime}
	ent, err := openpgp.NewEntity("test", "", "test@example.com", cfg)
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, ent.Serialize(&buf))

	return testKey{entity: ent, key: pgpKey{binary: buf.Bytes(), fingerprint: fingerprintOf(ent.PrimaryKey)}}
}

var (
	signerOnce, otherOnce sync.Once
	signerKey, otherKey   testKey
)

func signer(t *testing.T) testKey {
	t.Helper()
	signerOnce.Do(func() { signerKey = newTestKey(t, 0) })
	return signerKey
}

func other(t *testing.T) testKey {
	t.Helper()
	otherOnce.Do(func() { otherKey = newTestKey(t, 0) })
	return otherKey
}

// armored は、k の公開鍵を armor で包んだもの。readKey はバイナリだけを読む。
func armored(t *testing.T, k testKey) []byte {
	t.Helper()
	var buf bytes.Buffer
	w, err := armor.Encode(&buf, openpgp.PublicKeyType, nil)
	require.NoError(t, err)
	require.NoError(t, k.entity.Serialize(w))
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func sign(t *testing.T, k testKey, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, openpgp.DetachSign(&buf, k.entity, bytes.NewReader(data), &packet.Config{Time: func() time.Time { return sigNow.Add(-time.Minute) }}))
	return buf.Bytes()
}

func sumOf(data []byte) string {
	s := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(s[:])
}

const sigMise = `[tools]
"aqua:aws/aws-cli" = "2.36.40"

[settings]
lockfile_platforms = ["linux-x64", "linux-arm64", "macos-arm64"]
`

var (
	zipX64   = []byte("x86_64 の zip")
	zipArm64 = []byte("aarch64 の zip")
)

const (
	urlX64   = "https://awscli.amazonaws.com/awscli-exe-linux-x86_64-2.36.40.zip"
	urlArm64 = "https://awscli.amazonaws.com/awscli-exe-linux-aarch64-2.36.40.zip"
)

// sigLock は、3つの platform の取得元と照合値を持つ AWS CLI の lock。
func sigLock(x64URL, x64Sum, armURL, armSum string) string {
	return fmt.Sprintf(`lockfile_version = 3

[[tools."aqua:aws/aws-cli"]]
version = "2.36.40"
backend = "aqua:aws/aws-cli"

[tools."aqua:aws/aws-cli"."platforms.linux-arm64"]
checksum = %q
url = %q

[tools."aqua:aws/aws-cli"."platforms.linux-x64"]
checksum = %q
url = %q

[tools."aqua:aws/aws-cli"."platforms.macos-arm64"]
checksum = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
url = "https://awscli.amazonaws.com/AWSCLIV2-2.36.40.pkg"
`, armSum, armURL, x64Sum, x64URL)
}

func soundSigLock() string {
	return sigLock(urlX64, sumOf(zipX64), urlArm64, sumOf(zipArm64))
}

// fakeFetch は、url ごとの中身を返し、取った url を控える。
type fakeFetch struct {
	mu     sync.Mutex
	bodies map[string][]byte
	got    []string
}

func (f *fakeFetch) fetch(url string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, url)
	b, ok := f.bodies[url]
	if !ok {
		return nil, xerrors.New("HTTP 404")
	}
	return b, nil
}

func soundFetch(t *testing.T, k testKey) *fakeFetch {
	t.Helper()
	return &fakeFetch{bodies: map[string][]byte{
		urlX64: zipX64, urlX64 + ".sig": sign(t, k, zipX64),
		urlArm64: zipArm64, urlArm64 + ".sig": sign(t, k, zipArm64),
	}}
}

func Test_verifyAWSCLI(t *testing.T) {
	t.Parallel()

	t.Run("Linux の2つの署名と照合値が合えば成功し、照らした platform と照らさない macOS を報告する", func(t *testing.T) {
		t.Parallel()
		k := signer(t)
		f := soundFetch(t, k)
		var out bytes.Buffer

		require.NoError(t, verifyAWSCLI(lockRepo(t, sigMise, soundSigLock()), &out, f.fetch, k.key, sigNow))

		assert.ElementsMatch(t, []string{urlX64, urlX64 + ".sig", urlArm64, urlArm64 + ".sig"}, f.got)
		assert.Contains(t, out.String(), "linux-x64・linux-arm64")
		assert.Contains(t, out.String(), "macos-*")
	})

	t.Run("照らせなければ errSignature で、配布物の取り方の誤りも同じ", func(t *testing.T) {
		t.Parallel()
		k := signer(t)
		// 子のテストは親の t を使わないよう、鍵と署名を親で作って値だけを渡す。
		otherSig, otherFingerprint := sign(t, other(t), zipArm64), other(t).key.fingerprint
		tests := []struct {
			name  string
			lock  string
			key   func() pgpKey
			edit  func(f *fakeFetch)
			wants string
		}{
			{"署名が別の鍵", soundSigLock(), func() pgpKey { return k.key },
				func(f *fakeFetch) { f.bodies[urlArm64+".sig"] = otherSig }, "linux-arm64 の署名"},
			{"署名が壊れている", soundSigLock(), func() pgpKey { return k.key },
				func(f *fakeFetch) { f.bodies[urlX64+".sig"] = []byte("壊れた署名") }, "linux-x64 の署名"},
			{"署名が無い", soundSigLock(), func() pgpKey { return k.key },
				func(f *fakeFetch) { delete(f.bodies, urlX64+".sig") }, "linux-x64 の署名を取れません"},
			{"配布物が無い", soundSigLock(), func() pgpKey { return k.key },
				func(f *fakeFetch) { delete(f.bodies, urlArm64) }, "linux-arm64 の配布物を取れません"},
			{"配布物が署名と違う", soundSigLock(), func() pgpKey { return k.key },
				func(f *fakeFetch) { f.bodies[urlX64] = []byte("差し替えた zip") }, "linux-x64 の署名"},
			{"署名は合うが lock の照合値が違う", sigLock(urlX64, sumOf([]byte("別")), urlArm64, sumOf(zipArm64)), func() pgpKey { return k.key },
				func(*fakeFetch) {}, "lock は"},
			{"鍵の指紋が宣言と違う", soundSigLock(), func() pgpKey { return pgpKey{k.key.binary, otherFingerprint} },
				func(*fakeFetch) {}, "指紋"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				f := soundFetch(t, k)
				tt.edit(f)

				err := verifyAWSCLI(lockRepo(t, sigMise, tt.lock), io.Discard, f.fetch, tt.key(), sigNow)

				require.ErrorIs(t, err, errSignature)
				assert.Contains(t, err.Error(), tt.wants)
			})
		}
	})

	t.Run("照らす platform の集合が崩れれば、配布元へ要求せずに errSignature", func(t *testing.T) {
		t.Parallel()
		k := signer(t)
		tests := []struct {
			name, mise, lock, wants string
		}{
			{"lockfile_platforms から linux-arm64 が消えた", strings.Replace(sigMise, `"linux-arm64", `, "", 1),
				strings.Replace(soundSigLock(), "platforms.linux-arm64", "platforms.linux-x64-gone", 1), "linux-arm64 がありません"},
			{"lock に linux-arm64 の取得元が無い", sigMise, strings.Replace(soundSigLock(), `[tools."aqua:aws/aws-cli"."platforms.linux-arm64"]`, `[tools."aqua:aws/aws-cli"."platforms.windows-x64"]`, 1), "linux-arm64 の取得元がありません"},
			{"arch を入れ替えた", sigMise, sigLock(urlArm64, sumOf(zipArm64), urlX64, sumOf(zipX64)), "url は"},
			{"同じ zip を2つの欄に置いた", sigMise, sigLock(urlX64, sumOf(zipX64), urlX64, sumOf(zipX64)), "url は"},
			{"未分類の platform を足した", strings.Replace(sigMise, `"macos-arm64"]`, `"macos-arm64", "windows-x64"]`, 1), soundSigLock(), "windows-x64"},
			{"版の違う url", sigMise, sigLock(strings.Replace(urlX64, "2.36.40", "2.36.39", 1), sumOf(zipX64), urlArm64, sumOf(zipArm64)), "url は"},
			{"照合値が sha256 でない", sigMise, sigLock(urlX64, "", urlArm64, sumOf(zipArm64)), "sha256 ではありません"},
			{"AWS CLI の entry が無い", sigMise, "lockfile_version = 3\n", "entry がありません"},
			{"lockfile_platforms が無い", "[tools]\n\"aqua:aws/aws-cli\" = \"2.36.40\"\n", soundSigLock(), "lockfile_platforms がありません"},
			{"lock を読めない", sigMise, "壊れた lock\n", "mise.lock"},
			{"lockfile_platforms から linux-x64 が消えた", strings.Replace(sigMise, `"linux-x64", `, "", 1), soundSigLock(), "linux-x64 がありません"},
			{"lock に linux-x64 の取得元が無い", sigMise, strings.Replace(soundSigLock(), `[tools."aqua:aws/aws-cli"."platforms.linux-x64"]`, `[tools."aqua:aws/aws-cli"."platforms.windows-x64"]`, 1), "linux-x64 の取得元がありません"},
			{"lockfile_platforms が空（照らす対象が0件）", strings.Replace(sigMise, `["linux-x64", "linux-arm64", "macos-arm64"]`, `[]`, 1), soundSigLock(), "がありません"},
			{"lockfile_platforms が macOS だけ（照らす対象が0件）", strings.Replace(sigMise, `["linux-x64", "linux-arm64", "macos-arm64"]`, `["macos-arm64"]`, 1), soundSigLock(), "がありません"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				f := soundFetch(t, k)
				var out bytes.Buffer

				err := verifyAWSCLI(lockRepo(t, tt.mise, tt.lock), &out, f.fetch, k.key, sigNow)

				require.ErrorIs(t, err, errSignature)
				assert.Contains(t, err.Error(), tt.wants)
				assert.Empty(t, f.got)
				assert.Empty(t, out.String(), "成功を報告しない")
			})
		}
	})

	t.Run("lock が無ければ errSignature", func(t *testing.T) {
		t.Parallel()
		k := signer(t)

		require.ErrorIs(t, verifyAWSCLI(lockRepo(t, sigMise, ""), io.Discard, soundFetch(t, k).fetch, k.key, sigNow), errSignature)
	})
}

func Test_awsCLITargets(t *testing.T) {
	t.Parallel()

	t.Run("dir の mise.toml と mise.lock から照らす platform を返す", func(t *testing.T) {
		t.Parallel()

		got, version, err := awsCLITargets(lockRepo(t, sigMise, soundSigLock()))

		require.NoError(t, err)
		assert.Equal(t, "2.36.40", version)
		assert.Len(t, got, 2)
	})

	t.Run("mise.toml を読めなければ errSignature", func(t *testing.T) {
		t.Parallel()

		_, _, err := awsCLITargets(t.TempDir())

		require.ErrorIs(t, err, errSignature)
	})
}

func Test_awsCLITargetsOf(t *testing.T) {
	t.Parallel()

	locked, err := misetoml.ParseLock([]byte(soundSigLock()))
	require.NoError(t, err)

	got, version, err := awsCLITargetsOf([]string{"macos-arm64", "linux-arm64", "linux-x64"}, locked)

	require.NoError(t, err)
	assert.Equal(t, "2.36.40", version)
	assert.Equal(t, []awsTarget{
		{platform: "linux-arm64", url: urlArm64, checksum: sumOf(zipArm64)},
		{platform: "linux-x64", url: urlX64, checksum: sumOf(zipX64)},
	}, got, "lockfile_platforms の順で、macOS を除く")
}

func Test_readKey(t *testing.T) {
	t.Parallel()

	t.Run("指紋が合い、期限内の鍵を1つ読む", func(t *testing.T) {
		t.Parallel()

		got, err := readKey(signer(t).key, sigNow)

		require.NoError(t, err)
		assert.Len(t, got, 1)
	})

	t.Run("埋め込んだ AWS CLI Team の鍵は宣言の指紋を持ち、いまは期限内", func(t *testing.T) {
		t.Parallel()

		_, err := readKey(pgpKey{awsCLITeamKey, awsCLITeamFingerprint}, sigNow)

		require.NoError(t, err)
	})

	t.Run("読めない・2つ・指紋違い・期限切れ・失効は errSignature", func(t *testing.T) {
		t.Parallel()
		k := signer(t)
		expiring := newTestKey(t, 60)
		revoked := newTestKey(t, 0)
		require.NoError(t, revoked.entity.RevokeKey(packet.KeyCompromised, "", &packet.Config{Time: func() time.Time { return sigNow.Add(-time.Minute) }}))
		var revokedKey bytes.Buffer
		require.NoError(t, revoked.entity.Serialize(&revokedKey))
		tests := []struct {
			name  string
			key   pgpKey
			wants string
		}{
			{"鍵として読めない", pgpKey{[]byte("鍵でない"), k.key.fingerprint}, "公開鍵が 0 個"},
			{"armored のまま", pgpKey{armored(t, k), k.key.fingerprint}, "読めません"},
			{"鍵が2つ", pgpKey{append(append([]byte{}, k.key.binary...), other(t).key.binary...), k.key.fingerprint}, "公開鍵が 2 個"},
			{"指紋違い", pgpKey{k.key.binary, other(t).key.fingerprint}, "指紋"},
			{"期限切れ", expiring.key, "期限"},
			{"失効", pgpKey{revokedKey.Bytes(), revoked.key.fingerprint}, "失効"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()

				_, err := readKey(tt.key, sigNow)

				require.ErrorIs(t, err, errSignature)
				assert.Contains(t, err.Error(), tt.wants)
			})
		}
	})
}

func Test_decodeHexKey(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []byte{0x99, 0x02, 0x0d}, decodeHexKey("99020d\n"))
	assert.Equal(t, []byte{0x99, 0x02, 0x0d}, decodeHexKey("99 02\n0d"), "空白と改行は読まない")
	assert.Nil(t, decodeHexKey("9g"), "16進でない文字")
	assert.Nil(t, decodeHexKey("990"), "桁が奇数")
}

func Test_fingerprintOf(t *testing.T) {
	t.Parallel()

	k := signer(t)
	got := fingerprintOf(k.entity.PrimaryKey)

	assert.Len(t, got, 40)
	assert.Equal(t, strings.ToUpper(got), got)
}

func Test_verifyArtifact(t *testing.T) {
	t.Parallel()

	k := signer(t)
	keyring, err := readKey(k.key, sigNow)
	require.NoError(t, err)
	target := awsTarget{platform: "linux-x64", url: urlX64, checksum: sumOf(zipX64)}

	t.Run("署名と照合値が合えば成功する", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, verifyArtifact(target, keyring, k.key.fingerprint, soundFetch(t, k).fetch, sigNow))
	})

	t.Run("署名の鍵の指紋が宣言と違えば errSignature", func(t *testing.T) {
		t.Parallel()

		err := verifyArtifact(target, keyring, other(t).key.fingerprint, soundFetch(t, k).fetch, sigNow)

		require.ErrorIs(t, err, errSignature)
		assert.Contains(t, err.Error(), "署名の鍵の指紋")
	})

	t.Run("署名の時刻より前の now では、署名を受けない", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, verifyArtifact(target, keyring, k.key.fingerprint, soundFetch(t, k).fetch, sigNow.Add(-24*time.Hour)), errSignature)
	})
}

func Test_httpFetch(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			_, _ = w.Write([]byte("中身"))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	t.Run("200 の本文を返す", func(t *testing.T) {
		t.Parallel()

		got, err := httpFetch(srv.URL + "/ok")

		require.NoError(t, err)
		assert.Equal(t, "中身", string(got))
	})

	t.Run("200 でなければ状態を添えたエラー", func(t *testing.T) {
		t.Parallel()

		_, err := httpFetch(srv.URL + "/none")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "404")
	})

	t.Run("url を組めなければエラー", func(t *testing.T) {
		t.Parallel()

		_, err := httpFetch("://")

		require.Error(t, err)
	})

	t.Run("リダイレクトを追わずに、3xx を取れなかったとする", func(t *testing.T) {
		t.Parallel()
		moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/moved" {
				http.Redirect(w, r, "/ok", http.StatusFound)
				return
			}
			_, _ = w.Write([]byte("移った先"))
		}))
		t.Cleanup(moved.Close)

		got, err := httpFetch(moved.URL + "/moved")

		require.Error(t, err)
		assert.Contains(t, err.Error(), "302")
		assert.Nil(t, got)
	})
}

func Test_fetchLimited(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/short":
			w.Header().Set("Content-Length", "10")
			_, _ = w.Write([]byte("abc"))
		default:
			_, _ = w.Write([]byte("abcd"))
		}
	}))
	t.Cleanup(srv.Close)

	t.Run("上限ちょうどの本文は返す", func(t *testing.T) {
		t.Parallel()

		got, err := fetchLimited(srv.URL+"/four", 4)

		require.NoError(t, err)
		assert.Equal(t, "abcd", string(got))
	})

	t.Run("上限を1バイト超えれば、本文を返さずにエラー", func(t *testing.T) {
		t.Parallel()

		got, err := fetchLimited(srv.URL+"/four", 3)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "3 バイトを超えます")
		assert.Nil(t, got)
	})

	t.Run("Content-Length より短く終わった本文は、途中までを返さずにエラー", func(t *testing.T) {
		t.Parallel()

		got, err := fetchLimited(srv.URL+"/short", 100)

		require.Error(t, err)
		assert.Nil(t, got)
	})

	t.Run("長さを示さずに流した本文も、上限内なら返す", func(t *testing.T) {
		t.Parallel()
		stream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("abc"))
			w.(http.Flusher).Flush()
		}))
		t.Cleanup(stream.Close)

		got, err := fetchLimited(stream.URL, 3)

		require.NoError(t, err)
		assert.Equal(t, "abc", string(got))
	})

	t.Run("上限を超えたら、本文の終わりを待たずにエラー", func(t *testing.T) {
		t.Parallel()
		release := make(chan struct{})
		hold := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("abcd"))
			w.(http.Flusher).Flush()
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}))
		// Cleanup は後に足したものから走る。止めている handler を先に放してから、server を閉じる。
		t.Cleanup(hold.Close)
		t.Cleanup(func() { close(release) })
		type result struct {
			body []byte
			err  error
		}
		done := make(chan result, 1)

		go func() {
			body, err := fetchLimited(hold.URL, 3)
			done <- result{body, err}
		}()

		select {
		case got := <-done:
			require.Error(t, got.err)
			assert.Contains(t, got.err.Error(), "3 バイトを超えます")
			assert.Nil(t, got.body)
		case <-time.After(5 * time.Second):
			t.Fatal("上限を超えた後も本文の終わりを待っている")
		}
	})

	t.Run("つながらなければエラー", func(t *testing.T) {
		t.Parallel()
		// 閉じた server のポートは、並列に立つ別の server が拾い直して応答しうる。待ち受けに 0 を渡すと OS は 0 以外のポートを割り当てるので、
		// 127.0.0.1:0 で待ち受ける server は無く、接続は失敗する。
		got, err := fetchLimited("http://127.0.0.1:0/", 100)

		var opErr *net.OpError
		require.ErrorAs(t, err, &opErr)
		assert.Equal(t, "dial", opErr.Op)
		assert.Nil(t, got)
	})
}

func Test_gitCommand(t *testing.T) {
	t.Parallel()

	c := gitCommand(t.Context(), "/x", []string{"A=1"}, "git", "show", "b:mise.lock")
	assert.Equal(t, []string{"git", "show", "b:mise.lock"}, c.Args)
	assert.Equal(t, "/x", c.Dir)
	assert.Equal(t, []string{"A=1"}, c.Env)
}

// sigBase は、テストが checkSignature に渡す base。
const sigBase = "origin/base"

// sigGit は sigBase を base にした sigGitAt。
func sigGit(t *testing.T, changed, baseMise, baseLock string, fail ...string) *tooltest.Fake {
	t.Helper()
	return sigGitAt(t, sigBase, changed, baseMise, baseLock, fail...)
}

// sigGitAt は、checkSignature が起動するはずの3つの git の呼び出し（base...HEAD の変わったファイルと、base の
// mise.toml・mise.lock）にだけ、引数の1つずつを照らして答え、ほかの呼び出しでは 97 で終わる偽の git。fail に
// "mise" か "lock" を渡すと、その show を 128 で終える。
func sigGitAt(t *testing.T, base, changed, baseMise, baseLock string, fail ...string) *tooltest.Fake {
	t.Helper()
	f := tooltest.New(t, tooltest.WithPrelude(`b='`+base+`'
if [ "$#" -eq 6 ] && [ "$1" = diff ] && [ "$2" = --name-only ] && [ "$3" = -z ] && [ "$4" = --no-renames ] && [ "$5" = "$b...HEAD" ] && [ "$6" = -- ]; then
	cat "$ctl/changed.src"; exit 0
fi
if [ "$#" -eq 2 ] && [ "$1" = show ] && [ "$2" = "$b:mise.toml" ]; then
	[ -e "$ctl/fail.mise" ] && exit 128; cat "$ctl/mise.src"; exit 0
fi
if [ "$#" -eq 2 ] && [ "$1" = show ] && [ "$2" = "$b:mise.lock" ]; then
	[ -e "$ctl/fail.lock" ] && exit 128; cat "$ctl/lock.src"; exit 0
fi
echo "想定しない git の呼び出し: $*" >&2; exit 97`))
	f.Set("changed", "src", strings.ReplaceAll(changed, "\n", "\x00"))
	f.Set("mise", "src", baseMise)
	f.Set("lock", "src", baseLock)
	for _, which := range fail {
		f.Set("fail", which, "")
	}
	return f
}

// indented は、lock の見出しと欄を字下げしたもの。misetoml.ParseLock は前後の空白を外して読む。
func indented(lock string) string {
	return strings.ReplaceAll(strings.ReplaceAll(lock, "\n[", "\n  ["), "\nchecksum", "\n  checksum")
}

func Test_checkSignature(t *testing.T) {
	t.Parallel()

	// recorder は、verify が呼ばれた回数と、渡された dir を控え、err を返す。
	type recorder struct {
		calls int
		dirs  []string
		err   error
	}
	deps := func(r *recorder, git *tooltest.Fake) signatureDeps {
		return signatureDeps{verify: func(dir string, _ io.Writer) error { r.calls++; r.dirs = append(r.dirs, dir); return r.err }, git: git.Tool()}
	}
	otherTool := strings.Replace(soundSigLock(), "lockfile_version = 3\n", "lockfile_version = 3\n\n[[tools.actionlint]]\nversion = \"1.7.12\"\nbackend = \"aqua:rhysd/actionlint\"\n", 1)
	wantCalls := []string{
		"git diff --name-only -z --no-renames " + sigBase + "...HEAD --",
		"git show " + sigBase + ":mise.toml",
		"git show " + sigBase + ":mise.lock",
	}

	t.Run("base が空なら git を起動せずに root を照らす", func(t *testing.T) {
		t.Parallel()
		r := &recorder{}
		git := sigGit(t, "", "", "")
		root := lockRepo(t, sigMise, soundSigLock())

		require.NoError(t, checkSignature(root, "", io.Discard, deps(r, git)))

		assert.Equal(t, []string{root}, r.dirs)
		assert.Nil(t, git.Calls())
	})

	t.Run("照合の失敗はそのまま返す", func(t *testing.T) {
		t.Parallel()
		errVerify := xerrors.New("照合が落ちた")

		r := &recorder{err: errVerify}
		require.ErrorIs(t, checkSignature(lockRepo(t, sigMise, soundSigLock()), "", io.Discard, deps(r, sigGit(t, "", "", ""))), errVerify)

		r = &recorder{err: errVerify}
		root := lockRepo(t, sigMise, soundSigLock())
		require.ErrorIs(t, checkSignature(root, sigBase, io.Discard, deps(r, sigGit(t, "scripts/versions/signature.go\n", sigMise, soundSigLock()))), errVerify)
		assert.Equal(t, []string{root}, r.dirs)
	})

	t.Run("変わったのが mise の2つだけで、AWS CLI の照合の入力が同じなら、照らさずに通す", func(t *testing.T) {
		t.Parallel()
		r := &recorder{}
		var out bytes.Buffer
		git := sigGit(t, "mise.lock\nmise.toml\n", sigMise, soundSigLock())

		require.NoError(t, checkSignature(lockRepo(t, sigMise, otherTool), sigBase, &out, deps(r, git)))

		assert.Equal(t, 0, r.calls)
		assert.Equal(t, wantCalls, git.Args(), "base の版を、決まった3つの呼び出しで読む")
		assert.Contains(t, out.String(), "配布元へ要求していません")
	})

	t.Run("渡した base をそのまま git に渡す", func(t *testing.T) {
		t.Parallel()
		const other = "0123456789abcdef0123456789abcdef01234567"
		r := &recorder{}
		git := sigGitAt(t, other, "mise.lock\n", sigMise, soundSigLock())

		require.NoError(t, checkSignature(lockRepo(t, sigMise, otherTool), other, io.Discard, deps(r, git)))

		assert.Equal(t, 0, r.calls)
		assert.Len(t, git.Args(), 3)
		require.ErrorIs(t, checkSignature(lockRepo(t, sigMise, otherTool), sigBase, io.Discard, deps(r, sigGitAt(t, other, "mise.lock\n", sigMise, soundSigLock()))), errSignature, "別の base を渡せば偽の git が答えない")
	})

	t.Run("base と同じ木なら、照らさずに通し、変わったファイルが無いと報告する", func(t *testing.T) {
		t.Parallel()
		r := &recorder{}
		var out bytes.Buffer

		require.NoError(t, checkSignature(lockRepo(t, sigMise, soundSigLock()), sigBase, &out, deps(r, sigGit(t, "", sigMise, soundSigLock()))))

		assert.Equal(t, 0, r.calls)
		assert.Contains(t, out.String(), "変わったファイルはありません")
	})

	t.Run("照らす変更", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name, changed, baseMise, baseLock, headLock string
		}{
			{"鍵だけが変わった（lock は base と同じ）", "scripts/versions/awscli-team.hex\n", sigMise, soundSigLock(), soundSigLock()},
			{"照合の実装が変わった", "scripts/versions/signature.go\n", sigMise, soundSigLock(), soundSigLock()},
			{"mise.lock と一緒に別のファイルも変わった", "mise.lock\nscripts/go.sum\n", sigMise, soundSigLock(), otherTool},
			{"AWS CLI の Linux の照合値が変わった", "mise.lock\n", sigMise, sigLock(urlX64, sumOf([]byte("前")), urlArm64, sumOf(zipArm64)), soundSigLock()},
			{"macOS の照合値だけが変わった（照らすのは Linux の2つ）", "mise.lock\n", sigMise, soundSigLock(), strings.Replace(soundSigLock(), "cccc", "dddd", 1)},
			{"見出しを字下げした lock で macOS の照合値だけが変わった", "mise.lock\n", sigMise, indented(soundSigLock()), indented(strings.Replace(soundSigLock(), "cccc", "dddd", 1))},
			{"パーサーが読まない欄（specifiers）だけが変わった", "mise.lock\n", sigMise, soundSigLock(), strings.Replace(soundSigLock(), "backend = \"aqua:aws/aws-cli\"\n", "backend = \"aqua:aws/aws-cli\"\nspecifiers = [\"2.36.40\"]\n", 1)},
			{"空白を含む1つのパスを2つの名前と読まない", "mise.toml mise.lock\nmise.lock\n", sigMise, soundSigLock(), otherTool},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				r := &recorder{}

				require.NoError(t, checkSignature(lockRepo(t, sigMise, tt.headLock), sigBase, io.Discard, deps(r, sigGit(t, tt.changed, tt.baseMise, tt.baseLock))))

				assert.Equal(t, 1, r.calls)
			})
		}
	})

	t.Run("base か作業木を読めなければ、照らさず通しもせずに落ちる", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name, changed, baseLock, headLock string
		}{

			{"base の lock に AWS CLI が無い", "mise.lock\n", "lockfile_version = 3\n", soundSigLock()},
			{"base の lock を読めない", "mise.lock\n", "壊れた lock\n", soundSigLock()},
			{"変わったファイルが無くても、base を読めなければ落ちる", "", "壊れた lock\n", soundSigLock()},
			{"作業木の lock を解釈できない", "mise.lock\n", soundSigLock(), "壊れた lock\n"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				r := &recorder{}

				require.ErrorIs(t, checkSignature(lockRepo(t, sigMise, tt.headLock), sigBase, io.Discard, deps(r, sigGit(t, tt.changed, sigMise, tt.baseLock))), errSignature)

				assert.Equal(t, 0, r.calls)
			})
		}
	})

	t.Run("base の show が落ちれば、その呼び出しと終了コードを添えて落ち、後の show を起動しない", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name, fail, call string
			calls            int
		}{
			{"mise.toml", "mise", "show " + sigBase + ":mise.toml", 2},
			{"mise.lock", "lock", "show " + sigBase + ":mise.lock", 3},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				r := &recorder{}
				git := sigGit(t, "mise.lock\n", sigMise, soundSigLock(), tt.fail)

				err := checkSignature(lockRepo(t, sigMise, soundSigLock()), sigBase, io.Discard, deps(r, git))

				require.ErrorIs(t, err, errSignature)
				assert.Contains(t, err.Error(), tt.call)
				assert.Contains(t, err.Error(), "128")
				assert.Len(t, git.Args(), tt.calls)
				assert.Equal(t, 0, r.calls)
			})
		}
	})

	t.Run("diff が落ちれば落ちる", func(t *testing.T) {
		t.Parallel()
		r := &recorder{}
		git := tooltest.New(t)
		git.Set("git", "rc", "128")

		require.ErrorIs(t, checkSignature(lockRepo(t, sigMise, soundSigLock()), sigBase, io.Discard, deps(r, git)), errSignature)

		assert.Equal(t, 0, r.calls)
	})

	t.Run("- で始まる base は git に渡さずに errUsage", func(t *testing.T) {
		t.Parallel()
		r := &recorder{}
		git := sigGit(t, "", sigMise, soundSigLock())

		require.ErrorIs(t, checkSignature(lockRepo(t, sigMise, soundSigLock()), "--output=x", io.Discard, deps(r, git)), errUsage)

		assert.Nil(t, git.Calls())
	})

	t.Run("作業木の lock が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		r := &recorder{}

		require.ErrorIs(t, checkSignature(lockRepo(t, sigMise, ""), sigBase, io.Discard, deps(r, sigGit(t, "mise.lock\n", sigMise, soundSigLock()))), errSignature)

		assert.Equal(t, 0, r.calls)
	})
}

func Test_sameAWSCLIInputs(t *testing.T) {
	t.Parallel()

	t.Run("比べる欄が同じなら true、違えば false", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, sigMise, soundSigLock())

		same, err := sameAWSCLIInputs(root, sigBase, sigGit(t, "", sigMise, soundSigLock()).Tool())
		require.NoError(t, err)
		assert.True(t, same)

		same, err = sameAWSCLIInputs(root, sigBase, sigGit(t, "", sigMise, sigLock(urlX64, sumOf([]byte("前")), urlArm64, sumOf(zipArm64))).Tool())
		require.NoError(t, err)
		assert.False(t, same)
	})

	t.Run("作業木の mise.toml が無ければ errSignature", func(t *testing.T) {
		t.Parallel()
		root := lockRepo(t, sigMise, soundSigLock())
		require.NoError(t, os.Remove(filepath.Join(root, miseFile)))

		_, err := sameAWSCLIInputs(root, sigBase, sigGit(t, "", sigMise, soundSigLock()).Tool())

		require.ErrorIs(t, err, errSignature)
	})
}

func Test_awsCLIInputs(t *testing.T) {
	t.Parallel()

	t.Run("版と、照らす platform ごとの url と照合値を並べる", func(t *testing.T) {
		t.Parallel()

		got, err := awsCLIInputs([]byte(sigMise), []byte(soundSigLock()))

		require.NoError(t, err)
		assert.Equal(t, "2.36.40\nlinux-x64 "+urlX64+" "+sumOf(zipX64)+"\nlinux-arm64 "+urlArm64+" "+sumOf(zipArm64)+
			"\n"+strings.TrimPrefix(soundSigLock(), "lockfile_version = 3\n\n"), got)
	})

	t.Run("lockfile_platforms が無い・読めない、lock を読めないなら errSignature", func(t *testing.T) {
		t.Parallel()

		for name, in := range map[string][2]string{
			"lockfile_platforms が無い":   {"[tools]\n", soundSigLock()},
			"lockfile_platforms を読めない": {"[settings]\nlockfile_platforms = 1\n", soundSigLock()},
			"lock を読めない":               {sigMise, "壊れた lock\n"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				_, err := awsCLIInputs([]byte(in[0]), []byte(in[1]))

				require.ErrorIs(t, err, errSignature)
			})
		}
	})
}

func Test_gitOutput(t *testing.T) {
	t.Parallel()

	t.Run("0 で終われば stdout を返す", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		f.Set("git", "out", "a\n")

		got, err := gitOutput(t.TempDir(), f.Tool(), "diff")

		require.NoError(t, err)
		assert.Equal(t, "a\n", got)
		assert.Equal(t, []string{"git diff"}, f.Args())
	})

	t.Run("0 でなければ errSignature で、終了コードを添える", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		f.Set("git", "rc", "128")

		_, err := gitOutput(t.TempDir(), f.Tool(), "show", "b:mise.lock")

		require.ErrorIs(t, err, errSignature)
		assert.Contains(t, err.Error(), "128")
	})

	t.Run("起動できなければ toolrun のエラー", func(t *testing.T) {
		t.Parallel()

		_, err := gitOutput(t.TempDir(), tooltest.Missing, "diff")

		require.ErrorIs(t, err, toolrun.ErrTool)
		assert.NotErrorIs(t, err, errSignature)
	})
}

func Test_awsCLISections(t *testing.T) {
	t.Parallel()

	lock := "lockfile_version = 3\n\n[[tools.actionlint]]\nversion = \"1\"\n\n" + strings.TrimPrefix(soundSigLock(), "lockfile_version = 3\n\n") +
		"\n[[tools.shellcheck]]\nversion = \"2\"\n"

	got := awsCLISections([]byte(lock))

	assert.Equal(t, strings.TrimPrefix(soundSigLock(), "lockfile_version = 3\n\n")+"\n", got)
}
