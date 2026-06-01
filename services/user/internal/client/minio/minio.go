package minio

import (
	"bytes"
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var allowedTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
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

// URL строит публичный URL из objectKey: {publicEndpoint}/{bucket}/{objectKey}
func (c *Client) URL(objectKey string) string {
	return fmt.Sprintf("%s/%s/%s", c.publicEndpoint, c.bucket, objectKey)
}

// EnsureBucket создаёт bucket если его нет и выставляет публичную bucket policy.
// Вызывается при старте сервиса — идемпотентно.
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

// UploadAvatar загружает аватар в MinIO и возвращает objectKey.
// Тип определяется по magic bytes, не по заголовку запроса.
// Объект хранится по пути: {userID}/avatar.{ext}
func (c *Client) UploadAvatar(ctx context.Context, userID uuid.UUID, data []byte) (string, error) {
	contentType := http.DetectContentType(data)
	ext, ok := allowedTypes[contentType]
	if !ok {
		return "", fmt.Errorf("unsupported media type: %s", contentType)
	}

	objectKey := fmt.Sprintf("%s/avatar%s", userID.String(), ext)
	_, err := c.mc.PutObject(ctx, c.bucket, objectKey,
		bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: contentType},
	)
	if err != nil {
		return "", fmt.Errorf("minio PutObject: %w", err)
	}
	return objectKey, nil
}

// DeleteAvatar удаляет все объекты аватара пользователя (все расширения).
func (c *Client) DeleteAvatar(ctx context.Context, userID uuid.UUID) error {
	prefix := userID.String() + "/avatar"
	for ext := range allowedTypes {
		if err := c.mc.RemoveObject(ctx, c.bucket, prefix+ext, minio.RemoveObjectOptions{}); err != nil {
			return fmt.Errorf("minio RemoveObject %s: %w", prefix+ext, err)
		}
	}
	return nil
}
