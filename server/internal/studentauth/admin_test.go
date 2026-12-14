package studentauth

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type captureAdmin struct {
	filter  AccountFilter
	targets []AccountTarget
}

func (r *captureAdmin) ListStudentAccounts(_ context.Context, f AccountFilter) (AccountPage, error) {
	r.filter = f
	return AccountPage{}, nil
}
func (*captureAdmin) ListStudentAccountOptions(context.Context) (DirectoryOptions, error) {
	return DirectoryOptions{}, nil
}
func (r *captureAdmin) SetStudentAccountStatus(_ context.Context, _ string, targets []AccountTarget, _, _ string) error {
	r.targets = targets
	return nil
}
func (*captureAdmin) ResetStudentAccountPassword(context.Context, string, AccountTarget, string, string) error {
	return nil
}
func TestAdminCanonicalIDsAndBounds(t *testing.T) {
	r := &captureAdmin{}
	svc := NewAdmin(r, "default-password")
	id := "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"
	if _, err := svc.List(context.Background(), AccountFilter{Page: 1, PageSize: 20, GradeID: id, Name: strings.Repeat("字", 64)}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.List(context.Background(), AccountFilter{Page: 1, PageSize: 20, Sort: "name; DROP TABLE students"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid sort accepted: %v", err)
	}
	if _, err := svc.List(context.Background(), AccountFilter{Page: 1, PageSize: 20, Sort: "-name"}); err != nil {
		t.Fatal(err)
	}
	if r.filter.Sort != "-name" {
		t.Fatal("sort not forwarded")
	}
	if _, err := svc.List(context.Background(), AccountFilter{Page: 1, PageSize: 20, GradeID: id, Name: strings.Repeat("字", 64)}); err != nil {
		t.Fatal(err)
	}
	if r.filter.GradeID != strings.ToLower(id) {
		t.Fatalf("noncanonical filter: %s", r.filter.GradeID)
	}
	if err := svc.SetStatus(context.Background(), "actor", []AccountTarget{{AccountID: id, Version: 1}, {AccountID: strings.ToLower(id), Version: 1}}, "DISABLED", "reason"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("duplicate UUID accepted: %v", err)
	}
	if err := svc.Reset(context.Background(), "actor", AccountTarget{AccountID: id, Version: 1}, strings.Repeat("字", 256)); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("long reason: %v", err)
	}
}
