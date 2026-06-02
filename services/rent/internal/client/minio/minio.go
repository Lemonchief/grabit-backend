package minio

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var allowedTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"video/mp4":  ".mp4",
}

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

// URL строит публичный URL из objectKey.
// Если objectKey уже является полным URL (dev seed-заглушки), возвращает его как есть.
func (c *Client) URL(objectKey string) string {
	if strings.HasPrefix(objectKey, "https://") || strings.HasPrefix(objectKey, "http://") {
		return objectKey
	}
	return fmt.Sprintf("%s/%s/%s", c.publicEndpoint, c.bucket, objectKey)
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

// UploadMedia загружает медиафайл и возвращает objectKey.
// Тип определяется по magic bytes, не по заголовку запроса.
// Объект хранится по пути: {listingID}/{mediaID}.{ext}
func (c *Client) UploadMedia(ctx context.Context, listingID, mediaID uuid.UUID, data []byte) (string, error) {
	contentType := http.DetectContentType(data)
	ext, ok := allowedTypes[contentType]
	if !ok {
		return "", fmt.Errorf("unsupported media type: %s", contentType)
	}

	objectKey := fmt.Sprintf("%s/%s%s", listingID.String(), mediaID.String(), ext)
	_, err := c.mc.PutObject(ctx, c.bucket, objectKey,
		bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: contentType},
	)
	if err != nil {
		return "", fmt.Errorf("minio PutObject: %w", err)
	}
	return objectKey, nil
}

// DeleteMedia удаляет медиафайл по objectKey.
func (c *Client) DeleteMedia(ctx context.Context, objectKey string) error {
	if err := c.mc.RemoveObject(ctx, c.bucket, objectKey, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("minio RemoveObject %s: %w", objectKey, err)
	}
	return nil
}
