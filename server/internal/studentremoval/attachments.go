package studentremoval

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"time"

	"four-check-management-system/server/internal/storage"
	"github.com/google/uuid"
)

const maxAttachmentBytes = 5 << 20

type attachmentRepository interface {
	SaveStudentRemovalAttachment(context.Context, string, string, string, string, string, int) error
	FindStudentRemovalAttachment(context.Context, string, string, string) (string, string, error)
}

func (s *Service) SetObjects(objects storage.ObjectStorage) { s.objects = objects }

// Upload validates the whole image before storing it in the private bucket.
func (s *Service) Upload(ctx context.Context, studentID, actorID string, body io.Reader) (Attachment, error) {
	var result Attachment
	repo, ok := s.repo.(attachmentRepository)
	if !ok || s.objects == nil {
		return result, errors.New("attachment service unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(body, maxAttachmentBytes+1))
	if err != nil {
		return result, err
	}
	if len(data) == 0 || len(data) > maxAttachmentBytes {
		return result, ErrInvalidRequest
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") || config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > 40000000 {
		return result, ErrInvalidRequest
	}
	_, decodedFormat, err := image.Decode(bytes.NewReader(data))
	if err != nil || decodedFormat != format {
		return result, ErrInvalidRequest
	}
	id := uuid.NewString()
	key := "student-removal/" + uuid.NewString()
	mime := "image/" + format
	if _, err = s.objects.Put(ctx, key, bytes.NewReader(data), int64(len(data)), mime); err != nil {
		return result, err
	}
	if err = repo.SaveStudentRemovalAttachment(ctx, studentID, actorID, id, key, mime, len(data)); err != nil {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer stop()
		cleanupErr := s.objects.Remove(cleanup, key)
		return result, errors.Join(err, cleanupErr)
	}
	return Attachment{ID: id}, nil
}
func (s *Service) ReadAttachment(ctx context.Context, studentID, actorID, id string) (io.ReadCloser, string, error) {
	repo, ok := s.repo.(attachmentRepository)
	if !ok || s.objects == nil {
		return nil, "", errors.New("attachment service unavailable")
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, "", ErrInvalidRequest
	}
	key, mime, err := repo.FindStudentRemovalAttachment(ctx, studentID, actorID, id)
	if err != nil {
		return nil, "", err
	}
	object, err := s.objects.Open(ctx, key)
	if err != nil {
		return nil, "", err
	}
	return object.Body, mime, nil
}
