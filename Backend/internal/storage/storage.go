package storage

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

const (
	defaultEndpoint   = "localhost:9000"
	defaultBucket     = "football-avatars"
	defaultTimeout    = 5 * time.Second
	maxAvatarFileSize = 5 * 1024 * 1024 // 5 MB
)

var allowedImageTypes = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".gif":  "image/gif",
}

type Storage struct {
	client    *minio.Client
	bucket    string
	publicURL string
}

type Config struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	UseSSL    bool
	Bucket    string
	PublicURL string
}

// สร้าง Storage client ที่รองรับทั้ง MinIO และ S3-compatible cloud storage
func New(cfg Config) (*Storage, error) {
	if cfg.Endpoint == "" {
		cfg.Endpoint = defaultEndpoint
	}
	if cfg.Bucket == "" {
		cfg.Bucket = defaultBucket
	}
	if cfg.PublicURL == "" {
		scheme := "http"
		if cfg.UseSSL {
			scheme = "https"
		}
		cfg.PublicURL = fmt.Sprintf("%s://%s/%s", scheme, cfg.Endpoint, cfg.Bucket)
	}

	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("initialize storage client: %w", err)
	}

	s := &Storage{
		client:    client,
		bucket:    cfg.Bucket,
		publicURL: strings.TrimRight(cfg.PublicURL, "/"),
	}

	ctx, cancel := context.WithTimeout(context.Background(), defaultTimeout)
	defer cancel()

	if err := s.ensureBucket(ctx); err != nil {
		slog.Warn("storage ensureBucket failed, will retry on upload", "bucket", s.bucket, "err", err)
	}

	return s, nil
}

func (s *Storage) ensureBucket(ctx context.Context) error {
	exists, err := s.client.BucketExists(ctx, s.bucket)
	if err != nil {
		return err
	}
	if !exists {
		if err := s.client.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{}); err != nil {
			return err
		}
		slog.Info("storage: bucket created", "bucket", s.bucket)
	}

	policy := fmt.Sprintf(`{
		"Version": "2012-10-17",
		"Statement": [
			{
				"Effect": "Allow",
				"Principal": {"AWS": ["*"]},
				"Action": ["s3:GetObject"],
				"Resource": ["arn:aws:s3:::%s/*"]
			}
		]
	}`, s.bucket)

	if err := s.client.SetBucketPolicy(ctx, s.bucket, policy); err != nil {
		slog.Warn("storage: failed to set public bucket policy", "bucket", s.bucket, "err", err)
	}

	return nil
}

// ตรวจสอบความถูกต้องและอัปโหลดรูปภาพโปรไฟล์ขึ้น Object Storage
func (s *Storage) UploadAvatar(ctx context.Context, file *multipart.FileHeader, userID uuid.UUID) (string, error) {
	if file == nil {
		return "", errors.New("no file provided")
	}

	if file.Size <= 0 {
		return "", errors.New("file is empty")
	}

	if file.Size > maxAvatarFileSize {
		return "", fmt.Errorf("file size exceeds maximum limit of 5MB (%d bytes)", file.Size)
	}

	ext := strings.ToLower(filepath.Ext(file.Filename))
	contentType, ok := allowedImageTypes[ext]
	if !ok {
		return "", fmt.Errorf("invalid image format %q: only jpg, jpeg, png, webp, and gif are allowed", ext)
	}

	src, err := file.Open()
	if err != nil {
		return "", fmt.Errorf("open uploaded file: %w", err)
	}
	defer src.Close()

	objectName := fmt.Sprintf("avatars/%s-%d%s", userID.String(), time.Now().Unix(), ext)

	_, err = s.client.PutObject(ctx, s.bucket, objectName, src, file.Size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return "", fmt.Errorf("upload image to storage: %w", err)
	}

	return fmt.Sprintf("%s/%s", s.publicURL, objectName), nil
}
