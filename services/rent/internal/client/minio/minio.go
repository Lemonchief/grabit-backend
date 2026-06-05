package minio

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/cors"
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
	presignMC      *minio.Client
	bucket         string
	publicEndpoint string
	corsOrigins    []string
}

func New(endpoint, accessKey, secretKey, bucket, publicEndpoint string, useSSL bool, corsOrigins []string) (*Client, error) {
	mc, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("minio.New: %w", err)
	}

	pub, err := url.Parse(publicEndpoint)
	if err != nil {
		return nil, fmt.Errorf("minio.New: parse publicEndpoint: %w", err)
	}
	presignMC, err := minio.New(pub.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: pub.Scheme == "https",
	})
	if err != nil {
		return nil, fmt.Errorf("minio.New: presign: %w", err)
	}

	return &Client{mc: mc, presignMC: presignMC, bucket: bucket, publicEndpoint: publicEndpoint, corsOrigins: corsOrigins}, nil
}

// URL строит публичный URL из objectKey.
// Если objectKey уже является полным URL (dev seed-заглушки), возвращает его как есть.
func (c *Client) URL(objectKey string) string {
	if strings.HasPrefix(objectKey, "https://") || strings.HasPrefix(objectKey, "http://") {
		return objectKey
	}
	return fmt.Sprintf("%s/%s/%s", c.publicEndpoint, c.bucket, objectKey)
}

// EnsureBucket создаёт bucket если его нет, выставляет публичную bucket policy и CORS.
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
	if len(c.corsOrigins) > 0 {
		corsConfig := cors.NewConfig([]cors.Rule{{
			AllowedOrigin: c.corsOrigins,
			AllowedMethod: []string{"PUT", "GET", "HEAD"},
			AllowedHeader: []string{"*"},
			ExposeHeader:  []string{"ETag"},
			MaxAgeSeconds: 86400,
		}})
		if err = c.mc.SetBucketCors(ctx, c.bucket, corsConfig); err != nil {
			return fmt.Errorf("minio SetBucketCors: %w", err)
		}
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

// GenerateVideoUploadURL возвращает presigned PUT URL для прямой загрузки видео в MinIO (TTL 15 мин).
// URL подписывается через presignMC (сконфигурирован с publicEndpoint), поэтому host в подписи
// совпадает с тем, что клиент отправит в заголовке Host — SigV4-валидация проходит успешно.
func (c *Client) GenerateVideoUploadURL(ctx context.Context, objectKey string) (string, error) {
	u, err := c.presignMC.PresignedPutObject(ctx, c.bucket, objectKey, 15*time.Minute)
	if err != nil {
		return "", fmt.Errorf("minio PresignedPutObject: %w", err)
	}
	return u.String(), nil
}

// ObjectExists проверяет наличие объекта в MinIO через StatObject.
func (c *Client) ObjectExists(ctx context.Context, objectKey string) (bool, error) {
	_, err := c.mc.StatObject(ctx, c.bucket, objectKey, minio.StatObjectOptions{})
	if err != nil {
		errResp := minio.ToErrorResponse(err)
		if errResp.Code == "NoSuchKey" {
			return false, nil
		}
		return false, fmt.Errorf("minio StatObject %s: %w", objectKey, err)
	}
	return true, nil
}
