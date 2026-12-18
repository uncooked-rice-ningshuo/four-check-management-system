package documentpreview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"os/exec"
	"testing"
	"time"

	"four-check-management-system/server/internal/reportoutput"
	"four-check-management-system/server/internal/storage"
	"github.com/google/uuid"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type rasterPreviewRepository struct {
	item        Item
	word        []byte
	renderCalls int
}

func (r *rasterPreviewRepository) Documents(_ context.Context, _ bool, student, id string, _, _ int) ([]Item, int, error) {
	if (student != "" && student != "owner") || id != r.item.ID {
		return nil, 0, nil
	}
	return []Item{r.item}, 1, nil
}

func (r *rasterPreviewRepository) DocumentWord(_ context.Context, _ bool, _ Item) ([]byte, error) {
	r.renderCalls++
	return r.word, nil
}

func TestDocumentPreviewRealConversionAndMinIO(t *testing.T) {
	endpoint := os.Getenv("TEST_MINIO_ENDPOINT")
	accessKey := os.Getenv("TEST_MINIO_ACCESS_KEY")
	secretKey := os.Getenv("TEST_MINIO_SECRET_KEY")
	if endpoint == "" || accessKey == "" || secretKey == "" {
		t.Skip("requires disposable TEST_MINIO settings")
	}
	for _, tool := range []string{"soffice", "pdftoppm"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("preview integration requires %s: %v", tool, err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	useTLS := os.Getenv("TEST_MINIO_USE_TLS") == "true"
	client, err := minio.New(endpoint, &minio.Options{Creds: credentials.NewStaticV4(accessKey, secretKey, ""), Secure: useTLS})
	if err != nil {
		t.Fatal(err)
	}
	bucket := "document-preview-" + uuid.NewString()
	if err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		for entry := range client.ListObjects(cleanup, bucket, minio.ListObjectsOptions{Recursive: true}) {
			if entry.Err != nil {
				t.Error(entry.Err)
				continue
			}
			if err := client.RemoveObject(cleanup, bucket, entry.Key, minio.RemoveObjectOptions{}); err != nil {
				t.Error(err)
			}
		}
		if err := client.RemoveBucket(cleanup, bucket); err != nil {
			t.Error(err)
		}
	})
	objects, err := storage.NewMinIO(storage.MinIOConfig{
		Endpoint: endpoint, AccessKey: accessKey, SecretKey: secretKey, Bucket: bucket,
		UseTLS: useTLS, ConnectTimeout: 3 * time.Second, OperationTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	toWord := func(document string) []byte {
		t.Helper()
		data, err := reportoutput.RenderDisciplineOutput(json.RawMessage(document), nil,
			time.Date(2026, time.December, 19, 0, 0, 0, 0, time.UTC), "letterhead")
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	repo := &rasterPreviewRepository{
		item: Item{ID: uuid.NewString(), Version: uuid.NewString()},
		word: toWord(`{"schemaVersion":2,"content":[{"type":"paragraph","content":[{"type":"text","text":"虚构处分决定 Alpha"}]}]}`),
	}
	service := New(repo, objects)
	readFirstPage := func(version string) []byte {
		t.Helper()
		_, data, err := service.Read(ctx, false, "owner", repo.item.ID, version, 1)
		if err != nil {
			t.Fatal(err)
		}
		image, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("raster does not decode: %v", err)
		}
		if width, height := image.Bounds().Dx(), image.Bounds().Dy(); width < 1 || width > 2200 || height != 2200 {
			t.Fatalf("unexpected image dimensions: %d×%d", width, height)
		}
		return data
	}
	manifest, _, err := service.Read(ctx, false, "owner", repo.item.ID, "", 0)
	if err != nil || manifest.PageCount != 1 || manifest.Version != repo.item.Version {
		t.Fatalf("initial manifest: %+v %v", manifest, err)
	}
	firstPage := readFirstPage(manifest.Version)
	if _, _, err := service.Read(ctx, false, "peer", repo.item.ID, manifest.Version, 1); !errors.Is(err, storage.ErrObjectMissing) {
		t.Fatalf("non-owner read a cached page: %v", err)
	}
	if _, _, err := service.Read(ctx, false, "owner", repo.item.ID, "", 0); err != nil || repo.renderCalls != 1 {
		t.Fatalf("cached manifest regenerated a complete preview: %v, calls=%d", err, repo.renderCalls)
	}

	// A lost object must be recoverable even when the version did not change.
	key := pageKey("document-previews/discipline/"+repo.item.ID, manifest, 1)
	if err := objects.Remove(ctx, key); err != nil {
		t.Fatal(err)
	}
	repaired, _, err := service.Read(ctx, false, "owner", repo.item.ID, "", 0)
	if err != nil || repaired != manifest || repo.renderCalls != 2 {
		t.Fatalf("repair did not regenerate current preview: %+v %v, calls=%d", repaired, err, repo.renderCalls)
	}
	readFirstPage(repaired.Version)

	// A reader must refresh its manifest before seeing a replacement document.
	repo.item.Version = uuid.NewString()
	repo.word = toWord(`{"schemaVersion":2,"content":[{"type":"paragraph","content":[{"type":"text","text":"虚构更正版 BBBBBBBBBBBB"}]}]}`)
	if _, _, err := service.Read(ctx, false, "owner", repo.item.ID, manifest.Version, 1); !errors.Is(err, ErrChanged) {
		t.Fatalf("stale page link served a replaced version: %v", err)
	}
	replacement, _, err := service.Read(ctx, false, "owner", repo.item.ID, "", 0)
	if err != nil || replacement.Version != repo.item.Version || replacement.PageCount != 1 || repo.renderCalls != 3 {
		t.Fatalf("replacement manifest: %+v %v, calls=%d", replacement, err, repo.renderCalls)
	}
	if bytes.Equal(firstPage, readFirstPage(replacement.Version)) {
		t.Fatal("replacement raster still displays the previous document")
	}
	service.sweep(ctx)
	readFirstPage(replacement.Version)
	repo.item.ID = uuid.NewString()
	service.sweep(ctx)
	if keys, err := objects.PreviewKeys(ctx); err != nil || len(keys) != 0 {
		t.Fatalf("withdrawn preview still cached: %v %v", keys, err)
	}
}

func (*rasterPreviewRepository) AuditPreview(context.Context, string, string, string, int) error {
	return nil
}
