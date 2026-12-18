package studentremoval

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"testing"

	"four-check-management-system/server/internal/storage"
)

type attachmentFixture struct {
	owner, key, mime string
	image            []byte
}

func (f *attachmentFixture) StudentRecords(context.Context, string, int, int, ...bool) (RecordPage, error) {
	return RecordPage{}, nil
}
func (f *attachmentFixture) SaveStudentRemovalAttachment(_ context.Context, student, actor, id, key, mime string, size int) error {
	f.owner, f.key, f.mime = student, key, mime
	return nil
}
func (f *attachmentFixture) FindStudentRemovalAttachment(_ context.Context, student, actor, id string) (string, string, error) {
	if f.owner != student {
		return "", "", ErrNotFound
	}
	return f.key, f.mime, nil
}
func (f *attachmentFixture) Bucket() string { return "private" }
func (f *attachmentFixture) Put(_ context.Context, key string, body io.Reader, size int64, mime string) (storage.ObjectInfo, error) {
	f.image, _ = io.ReadAll(body)
	return storage.ObjectInfo{Size: size}, nil
}
func (f *attachmentFixture) Open(context.Context, string) (storage.Object, error) {
	return storage.Object{Body: io.NopCloser(bytes.NewReader(f.image))}, nil
}
func (f *attachmentFixture) Stat(context.Context, string) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{}, nil
}
func (f *attachmentFixture) Remove(context.Context, string) error { return nil }
func (f *attachmentFixture) Ready(context.Context) error          { return nil }
func TestAttachmentChecksAndOwnership(t *testing.T) {
	fixture := &attachmentFixture{}
	svc := New(fixture)
	svc.SetObjects(fixture)
	var picture bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if err := png.Encode(&picture, img); err != nil {
		t.Fatal(err)
	}
	attachment, err := svc.Upload(context.Background(), "owner", "actor", &picture)
	if err != nil || attachment.ID == "" {
		t.Fatalf("upload=%+v err=%v", attachment, err)
	}
	if _, _, err = svc.ReadAttachment(context.Background(), "other", "actor", attachment.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other account read = %v", err)
	}
	stream, mime, err := svc.ReadAttachment(context.Background(), "owner", "actor", attachment.ID)
	if err != nil || mime != "image/png" {
		t.Fatalf("owner read mime=%s err=%v", mime, err)
	}
	stream.Close()
	if _, err = svc.Upload(context.Background(), "owner", "actor", bytes.NewBufferString("not an image")); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("invalid image=%v", err)
	}
	if _, err = svc.Upload(context.Background(), "owner", "actor", bytes.NewReader(make([]byte, maxAttachmentBytes+1))); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("oversize=%v", err)
	}
}
