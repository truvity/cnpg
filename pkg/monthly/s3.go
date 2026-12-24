// Copyright 2026 Truvity B.V.. All rights reserved.
// SPDX-License-Identifier: MIT

package monthly

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const (
	// singleCopyMax is the largest object CopyObject takes.
	singleCopyMax = 5 << 30
	copyPartSize  = 512 << 20
)

// S3Store is the Store over the S3 API. It sends no encryption and no lock
// header: the destination bucket's own defaults apply to what it writes.
type S3Store struct{ client *s3.Client }

// NewS3Store returns a store that uses the SDK's default credential chain (on
// EKS: Pod Identity). endpoint is empty for AWS.
func NewS3Store(ctx context.Context, region, endpoint string) (*S3Store, error) {
	var loads []func(*config.LoadOptions) error
	if region != "" {
		loads = append(loads, config.WithRegion(region))
	}

	cfg, err := config.LoadDefaultConfig(ctx, loads...)
	if err != nil {
		return nil, fmt.Errorf("load AWS configuration: %w", err)
	}

	if cfg.Region == "" {
		return nil, errors.New("no region: pass --region or set AWS_REGION")
	}

	return &S3Store{client: s3.NewFromConfig(cfg, func(o *s3.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
			o.UsePathStyle = true
		}
	})}, nil
}

func notFound(err error) bool {
	var re *awshttp.ResponseError

	return errors.As(err, &re) && re.HTTPStatusCode() == 404
}

// List implements Store.
func (s *S3Store) List(ctx context.Context, bucket, prefix string) ([]Object, error) {
	var out []Object

	p := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Prefix: aws.String(prefix)})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, err
		}

		for _, o := range page.Contents {
			out = append(out, Object{Key: aws.ToString(o.Key), Size: aws.ToInt64(o.Size)})
		}
	}

	return out, nil
}

// Head implements Store.
func (s *S3Store) Head(ctx context.Context, bucket, key string) (int64, error) {
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if notFound(err) {
		return 0, ErrNotFound
	}

	if err != nil {
		return 0, err
	}

	return aws.ToInt64(out.ContentLength), nil
}

// Get implements Store.
func (s *S3Store) Get(ctx context.Context, bucket, key string) ([]byte, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if notFound(err) {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, err
	}

	defer func() { _ = out.Body.Close() }()

	return io.ReadAll(io.LimitReader(out.Body, 16<<20))
}

// Put implements Store.
func (s *S3Store) Put(ctx context.Context, bucket, key string, body []byte) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Body: bytes.NewReader(body)})

	return err
}

// copySource is the x-amz-copy-source value: URL-encoded, the slashes kept.
func copySource(bucket, key string) string {
	parts := strings.Split(key, "/")
	for i := range parts {
		parts[i] = url.QueryEscape(parts[i])
		parts[i] = strings.ReplaceAll(parts[i], "+", "%20")
	}

	return bucket + "/" + strings.Join(parts, "/")
}

// Copy implements Store: CopyObject, or a multipart copy above 5 GiB. Tags are
// not carried over, so the writer needs no tagging permission.
func (s *S3Store) Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string, size int64) error {
	source := aws.String(copySource(srcBucket, srcKey))

	if size <= singleCopyMax {
		_, err := s.client.CopyObject(ctx, &s3.CopyObjectInput{
			Bucket: aws.String(dstBucket), Key: aws.String(dstKey), CopySource: source,
			TaggingDirective: types.TaggingDirectiveReplace,
		})

		return err
	}

	up, err := s.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: aws.String(dstBucket), Key: aws.String(dstKey)})
	if err != nil {
		return err
	}

	var parts []types.CompletedPart

	for n, off := int32(1), int64(0); off < size; n, off = n+1, off+copyPartSize {
		last := min(off+copyPartSize, size) - 1

		out, err := s.client.UploadPartCopy(ctx, &s3.UploadPartCopyInput{
			Bucket: aws.String(dstBucket), Key: aws.String(dstKey), UploadId: up.UploadId, PartNumber: aws.Int32(n),
			CopySource: source, CopySourceRange: aws.String(fmt.Sprintf("bytes=%d-%d", off, last)),
		})
		if err != nil {
			_, aerr := s.client.AbortMultipartUpload(context.WithoutCancel(ctx), &s3.AbortMultipartUploadInput{
				Bucket: aws.String(dstBucket), Key: aws.String(dstKey), UploadId: up.UploadId,
			})

			return errors.Join(err, aerr)
		}

		parts = append(parts, types.CompletedPart{ETag: out.CopyPartResult.ETag, PartNumber: aws.Int32(n)})
	}

	_, err = s.client.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: aws.String(dstBucket), Key: aws.String(dstKey), UploadId: up.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
	})

	return err
}
