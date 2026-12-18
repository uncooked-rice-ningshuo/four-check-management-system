// Package studentauth defines the student principal independently of staff accounts.
package studentauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidInput       = errors.New("invalid input")
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidSession     = errors.New("invalid student session")
)

// Principal contains server-side authentication state, never a full student record.
type Principal struct {
	Gender, Grade, Major, ClassName                                 string `json:"-"`
	ID, StudentID, StudentNo, Name, PasswordHash, Status, SessionID string
	MustChangePassword                                              bool
	Version                                                         int64
}

// Session is a logical device session. Rotation changes its refresh digest, not its ID.
type Session struct {
	ID, AccountID, TokenHash string
	ExpiresAt                time.Time
}

// Repository operations that mutate credentials or sessions must enforce their
// invariants and write audit records atomically in the same transaction.
type Repository interface {
	Activate(context.Context, string, string, string) error
	FindForLogin(context.Context, string) (Principal, error)
	StartSession(context.Context, Principal, Session, time.Time) error
	RotateSession(context.Context, string, Session, time.Time) (Principal, string, error)
	CheckSession(context.Context, string, string, time.Time) (Principal, error)
	RevokeSession(context.Context, string, string, time.Time) error
	ChangePassword(context.Context, Principal, string) error
}

type Tokens struct {
	AccessToken, RefreshToken         string
	AccessExpiresAt, RefreshExpiresAt time.Time
	MustChangePassword                bool
}
type claims struct {
	SessionID string `json:"sid"`
	Kind      string `json:"kind"`
	jwt.RegisteredClaims
}

// Service holds no identity state; each call checks the durable session.
type Service struct {
	repo                  Repository
	key                   []byte
	accessTTL, refreshTTL time.Duration
	now                   func() time.Time
	defaultPassword       string
}

func New(repo Repository, key []byte, accessTTL, refreshTTL time.Duration, defaultPassword string) *Service {
	return &Service{repo: repo, key: key, accessTTL: accessTTL, refreshTTL: refreshTTL, now: time.Now, defaultPassword: defaultPassword}
}

func passwordValid(p string) bool { return utf8.RuneCountInString(p) >= 12 && len(p) <= 72 }
func hashPassword(p string) (string, error) {
	b, e := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	return string(b), e
}
func digest(token string) string { h := sha256.Sum256([]byte(token)); return hex.EncodeToString(h[:]) }
func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		return "", e
	}
	return hex.EncodeToString(b), nil
}

// Activate never returns the matched student record.
func (s *Service) Activate(ctx context.Context, number, name, password string) error {
	number, name = strings.TrimSpace(number), strings.TrimSpace(name)
	if number == "" || name == "" || !passwordValid(password) || (s.defaultPassword != "" && password == s.defaultPassword) {
		return ErrInvalidInput
	}
	h, e := hashPassword(password)
	if e != nil {
		return e
	}
	return s.repo.Activate(ctx, number, name, h)
}

func (s *Service) issue(accountID, sessionID, refresh string, now time.Time, mustChange bool) (Tokens, error) {
	expiry := now.Add(s.accessTTL)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{SessionID: sessionID, Kind: "student", RegisteredClaims: jwt.RegisteredClaims{Subject: accountID, Issuer: "four-check-student", IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(expiry)}})
	access, e := token.SignedString(s.key)
	if e != nil {
		return Tokens{}, e
	}
	return Tokens{AccessToken: access, RefreshToken: refresh, AccessExpiresAt: expiry, RefreshExpiresAt: now.Add(s.refreshTTL), MustChangePassword: mustChange}, nil
}

// Login starts a session; the repository atomically enforces the two-device limit.
func (s *Service) Login(ctx context.Context, number, password string) (Tokens, error) {
	p, e := s.repo.FindForLogin(ctx, strings.TrimSpace(number))
	if e != nil {
		if errors.Is(e, ErrInvalidCredentials) {
			// Always perform a bcrypt verification for missing roster entries.
			_ = bcrypt.CompareHashAndPassword([]byte("$2a$10$N9qo8uLOickgx2ZMRZoMyeIjZAgcfl7p92ldGxad68LJZdL17lhWy"), []byte(password))
		}
		return Tokens{}, e
	}
	passwordErr := bcrypt.CompareHashAndPassword([]byte(p.PasswordHash), []byte(password))
	if p.Status != "ACTIVE" || passwordErr != nil {
		return Tokens{}, ErrInvalidCredentials
	}
	token, e := randomToken()
	if e != nil {
		return Tokens{}, e
	}
	now := s.now().UTC()
	id := uuid.NewString()
	result, e := s.issue(p.ID, id, token, now, p.MustChangePassword)
	if e != nil {
		return Tokens{}, e
	}
	if e = s.repo.StartSession(ctx, p, Session{id, p.ID, digest(token), result.RefreshExpiresAt}, now); e != nil {
		return Tokens{}, e
	}
	return result, nil
}

// Authenticate rejects staff credentials and consults current session eligibility.
func (s *Service) Authenticate(ctx context.Context, raw string) (Principal, error) {
	c := &claims{}
	t, e := jwt.ParseWithClaims(raw, c, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidSession
		}
		return s.key, nil
	}, jwt.WithIssuer("four-check-student"), jwt.WithExpirationRequired())
	if e != nil || !t.Valid || c.Kind != "student" || c.Subject == "" || c.SessionID == "" {
		return Principal{}, ErrInvalidSession
	}
	p, err := s.repo.CheckSession(ctx, c.Subject, c.SessionID, s.now().UTC())
	p.SessionID = c.SessionID
	return p, err
}

// Refresh rotates the credential within the same logical session; replay fails.
func (s *Service) Refresh(ctx context.Context, raw string) (Tokens, error) {
	if raw == "" {
		return Tokens{}, ErrInvalidSession
	}
	next, err := randomToken()
	if err != nil {
		return Tokens{}, err
	}
	now := s.now().UTC()
	replacement := Session{TokenHash: digest(next), ExpiresAt: now.Add(s.refreshTTL)}
	principal, sessionID, err := s.repo.RotateSession(ctx, digest(raw), replacement, now)
	if err != nil {
		return Tokens{}, err
	}
	return s.issue(principal.ID, sessionID, next, now, principal.MustChangePassword)
}

// Logout revokes only the session identified by its refresh credential.
func (s *Service) Logout(ctx context.Context, raw, sessionID string) error {
	if raw == "" && sessionID == "" {
		return nil
	}
	return s.repo.RevokeSession(ctx, digest(raw), sessionID, s.now().UTC())
}

// ChangePassword invalidates all sessions through one repository transaction.
func (s *Service) ChangePassword(ctx context.Context, principal Principal, current, next string) error {
	if !passwordValid(next) || next == current || (s.defaultPassword != "" && next == s.defaultPassword) {
		return ErrInvalidInput
	}
	if bcrypt.CompareHashAndPassword([]byte(principal.PasswordHash), []byte(current)) != nil {
		return ErrInvalidCredentials
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	return s.repo.ChangePassword(ctx, principal, hash)
}
