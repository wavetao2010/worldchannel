package file

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"strings"

	"worldchannel/apps/server/internal/domain/model"
	"worldchannel/apps/server/internal/platform/id"
)

type Service struct {
	ids         *id.Generator
	uploadMaxMB int
	endpoint    string
	bucket      string
}

func NewService(ids *id.Generator, uploadMaxMB int, endpoint, bucket string) *Service {
	return &Service{ids: ids, uploadMaxMB: uploadMaxMB, endpoint: endpoint, bucket: bucket}
}

func (s *Service) PresignUpload(ctx context.Context, req model.PresignUploadRequest) (model.PresignUploadResponse, error) {
	_ = ctx

	if strings.TrimSpace(req.FileName) == "" || strings.TrimSpace(req.ContentType) == "" || req.SizeBytes <= 0 {
		return model.PresignUploadResponse{}, fmt.Errorf("validate upload request: %w", model.ErrInvalidInput)
	}
	if req.SizeBytes > int64(s.uploadMaxMB)*1024*1024 {
		return model.PresignUploadResponse{}, fmt.Errorf("file too large: %w", model.ErrInvalidInput)
	}

	fileID := s.ids.New("file")
	baseURL, err := url.Parse(s.endpoint)
	if err != nil {
		return model.PresignUploadResponse{}, fmt.Errorf("parse s3 endpoint: %w", err)
	}
	baseURL.Path = path.Join(baseURL.Path, s.bucket, fileID, path.Base(req.FileName))

	return model.PresignUploadResponse{
		FileID:    fileID,
		UploadURL: baseURL.String(),
		Method:    "PUT",
		Headers: map[string]string{
			"Content-Type": req.ContentType,
		},
	}, nil
}
