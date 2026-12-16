package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go/middleware"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// maxRecord は、記録1つの大きさの上限です。
const maxRecord = 1 << 20

// 続きのトークンが尽きない応答でも一覧取得を打ち切る。
const maxPages = 1000

// ledger は、証跡の Bucket の記録の読み書きです（ADR-0606 決定16）。書き込みは `If-None-Match: *` で、既に在る key を
// 上書きしない。記録は版 ID を添えて読み、最新版だけを読まない。
type ledger struct {
	api    ledgerAPI
	bucket string
}

// validVersionID は、S3 の版 ID として受ける形かを返します。空と、版を持たない object の "null" を拒む。Put の応答・
// 起動の入力・一覧で同じ判定を使う。
func validVersionID(v string) bool {
	return v != "null" && versionIDPattern.MatchString(v)
}

// plan の role は記録の鍵で復号できない。apply が指定の版を読み、digest を照合する。既存の記録の照合は呼び出し側が担う。
func (l ledger) put(ctx context.Context, key string, body []byte) (string, error) {
	if len(body) > maxRecord {
		return "", xerrors.Wrapf(errRecord, "%s: %d バイトを超えるので置きません", key, maxRecord)
	}
	out, err := l.api.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(l.bucket), Key: aws.String(key), Body: bytes.NewReader(body),
		IfNoneMatch: aws.String("*"), ContentType: aws.String("application/json"),
		ChecksumAlgorithm: types.ChecksumAlgorithmSha256,
	})
	if err != nil {
		r := classify(err, middleware.Metadata{})
		if r.Status == http.StatusPreconditionFailed || r.Status == http.StatusConflict {
			return "", xerrors.Wrapf(errRecordExists, "%s", key)
		}

		return "", xerrors.Wrapf(awsError(errRecord, "S3", "PutObject", err), "%s", key)
	}
	version := aws.ToString(out.VersionId)
	if !validVersionID(version) {
		return "", xerrors.Wrapf(errRecord, "%s: 版 ID が返りません（版を持たない Bucket です）", key)
	}

	return version, nil
}

func (l ledger) putVerified(ctx context.Context, key string, body []byte) (string, error) {
	version, err := l.put(ctx, key, body)
	if err != nil {
		return "", err
	}
	back, err := l.get(ctx, key, version)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(back, body) {
		return "", xerrors.Wrapf(errRecord, "%s: 読み直した中身が置いた中身と違います", key)
	}

	return version, nil
}

func (l ledger) putJSON(ctx context.Context, key string, v any) error {
	body, err := canonicalJSON(v)
	if err != nil {
		return err
	}
	_, err = l.putVerified(ctx, key, body)

	return err
}

func (l ledger) get(ctx context.Context, key, version string) ([]byte, error) {
	out, err := l.api.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(l.bucket), Key: aws.String(key), VersionId: aws.String(version)})
	if err != nil {
		return nil, xerrors.Wrapf(awsError(errRecord, "S3", "GetObject", err), "%s", key)
	}
	defer func() { _ = out.Body.Close() }()
	if aws.ToString(out.VersionId) != version {
		return nil, xerrors.Wrapf(errRecord, "%s: 名指した版 %s と違う版が返りました", key, version)
	}
	body, err := io.ReadAll(io.LimitReader(out.Body, maxRecord+1))
	if err != nil {
		return nil, xerrors.Wrapf(errRecord, "%s: 本体を読めません", key)
	}
	if len(body) > maxRecord {
		return nil, xerrors.Wrapf(errRecord, "%s: %d バイトを超えます", key, maxRecord)
	}

	return body, nil
}

// versions は、prefix の下の key と、その唯一の版 ID の組を返します。版が2つ以上の key・削除マーカー・空の key か版 ID
// は、書き込みの強制が破れているか応答が欠けているので errRecord です。頁は続きの印が進む間、maxPages まで読み、
// IsTruncated の無い応答と、進まない続きの印は errRecord にする（読み切ったと決めない）。
func (l ledger) versions(ctx context.Context, prefix string) (map[string]string, error) {
	found := map[string]string{}
	in := &s3.ListObjectVersionsInput{Bucket: aws.String(l.bucket), Prefix: aws.String(prefix)}
	for pages := 1; pages <= maxPages; pages++ {
		out, err := l.api.ListObjectVersions(ctx, in)
		if err != nil {
			return nil, awsError(errRecord, "S3", "ListObjectVersions", err)
		}
		if err := addVersions(found, out, prefix); err != nil {
			return nil, err
		}
		more, err := advanceMarkers(in, out)
		if err != nil {
			return nil, err
		}
		if !more {
			return found, nil
		}
	}

	return nil, xerrors.Wrapf(errRecord, "一覧が %d 頁で尽きません", maxPages)
}

// addVersions は、一覧の1頁の版を found に足します。削除マーカー、接頭辞の外の key、版 ID の無い版、版が2つ以上の key
// は errRecord です。
func addVersions(found map[string]string, out *s3.ListObjectVersionsOutput, prefix string) error {
	if len(out.DeleteMarkers) > 0 {
		return xerrors.Wrap(errRecord, "削除マーカーがあります")
	}
	for _, v := range out.Versions {
		key, version := aws.ToString(v.Key), aws.ToString(v.VersionId)
		if !strings.HasPrefix(key, prefix) || !validVersionID(version) {
			return xerrors.Wrap(errRecord, "接頭辞の外の key か、版 ID の無い版が返りました")
		}
		if _, dup := found[key]; dup {
			return xerrors.Wrap(errRecord, "版が2つ以上の key があります")
		}
		found[key] = version
	}

	return nil
}

// advanceMarkers は、続きが在れば次の頁の印を in に置いて真を返します。続きの有無が無い応答と、続きが在るのに印が
// 無いか進まない応答は errRecord です。
func advanceMarkers(in *s3.ListObjectVersionsInput, out *s3.ListObjectVersionsOutput) (bool, error) {
	if out.IsTruncated == nil {
		return false, xerrors.Wrap(errRecord, "一覧の応答に続きの有無がありません")
	}
	if !*out.IsTruncated {
		return false, nil
	}
	nextKey, nextVersion := aws.ToString(out.NextKeyMarker), aws.ToString(out.NextVersionIdMarker)
	if nextKey == "" || (nextKey == aws.ToString(in.KeyMarker) && nextVersion == aws.ToString(in.VersionIdMarker)) {
		return false, xerrors.Wrap(errRecord, "続きがあるのに続きの印が無いか進みません")
	}
	in.KeyMarker, in.VersionIdMarker = out.NextKeyMarker, out.NextVersionIdMarker

	return true, nil
}

func (l ledger) only(ctx context.Context, key string) ([]byte, string, error) {
	vs, err := l.versions(ctx, key)
	if err != nil {
		return nil, "", err
	}
	version, ok := vs[key]
	if !ok {
		return nil, "", xerrors.Wrapf(errRecordMissing, "%s", key)
	}
	body, err := l.get(ctx, key, version)

	return body, version, err
}
