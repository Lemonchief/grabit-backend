package minio

import (
	"bytes"
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

func publicReadPolicy(bucket string) string {
	return fmt.Sprintf(`{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect":    "Allow",
    "Principal": {"AWS": ["*"]},
    "Action":    ["s3:GetObject"],
    "Resource":  ["arn:aws:s3:::%s/*"]
  }]
}`, bucket)
}

type Client struct {
	mc             *minio.Client
	bucket         string
	publicEndpoint string
}

func New(endpoint, accessKey, secretKey, bucket, publicEndpoint string, useSSL bool) (*Client, error) {
	mc, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("minio.New: %w", err)
	}
	return &Client{mc: mc, bucket: bucket, publicEndpoint: publicEndpoint}, nil
}

// EnsureBucket создаёт bucket если его нет и выставляет публичную bucket policy.
func (c *Client) EnsureBucket(ctx context.Context) error {
	exists, err := c.mc.BucketExists(ctx, c.bucket)
	if err != nil {
		return fmt.Errorf("minio BucketExists: %w", err)
	}
	if !exists {
		if err = c.mc.MakeBucket(ctx, c.bucket, minio.MakeBucketOptions{}); err != nil {
			return fmt.Errorf("minio MakeBucket: %w", err)
		}
	}
	if err = c.mc.SetBucketPolicy(ctx, c.bucket, publicReadPolicy(c.bucket)); err != nil {
		return fmt.Errorf("minio SetBucketPolicy: %w", err)
	}
	return nil
}

// UploadMedia загружает медиафайл и возвращает публичный URL.
// Объект хранится по пути: {listingID}/{mediaID}.{ext}
func (c *Client) UploadMedia(ctx context.Context, listingID, mediaID uuid.UUID, contentType string, data []byte) (string, error) {
	ext := extensionFor(contentType)
	objectName := fmt.Sprintf("%s/%s%s", listingID.String(), mediaID.String(), ext)

	_, err := c.mc.PutObject(ctx, c.bucket, objectName,
		bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: contentType},
	)
	if err != nil {
		return "", fmt.Errorf("minio PutObject: %w", err)
	}

	url := fmt.Sprintf("%s/%s/%s", c.publicEndpoint, c.bucket, objectName)
	return url, nil
}

// DeleteMedia удаляет медиафайл по объектному имени.
func (c *Client) DeleteMedia(ctx context.Context, objectName string) error {
	if err := c.mc.RemoveObject(ctx, c.bucket, objectName, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("minio RemoveObject %s: %w", objectName, err)
	}
	return nil
}

var knownExtensions = map[string]string{
	".jpg":  "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".mp4":  "video/mp4",
}

func extensionFor(contentType string) string {
	for ext, ct := range knownExtensions {
		if ct == contentType {
			return ext
		}
	}
	return ".jpg"
}
