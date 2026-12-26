package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

type stubRepo struct {
	unreadSingleID int64
	unreadBatchIDs []int64
	changed        int64
	found          bool
}

func (s *stubRepo) InboxPage(context.Context, string, int, int, bool, string) (json.RawMessage, error) {
	return nil, nil
}
func (s *stubRepo) InboxPageFiltered(context.Context, string, PageFilter) (json.RawMessage, error) {
	return nil, nil
}
func (s *stubRepo) ReadInbox(context.Context, string, int64, bool) (bool, error) {
	return true, nil
}
func (s *stubRepo) ReadInboxDetailed(context.Context, string, int64, bool) (bool, int64, error) {
	return true, 1, nil
}
func (s *stubRepo) ReadInboxBatch(context.Context, string, []int64) (bool, int64, error) {
	return true, 1, nil
}
func (s *stubRepo) UnreadInboxDetailed(_ context.Context, _ string, id int64) (bool, int64, error) {
	s.unreadSingleID = id
	return s.found, s.changed, nil
}
func (s *stubRepo) UnreadInboxBatch(_ context.Context, _ string, ids []int64) (bool, int64, error) {
	s.unreadBatchIDs = append([]int64(nil), ids...)
	return s.found, s.changed, nil
}

func TestUnreadDetailedAndBatchValidation(t *testing.T) {
	repo := &stubRepo{found: true, changed: 2}
	svc := New(repo)
	ctx := context.Background()

	found, changed, err := svc.UnreadDetailed(ctx, "acc-1", 42)
	if err != nil || !found || changed != 2 || repo.unreadSingleID != 42 {
		t.Fatalf("UnreadDetailed unexpected: found=%v changed=%d id=%d err=%v", found, changed, repo.unreadSingleID, err)
	}

	if _, _, err := svc.UnreadBatch(ctx, "acc-1", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty UnreadBatch want ErrInvalid got %v", err)
	}
	if _, _, err := svc.UnreadBatch(ctx, "acc-1", []int64{0, 2}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("non-positive UnreadBatch want ErrInvalid got %v", err)
	}

	found, changed, err = svc.UnreadBatch(ctx, "acc-1", []int64{9, 7, 9})
	if err != nil || !found || changed != 2 {
		t.Fatalf("UnreadBatch unexpected: found=%v changed=%d err=%v", found, changed, err)
	}
	if len(repo.unreadBatchIDs) != 2 || repo.unreadBatchIDs[0] != 9 || repo.unreadBatchIDs[1] != 7 {
		t.Fatalf("deduplicated ids = %v, want [9 7]", repo.unreadBatchIDs)
	}
}
