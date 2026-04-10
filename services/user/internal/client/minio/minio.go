package minio

import (
	"bytes"
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// publicReadPolicy — bucket policy разрешающая публичное чтение всех объектов.
// Используется для бакета с аватарами: клиенты открывают фото напрямую по URL.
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
	// Выставляем policy при каждом старте — если кто-то сбросил, она восстановится.
	if err = c.mc.SetBucketPolicy(ctx, c.bucket, publicReadPolicy(c.bucket)); err != nil {
		return fmt.Errorf("minio SetBucketPolicy: %w", err)
	}
	return nil
}

// UploadAvatar загружает аватар в MinIO и возвращает публичный URL.
// Объект хранится по пути: avatars/{userID}/avatar.{ext}
func (c *Client) UploadAvatar(ctx context.Context, userID uuid.UUID, contentType string, data []byte) (string, error) {
	ext := extensionFor(contentType)
	objectName := fmt.Sprintf("%s/avatar%s", userID.String(), ext)

	_, err := c.mc.PutObject(ctx, c.bucket, objectName,
		bytes.NewReader(data), int64(len(data)),
		minio.PutObjectOptions{ContentType: contentType},
	)
	if err != nil {
		return "", fmt.Errorf("minio PutObject: %w", err)
	}

	// Формируем публичный URL: {publicEndpoint}/{bucket}/{objectName}
	url := fmt.Sprintf("%s/%s/%s", c.publicEndpoint, c.bucket, objectName)
	return url, nil
}

// DeleteAvatar удаляет все объекты аватара пользователя (все расширения).
func (c *Client) DeleteAvatar(ctx context.Context, userID uuid.UUID) error {
	prefix := userID.String() + "/avatar"
	for ext := range knownExtensions {
		objectName := prefix + ext
		// RemoveObject не возвращает ошибку если объект не существует
		if err := c.mc.RemoveObject(ctx, c.bucket, objectName, minio.RemoveObjectOptions{}); err != nil {
			return fmt.Errorf("minio RemoveObject %s: %w", objectName, err)
		}
	}
	return nil
}

var knownExtensions = map[string]string{
	".jpg":  "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
}

func extensionFor(contentType string) string {
	for ext, ct := range knownExtensions {
		if ct == contentType {
			return ext
		}
	}
	return ".jpg"
}
