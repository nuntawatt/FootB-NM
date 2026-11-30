package storage

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func createTestFileHeader(t *testing.T, filename string, content []byte) *multipart.FileHeader {
	t.Helper()
	body := new(bytes.Buffer)
	writer := multipart.NewWriter(body)

	part, err := writer.CreateFormFile("avatar", filename)
	if err != nil {
		t.Fatalf("failed to create form file: %v", err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatalf("failed to write content: %v", err)
	}
	writer.Close()

	req := httptest.NewRequest("POST", "/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	file, header, err := req.FormFile("avatar")
	if err != nil {
		t.Fatalf("failed to get form file: %v", err)
	}
	file.Close()

	return header
}

func TestUploadAvatarValidation(t *testing.T) {
	store := &Storage{
		bucket:    "test-bucket",
		publicURL: "http://localhost:9000/test-bucket",
	}
	ctx := context.Background()
	userID := uuid.New()

	tests := []struct {
		name        string
		file        *multipart.FileHeader
		wantErrText string
	}{
		{
			name:        "nil file header",
			file:        nil,
			wantErrText: "no file provided",
		},
		{
			name:        "empty file",
			file:        createTestFileHeader(t, "empty.png", []byte{}),
			wantErrText: "file is empty",
		},
		{
			name:        "unsupported file extension",
			file:        createTestFileHeader(t, "document.pdf", []byte("pdf-content")),
			wantErrText: "invalid image format",
		},
		{
			name:        "file exceeds 5MB limit",
			file:        &multipart.FileHeader{Filename: "large.png", Size: 6 * 1024 * 1024},
			wantErrText: "file size exceeds maximum limit",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := store.UploadAvatar(ctx, tt.file, userID)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tt.wantErrText)
			}
			if !strings.Contains(err.Error(), tt.wantErrText) {
				t.Errorf("expected error %q to contain %q", err.Error(), tt.wantErrText)
			}
		})
	}
}

func TestStorageMinioConnection(t *testing.T) {
	cfg := Config{
		Endpoint:  "localhost:9000",
		AccessKey: "minioadmin",
		SecretKey: "minioadmin",
		UseSSL:    false,
		Bucket:    "football-avatars",
		PublicURL: "http://localhost:9000/football-avatars",
	}

	store, err := New(cfg)
	if err != nil {
		t.Skipf("skipping test: minio client init error: %v", err)
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// ตรวจสอบว่า MinIO Server ทำงานอยู่จริงหรือไม่ก่อนรัน Integration Test
	if _, err := store.client.BucketExists(ctx, cfg.Bucket); err != nil {
		t.Skipf("skipping test: minio server not reachable: %v", err)
		return
	}

	header := createTestFileHeader(t, "test-avatar.png", []byte("fake-png-data"))
	userID := uuid.New()

	url, err := store.UploadAvatar(ctx, header, userID)
	if err != nil {
		t.Fatalf("failed to upload avatar: %v", err)
	}

	if url == "" || !strings.Contains(url, userID.String()) {
		t.Errorf("expected valid avatar URL containing user ID, got %q", url)
	}
}
