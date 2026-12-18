// Package documentpreview publishes only raster pages from eligible Word documents.
package documentpreview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image/png"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"four-check-management-system/server/internal/storage"
)

var ErrChanged = errors.New("preview changed")

type Item struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Date         string `json:"date"`
	Number       string `json:"number"`
	SemesterName string `json:"semesterName"`
	WeekNo       int    `json:"weekNo"`
	Finalized    bool   `json:"finalized"`
	TypeName     string `json:"typeName"`
	Version      string `json:"-"`
}
type Manifest struct {
	Version   string `json:"version"`
	PageCount int    `json:"pageCount"`
}
type Repository interface {
	AuditPreview(context.Context, string, string, string, int) error
	Documents(context.Context, bool, string, string, int, int) ([]Item, int, error)
	DocumentWord(context.Context, bool, Item) ([]byte, error)
}
type Service struct {
	repo      Repository
	objects   storage.ObjectStorage
	locks     [64]sync.RWMutex
	converter chan struct{}
}

func New(repo Repository, objects storage.ObjectStorage) *Service {
	return &Service{repo: repo, objects: objects, converter: make(chan struct{}, 1)}
}
func (s *Service) List(ctx context.Context, reports bool, student string, page, size int) ([]Item, int, error) {
	return s.repo.Documents(ctx, reports, student, "", page, size)
}
func (s *Service) lookup(ctx context.Context, reports bool, student, id string) (Item, error) {
	items, _, err := s.repo.Documents(ctx, reports, student, id, 1, 1)
	if err != nil {
		return Item{}, err
	}
	if len(items) != 1 || items[0].ID != id {
		return Item{}, storage.ErrObjectMissing
	}
	return items[0], nil
}
func (s *Service) read(ctx context.Context, key string) ([]byte, error) {
	obj, err := s.objects.Open(ctx, key)
	if err != nil {
		return nil, err
	}
	defer obj.Body.Close()
	return io.ReadAll(obj.Body)
}
func (s *Service) put(ctx context.Context, key string, b []byte, mime string) error {
	_, err := s.objects.Put(ctx, key, bytes.NewReader(b), int64(len(b)), mime)
	return err
}
func pageKey(root string, m Manifest, n int) string {
	return fmt.Sprintf("%s/%s/%d.png", root, m.Version, n)
}
func (s *Service) remove(root string, m Manifest) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for i := 1; i <= m.PageCount; i++ {
		if err := s.objects.Remove(ctx, pageKey(root, m, i)); err != nil {
			fmt.Fprintln(os.Stderr, "preview cleanup failed")
		}
	}
}

// Read revalidates the public version or personal association on every page.
// The single writer bounds converter memory and publishes the manifest last.
func (s *Service) Read(ctx context.Context, reports bool, student, id, version string, page int) (Manifest, []byte, error) {
	var old Manifest
	lock := s.documentLock(id)
	if page == 0 {
		lock.Lock()
		defer lock.Unlock()
	} else {
		lock.RLock()
		defer lock.RUnlock()
	}
	d, err := s.lookup(ctx, reports, student, id)
	if err != nil {
		return old, nil, err
	}
	root := "document-previews/discipline/" + d.ID
	if reports {
		root = "document-previews/report/" + d.ID
	}
	key := root + "/current.json"
	raw, err := s.read(ctx, key)
	if err == nil {
		if err = json.Unmarshal(raw, &old); err != nil {
			return old, nil, err
		}
	} else if !errors.Is(err, storage.ErrObjectMissing) {
		return old, nil, err
	}
	if page > 0 {
		if version != d.Version || version != old.Version || page > old.PageCount {
			return old, nil, ErrChanged
		}
		b, e := s.read(ctx, pageKey(root, old, page))
		return old, b, e
	}
	if old.Version == d.Version && old.PageCount > 0 {
		complete := true
		for i := 1; i <= old.PageCount; i++ {
			info, e := s.objects.Stat(ctx, pageKey(root, old, i))
			if e != nil && !errors.Is(e, storage.ErrObjectMissing) {
				return old, nil, e
			}
			if e != nil || info.Size < 1 {
				complete = false
				break
			}
		}
		if complete {
			return old, nil, nil
		}
	}
	select {
	case s.converter <- struct{}{}:
		defer func() { <-s.converter }()
	case <-ctx.Done():
		return old, nil, ctx.Err()
	}
	word, err := s.repo.DocumentWord(ctx, reports, d)
	if err != nil {
		return old, nil, err
	}
	next := Manifest{Version: d.Version}
	defer func() {
		if next.PageCount > 0 && next.Version != old.Version {
			s.remove(root, next)
		}
	}()
	err = convert(ctx, word, func(data []byte) error {
		next.PageCount++
		return s.put(ctx, pageKey(root, next, next.PageCount), data, "image/png")
	})
	if err != nil {
		return old, nil, err
	}
	latest, err := s.lookup(ctx, reports, student, id)
	if err != nil {
		return old, nil, err
	}
	if latest.Version != d.Version {
		return old, nil, ErrChanged
	}
	raw, err = json.Marshal(next)
	if err != nil {
		return old, nil, err
	}
	if err = s.put(ctx, key, raw, "application/json"); err != nil {
		return old, nil, err
	}
	result := next
	next.PageCount = 0
	if old.Version != result.Version {
		s.remove(root, old)
	}
	return result, nil, nil
}

// The bundled macOS headless build uses Fontconfig without system font directories.
func converterEnv(dir string) ([]string, error) {
	env := append(os.Environ(), "HOME="+dir, "XDG_CACHE_HOME="+dir)
	if runtime.GOOS != "darwin" {
		return env, nil
	}
	path := filepath.Join(dir, "fonts.conf")
	const config = `<fontconfig><dir>/System/Library/Fonts</dir><dir>/Library/Fonts</dir><cachedir prefix="xdg">fontconfig</cachedir>
 <alias binding="strong"><family>SimSun</family><prefer><family>Songti SC</family></prefer></alias>
 <alias binding="strong"><family>SimHei</family><prefer><family>Heiti SC</family></prefer></alias>
 <alias binding="strong"><family>FangSong</family><prefer><family>Songti SC</family></prefer></alias>
 </fontconfig>`
	if err := os.WriteFile(path, []byte(config), 0600); err != nil {
		return nil, err
	}
	return append(env, "FONTCONFIG_FILE="+path), nil
}

func convert(parent context.Context, word []byte, save func([]byte) error) error {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "preview-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err = os.WriteFile(filepath.Join(dir, "preview.docx"), word, 0600); err != nil {
		return err
	}
	profile := url.URL{Scheme: "file", Path: filepath.Join(dir, "profile")}
	env, err := converterEnv(dir)
	if err != nil {
		return err
	}
	run := func(tool string, args ...string) error {
		cmd := exec.CommandContext(ctx, tool, args...)
		cmd.Dir = dir
		cmd.Env = env
		if e := cmd.Run(); e != nil {
			return fmt.Errorf("%s: %w", tool, e)
		}
		return nil
	}
	if err = run("soffice", "-env:UserInstallation="+profile.String(), "--headless", "--convert-to", "pdf", "--outdir", dir, filepath.Join(dir, "preview.docx")); err != nil {
		return err
	}
	if err = run("pdftoppm", "-png", "-scale-to", "2200", "preview.pdf", "page"); err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(dir, "page-*.png"))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return errors.New("empty preview")
	}
	for _, f := range files {
		b, e := os.ReadFile(f)
		if e != nil {
			return e
		}
		if _, e = png.DecodeConfig(bytes.NewReader(b)); e != nil {
			return e
		}
		if e = save(b); e != nil {
			return e
		}
	}
	return nil
}

// Warm reconciles historical and newly eligible documents without blocking publication transactions.
func (s *Service) Warm(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		s.sweep(ctx)
		for _, reports := range []bool{true, false} {
			for page := 1; ctx.Err() == nil; page++ {
				items, total, err := s.List(ctx, reports, "", page, 100)
				if err != nil {
					break
				}
				for _, d := range items {
					if ctx.Err() != nil {
						return
					}
					if _, _, err = s.Read(ctx, reports, "", d.ID, "", 0); err != nil {
						fmt.Fprintln(os.Stderr, "document preview not ready", d.ID)
					}
				}
				if page*100 >= total {
					break
				}
			}
		}
	}
}

func (s *Service) Audit(ctx context.Context, account, id, version string, page int) error {
	return s.repo.AuditPreview(ctx, account, id, version, page)
}

func (s *Service) documentLock(id string) *sync.RWMutex {
	return &s.locks[crc32.ChecksumIEEE([]byte(id))%uint32(len(s.locks))]
}

// sweep also retries failed cleanup. A failed eligibility check must not delete an active document.
func (s *Service) sweep(ctx context.Context) {
	source, ok := s.objects.(interface {
		PreviewKeys(context.Context) ([]string, error)
	})
	if !ok {
		return
	}
	keys, err := source.PreviewKeys(ctx)
	if err != nil {
		return
	}
	groups := map[string][]string{}
	for _, key := range keys {
		parts := strings.Split(key, "/")
		if len(parts) < 4 || parts[0] != "document-previews" || (parts[1] != "report" && parts[1] != "discipline") {
			continue
		}
		root := strings.Join(parts[:3], "/")
		groups[root] = append(groups[root], key)
	}
	for root, objects := range groups {
		if ctx.Err() != nil {
			return
		}
		parts := strings.Split(root, "/")
		lock := s.documentLock(parts[2])
		lock.Lock()
		s.prune(ctx, root, parts[1] == "report", parts[2], objects)
		lock.Unlock()
	}
}
func (s *Service) prune(ctx context.Context, root string, reports bool, id string, keys []string) {
	_, err := s.lookup(ctx, reports, "", id)
	if err != nil && !errors.Is(err, storage.ErrObjectMissing) {
		return
	}
	var current Manifest
	if err == nil {
		raw, e := s.read(ctx, root+"/current.json")
		if e != nil && !errors.Is(e, storage.ErrObjectMissing) {
			return
		}
		if e == nil && json.Unmarshal(raw, &current) != nil {
			return
		}
	}
	for _, key := range keys {
		if current.Version != "" && (key == root+"/current.json" || strings.HasPrefix(key, root+"/"+current.Version+"/")) {
			continue
		}
		if e := s.objects.Remove(ctx, key); e != nil {
			fmt.Fprintln(os.Stderr, "preview cleanup deferred")
		}
	}
}
