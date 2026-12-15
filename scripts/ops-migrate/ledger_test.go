package main

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scriptedLedger は、一覧と読み取りの応答を台本で返す証跡の Bucket の偽物です。
type scriptedLedger struct {
	fakeLedger
	lists   []*s3.ListObjectVersionsOutput
	listErr error
	get     *s3.GetObjectOutput
	put     *s3.PutObjectOutput
	calls   int
}

func (s *scriptedLedger) ListObjectVersions(_ context.Context, in *s3.ListObjectVersionsInput, _ ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error) {
	if s.listErr != nil {
		return nil, s.listErr
	}
	i := s.calls
	s.calls++
	wantKey, wantVersion := "", ""
	if i > 0 {
		wantKey, wantVersion = "m"+strconv.Itoa(i-1), "vm"+strconv.Itoa(i-1)
	}
	if aws.ToString(in.KeyMarker) != wantKey || aws.ToString(in.VersionIdMarker) != wantVersion {
		return nil, apiErr{code: "BadMarker", status: 400}
	}

	return s.lists[i%len(s.lists)], nil
}

func (s *scriptedLedger) GetObject(ctx context.Context, in *s3.GetObjectInput, opts ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	if s.get != nil {
		return s.get, nil
	}

	return s.fakeLedger.GetObject(ctx, in, opts...)
}

func (s *scriptedLedger) PutObject(ctx context.Context, in *s3.PutObjectInput, opts ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	if s.put != nil {
		return s.put, nil
	}

	return s.fakeLedger.PutObject(ctx, in, opts...)
}

func version(key, id string) s3types.ObjectVersion {
	return s3types.ObjectVersion{Key: aws.String(key), VersionId: aws.String(id)}
}

func Test_ledger_put(t *testing.T) {
	t.Parallel()

	t.Run("If-None-Match で置き、読み直さずに版 ID を返す", func(t *testing.T) {
		t.Parallel()

		f := &fakeLedger{failGet: func(string) error { return apiErr{code: "AccessDenied", status: 403} }}
		v, err := ledger{api: f, bucket: testBucket}.put(context.Background(), "k", []byte("a"))
		require.NoError(t, err)
		assert.Equal(t, "v1", v)
		assert.Equal(t, []byte("a"), f.body(t, "k"))
	})

	t.Run("既に在る key は errRecordExists で、上書きしない", func(t *testing.T) {
		t.Parallel()

		f := &fakeLedger{}
		l := ledger{api: f, bucket: testBucket}
		_, err := l.put(context.Background(), "k", []byte("a"))
		require.NoError(t, err)
		_, err = l.put(context.Background(), "k", []byte("a"))
		require.ErrorIs(t, err, errRecordExists, "同じ中身でも成功とみなさない")
		assert.Equal(t, []byte("a"), f.body(t, "k"))
	})

	t.Run("条件の衝突（409）も errRecordExists", func(t *testing.T) {
		t.Parallel()

		f := &fakeLedger{failPut: func(string) error { return apiErr{code: "ConditionalRequestConflict", status: 409} }}
		_, err := ledger{api: f, bucket: testBucket}.put(context.Background(), "k", []byte("a"))
		require.ErrorIs(t, err, errRecordExists)
	})

	t.Run("ほかの失敗は errRecord", func(t *testing.T) {
		t.Parallel()

		f := &fakeLedger{failPut: func(string) error { return apiErr{code: "AccessDenied", status: 403} }}
		_, err := ledger{api: f, bucket: testBucket}.put(context.Background(), "k", []byte("a"))
		require.ErrorIs(t, err, errRecord)
	})

	for name, out := range map[string]*s3.PutObjectOutput{
		"版 ID が返らない":           {},
		"版を持たない object の null": {VersionId: aws.String("null")},
	} {
		t.Run(name+"なら errRecord", func(t *testing.T) {
			t.Parallel()

			_, err := ledger{api: &scriptedLedger{put: out}, bucket: testBucket}.put(context.Background(), "k", []byte("a"))
			require.ErrorIs(t, err, errRecord)
		})
	}

	t.Run("上限ちょうどの本体は置き、上限を1バイト超える本体は送らずに errRecord", func(t *testing.T) {
		t.Parallel()

		f := &fakeLedger{}
		l := ledger{api: f, bucket: testBucket}
		_, err := l.put(context.Background(), "ok", make([]byte, maxRecord))
		require.NoError(t, err)
		_, err = l.put(context.Background(), "big", make([]byte, maxRecord+1))
		require.ErrorIs(t, err, errRecord)
		assert.Equal(t, []string{"ok"}, f.keys())
	})
}

func Test_ledger_putVerified(t *testing.T) {
	t.Parallel()

	t.Run("置いた版を版 ID で読み直して版 ID を返す", func(t *testing.T) {
		t.Parallel()

		v, err := ledger{api: &fakeLedger{}, bucket: testBucket}.putVerified(context.Background(), "k", []byte("a"))
		require.NoError(t, err)
		assert.Equal(t, "v1", v)
	})

	t.Run("読み直した中身が違えば errRecord", func(t *testing.T) {
		t.Parallel()

		s := &scriptedLedger{get: &s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader([]byte("b"))), VersionId: aws.String("v1")}}
		_, err := ledger{api: s, bucket: testBucket}.putVerified(context.Background(), "k", []byte("a"))
		require.ErrorIs(t, err, errRecord)
	})

	t.Run("読み直せなければ errRecord", func(t *testing.T) {
		t.Parallel()

		f := &fakeLedger{failGet: func(string) error { return apiErr{code: "AccessDenied", status: 403} }}
		_, err := ledger{api: f, bucket: testBucket}.putVerified(context.Background(), "k", []byte("a"))
		require.ErrorIs(t, err, errRecord)
	})

	t.Run("置けなければ、読まずにその誤り", func(t *testing.T) {
		t.Parallel()

		f := &fakeLedger{failPut: func(string) error { return apiErr{code: "PreconditionFailed", status: 412} }}
		_, err := ledger{api: f, bucket: testBucket}.putVerified(context.Background(), "k", []byte("a"))
		require.ErrorIs(t, err, errRecordExists)
	})
}

func Test_validVersionID(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		v    string
		want bool
	}{
		"S3 の版 ID の形":          {"3sL4kqtJlcpXroDTDmJ.rmSpXd3dIbrHY", true},
		"短い版 ID":               {"v1", true},
		"空の版 ID":               {"", false},
		"版を持たない object の null": {"null", false},
		"空白を含む":                {"a b", false},
		"区切りを含む":               {"a/b", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, validVersionID(c.v))
		})
	}
}

func Test_ledger_putJSON(t *testing.T) {
	t.Parallel()

	t.Run("空白の無い JSON で置く", func(t *testing.T) {
		t.Parallel()

		f := &fakeLedger{}
		require.NoError(t, ledger{api: f, bucket: testBucket}.putJSON(context.Background(), "k", attemptEndRecord{Attempt: 1, Ended: "t"}))
		assert.JSONEq(t, `{"attempt":1,"ended":"t"}`, string(f.body(t, "k")))
		assert.Equal(t, `{"attempt":1,"ended":"t"}`, string(f.body(t, "k")))
	})

	t.Run("符号化できない値は errEncode", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, ledger{api: &fakeLedger{}, bucket: testBucket}.putJSON(context.Background(), "k", func() {}), errEncode)
	})
}

func Test_ledger_get(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		out *s3.GetObjectOutput
		ok  bool
	}{
		"名指した版の中身":   {&s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader([]byte("a"))), VersionId: aws.String("v1")}, true},
		"上限ちょうどの大きさ": {&s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(make([]byte, maxRecord))), VersionId: aws.String("v1")}, true},
		"上限を1バイト超える": {&s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader(make([]byte, maxRecord+1))), VersionId: aws.String("v1")}, false},
		"違う版が返る":     {&s3.GetObjectOutput{Body: io.NopCloser(bytes.NewReader([]byte("a"))), VersionId: aws.String("v2")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := ledger{api: &scriptedLedger{get: c.out}, bucket: testBucket}.get(context.Background(), "k", "v1")
			if c.ok {
				require.NoError(t, err)

				return
			}
			require.ErrorIs(t, err, errRecord)
		})
	}

	t.Run("読めなければ errRecord", func(t *testing.T) {
		t.Parallel()

		_, err := ledger{api: &fakeLedger{}, bucket: testBucket}.get(context.Background(), "k", "v1")
		require.ErrorIs(t, err, errRecord)
	})
}

func Test_ledger_versions(t *testing.T) {
	t.Parallel()

	t.Run("頁を続きの印で辿り、key と唯一の版の組を返す", func(t *testing.T) {
		t.Parallel()

		s := &scriptedLedger{lists: []*s3.ListObjectVersionsOutput{
			{Versions: []s3types.ObjectVersion{version("p/a", "1")}, IsTruncated: aws.Bool(true), NextKeyMarker: aws.String("m0"), NextVersionIdMarker: aws.String("vm0")},
			{Versions: []s3types.ObjectVersion{version("p/b", "2")}, IsTruncated: aws.Bool(false)},
		}}
		got, err := ledger{api: s, bucket: testBucket}.versions(context.Background(), "p/")
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"p/a": "1", "p/b": "2"}, got)
		assert.Equal(t, 2, s.calls)
	})

	for name, lists := range map[string][]*s3.ListObjectVersionsOutput{
		"版が2つの key":      {{Versions: []s3types.ObjectVersion{version("p/a", "1"), version("p/a", "2")}}},
		"削除マーカー":         {{DeleteMarkers: []s3types.DeleteMarkerEntry{{Key: aws.String("p/a")}}}},
		"接頭辞の外の key":     {{Versions: []s3types.ObjectVersion{version("q/a", "1")}}},
		"続きがあるのに続きの印が無い": {{IsTruncated: aws.Bool(true)}},
		"続きの印が進まない":      {{IsTruncated: aws.Bool(true), NextKeyMarker: aws.String("m0")}},
	} {
		t.Run(name+"は errRecord", func(t *testing.T) {
			t.Parallel()

			_, err := ledger{api: loopLedger{&scriptedLedger{lists: lists}}, bucket: testBucket}.versions(context.Background(), "p/")
			require.ErrorIs(t, err, errRecord)
		})
	}

	t.Run("続きの印が進み続けても、上限の頁の数で errRecord", func(t *testing.T) {
		t.Parallel()

		e := &endlessLedger{}
		_, err := ledger{api: e, bucket: testBucket}.versions(context.Background(), "p/")
		require.ErrorIs(t, err, errRecord)
		assert.Equal(t, maxPages, e.calls)
	})

	t.Run("前の頁で版を見た後に続きの印が進まなければ、版を返さずに errRecord", func(t *testing.T) {
		t.Parallel()

		s := &scriptedLedger{lists: []*s3.ListObjectVersionsOutput{
			{Versions: []s3types.ObjectVersion{version("p/a", "1")}, IsTruncated: aws.Bool(true), NextKeyMarker: aws.String("m0"), NextVersionIdMarker: aws.String("vm0")},
			{Versions: []s3types.ObjectVersion{version("p/b", "2")}, IsTruncated: aws.Bool(true), NextKeyMarker: aws.String("m0"), NextVersionIdMarker: aws.String("vm0")},
		}}
		got, err := ledger{api: s, bucket: testBucket}.versions(context.Background(), "p/")
		require.ErrorIs(t, err, errRecord)
		assert.Nil(t, got)
	})

	t.Run("続きの有無の無い頁は、版を返さずに errRecord", func(t *testing.T) {
		t.Parallel()

		s := &scriptedLedger{lists: []*s3.ListObjectVersionsOutput{{Versions: []s3types.ObjectVersion{version("p/a", "1")}}}}
		got, err := ledger{api: s, bucket: testBucket}.versions(context.Background(), "p/")
		require.ErrorIs(t, err, errRecord)
		assert.Nil(t, got)
	})

	t.Run("一覧の AWS のエラーは errRecord", func(t *testing.T) {
		t.Parallel()

		_, err := ledger{api: &scriptedLedger{listErr: apiErr{code: "AccessDenied", status: 403}}, bucket: testBucket}.versions(context.Background(), "p/")
		require.ErrorIs(t, err, errRecord)
	})
}

type loopLedger struct{ *scriptedLedger }

func (l loopLedger) ListObjectVersions(context.Context, *s3.ListObjectVersionsInput, ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error) {
	return l.lists[0], nil
}

func Test_ledger_only(t *testing.T) {
	t.Parallel()

	t.Run("key の唯一の版を読む", func(t *testing.T) {
		t.Parallel()

		f := &fakeLedger{}
		l := ledger{api: f, bucket: testBucket}
		_, err := l.put(context.Background(), "p/a", []byte("a"))
		require.NoError(t, err)
		_, err = l.put(context.Background(), "p/ab", []byte("b"))
		require.NoError(t, err)
		body, v, err := l.only(context.Background(), "p/a")
		require.NoError(t, err)
		assert.Equal(t, []byte("a"), body)
		assert.Equal(t, "v1", v)
	})

	t.Run("key が無ければ errRecordMissing", func(t *testing.T) {
		t.Parallel()

		_, _, err := ledger{api: &fakeLedger{}, bucket: testBucket}.only(context.Background(), "p/a")
		require.ErrorIs(t, err, errRecordMissing)
	})

	t.Run("削除マーカーが在れば errRecord", func(t *testing.T) {
		t.Parallel()

		_, _, err := ledger{api: &fakeLedger{markers: true}, bucket: testBucket}.only(context.Background(), "p/a")
		require.ErrorIs(t, err, errRecord)
	})
}

// endlessLedger は、続きの印を進めながら、いつも続きがあると答える一覧の偽物です。
type endlessLedger struct {
	fakeLedger
	calls int
}

func (e *endlessLedger) ListObjectVersions(context.Context, *s3.ListObjectVersionsInput, ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error) {
	e.calls++

	return &s3.ListObjectVersionsOutput{IsTruncated: aws.Bool(true), NextKeyMarker: aws.String(strconv.Itoa(e.calls))}, nil
}

func Test_addVersions(t *testing.T) {
	t.Parallel()

	t.Run("接頭辞の下の版を足す", func(t *testing.T) {
		t.Parallel()

		found := map[string]string{}
		require.NoError(t, addVersions(found, &s3.ListObjectVersionsOutput{Versions: []s3types.ObjectVersion{version("p/a", "1")}}, "p/"))
		assert.Equal(t, map[string]string{"p/a": "1"}, found)
		require.ErrorIs(t, addVersions(found, &s3.ListObjectVersionsOutput{Versions: []s3types.ObjectVersion{version("p/a", "2")}}, "p/"), errRecord, "前の頁と同じ key")
	})

	for name, out := range map[string]*s3.ListObjectVersionsOutput{
		"削除マーカー":      {DeleteMarkers: []s3types.DeleteMarkerEntry{{Key: aws.String("p/a")}}},
		"接頭辞の外":       {Versions: []s3types.ObjectVersion{version("q/a", "1")}},
		"版 ID が null": {Versions: []s3types.ObjectVersion{version("p/a", "null")}},
	} {
		t.Run(name+"は errRecord", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, addVersions(map[string]string{}, out, "p/"), errRecord)
		})
	}
}

func Test_advanceMarkers(t *testing.T) {
	t.Parallel()

	t.Run("続きが在れば両方の印を進める", func(t *testing.T) {
		t.Parallel()

		in := &s3.ListObjectVersionsInput{}
		more, err := advanceMarkers(in, &s3.ListObjectVersionsOutput{IsTruncated: aws.Bool(true), NextKeyMarker: aws.String("k"), NextVersionIdMarker: aws.String("v")})
		require.NoError(t, err)
		assert.True(t, more)
		assert.Equal(t, [2]string{"k", "v"}, [2]string{aws.ToString(in.KeyMarker), aws.ToString(in.VersionIdMarker)})
	})

	t.Run("続きが無ければ偽", func(t *testing.T) {
		t.Parallel()

		more, err := advanceMarkers(&s3.ListObjectVersionsInput{}, &s3.ListObjectVersionsOutput{IsTruncated: aws.Bool(false)})
		require.NoError(t, err)
		assert.False(t, more)
	})

	for name, c := range map[string]struct {
		in  *s3.ListObjectVersionsInput
		out *s3.ListObjectVersionsOutput
	}{
		"続きの有無が無い": {&s3.ListObjectVersionsInput{}, &s3.ListObjectVersionsOutput{}},
		"印が無い":     {&s3.ListObjectVersionsInput{}, &s3.ListObjectVersionsOutput{IsTruncated: aws.Bool(true)}},
		"印が進まない": {&s3.ListObjectVersionsInput{KeyMarker: aws.String("k"), VersionIdMarker: aws.String("v")},
			&s3.ListObjectVersionsOutput{IsTruncated: aws.Bool(true), NextKeyMarker: aws.String("k"), NextVersionIdMarker: aws.String("v")}},
	} {
		t.Run(name+"は errRecord", func(t *testing.T) {
			t.Parallel()

			_, err := advanceMarkers(c.in, c.out)
			require.ErrorIs(t, err, errRecord)
		})
	}
}
