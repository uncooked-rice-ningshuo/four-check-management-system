package studentauth

import (
	"context"
	"errors"
	"testing"
	"time"
)

type rejectRepository struct{}

func (rejectRepository) Activate(context.Context, string, string, string) error {
	return ErrInvalidCredentials
}
func (rejectRepository) FindForLogin(context.Context, string) (Principal, error) {
	return Principal{}, ErrInvalidCredentials
}
func (rejectRepository) StartSession(context.Context, Principal, Session, time.Time) error {
	return nil
}
func (rejectRepository) RotateSession(context.Context, string, Session, time.Time) (Principal, string, error) {
	return Principal{}, "", ErrInvalidSession
}
func (rejectRepository) CheckSession(context.Context, string, string, time.Time) (Principal, error) {
	return Principal{}, ErrInvalidSession
}
func (rejectRepository) RevokeSession(context.Context, string, string, time.Time) error { return nil }
func (rejectRepository) ChangePassword(context.Context, Principal, string) error        { return nil }
func TestPasswordPolicyAndDefault(t *testing.T) {
	svc := New(rejectRepository{}, []byte("01234567890123456789012345678901"), time.Minute, time.Hour, "default-password")
	for _, p := range []string{"short", "default-password", "一二三四五六七八九十十一十二十三十四十五十六十七十八十九二十二十一二十二二十三二十四二十五"} {
		if err := svc.Activate(context.Background(), "1", "name", p); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("invalid password accepted: %v", err)
		}
	}
	if err := svc.Activate(context.Background(), "1", "name", "一二三四五六七八九十十一十二"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("12 character password: %v", err)
	}
}
