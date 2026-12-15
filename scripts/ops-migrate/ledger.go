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

// maxPages は、一覧の頁の数の上限です。続きの token が尽きない応答で回り続けない。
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

// put は、key に body を `If-None-Match: *` で置き、返った版 ID を返します。読み直さない（plan の role は記録の鍵で
// 復号できない。版の中身は apply が版 ID で読んで digest で照らす）。maxRecord を超える本体は送らずに errRecord、key が
// 既に在れば errRecordExists で、成功とみなさない（既存の内容を照らすのは呼び手）。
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

// putVerified は、put した版を版 ID で読み直し、同じ中身であることを確かめます。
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

// putJSON は、v を空白の無い JSON にして putVerified します。
func (l ledger) putJSON(ctx context.Context, key string, v any) error {
	body, err := canonicalJSON(v)
	if err != nil {
		return err
	}
	_, err = l.putVerified(ctx, key, body)

	return err
}

// get は、key の版 version を読みます。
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
	for pages := 1; ; pages++ {
		if pages > maxPages {
			return nil, xerrors.Wrapf(errRecord, "一覧が %d 頁で尽きません", maxPages)
		}
		out, err := l.api.ListObjectVersions(ctx, in)
		if err != nil {
			return nil, awsError(errRecord, "S3", "ListObjectVersions", err)
		}
		if len(out.DeleteMarkers) > 0 {
			return nil, xerrors.Wrap(errRecord, "削除マーカーがあります")
		}
		for _, v := range out.Versions {
			key, version := aws.ToString(v.Key), aws.ToString(v.VersionId)
			if !strings.HasPrefix(key, prefix) || !validVersionID(version) {
				return nil, xerrors.Wrap(errRecord, "接頭辞の外の key か、版 ID の無い版が返りました")
			}
			if _, dup := found[key]; dup {
				return nil, xerrors.Wrap(errRecord, "版が2つ以上の key があります")
			}
			found[key] = version
		}
		if out.IsTruncated == nil {
			return nil, xerrors.Wrap(errRecord, "一覧の応答に続きの有無がありません")
		}
		if !*out.IsTruncated {
			return found, nil
		}
		nextKey, nextVersion := aws.ToString(out.NextKeyMarker), aws.ToString(out.NextVersionIdMarker)
		if nextKey == "" || (nextKey == aws.ToString(in.KeyMarker) && nextVersion == aws.ToString(in.VersionIdMarker)) {
			return nil, xerrors.Wrap(errRecord, "続きがあるのに続きの印が無いか進みません")
		}
		in.KeyMarker, in.VersionIdMarker = out.NextKeyMarker, out.NextVersionIdMarker
	}
}

// only は、key の唯一の版を読みます。key が無ければ errRecordMissing です。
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
