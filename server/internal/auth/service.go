package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"four-check-management-system/server/internal/audit"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const (
	StatusPending  = "PENDING"
	StatusActive   = "ACTIVE"
	StatusDisabled = "DISABLED"
	StatusRejected = "REJECTED"

	AccountKindSystem = "SYSTEM"
	AccountKindPerson = "PERSON"

	SystemRoleSuperAdmin = "SUPER_ADMIN"
	SystemRoleAdmin      = "ADMIN"
	SystemRoleMember     = "MEMBER"

	ReviewApprove = "APPROVE"
	ReviewReject  = "REJECT"
)

var (
	ErrLoginNameExists     = errors.New("login name already exists")
	ErrStudentNoExists     = ErrLoginNameExists
	ErrAccountNotFound     = errors.New("account not found")
	ErrInvalidCredentials  = errors.New("invalid credentials")
	ErrInvalidRefreshToken = errors.New("invalid refresh token")
	ErrInvalidAccessToken  = errors.New("invalid access token")
	ErrSessionEvicted      = errors.New("session evicted")
	ErrInvalidInput        = errors.New("invalid input")
	ErrForbidden           = errors.New("forbidden")
	ErrInvalidTransition   = errors.New("invalid account status transition")
	ErrVersionConflict     = errors.New("account version conflict")
)

// Account 是认证与管理端使用的安全账号领域模型。PasswordHash 只能在服务端参与校验。
type Account struct {
	DepartmentIDs         []string
	ID                    string
	LoginName             string
	StudentNo             string
	Name                  string
	PasswordHash          string
	Status                string
	AccountKind           string
	IsSuperAdmin          bool
	SystemRole            string
	MustChangePassword    bool
	SessionVersion        int
	PrimaryDepartmentID   string
	PrimaryDepartmentName string
	OrganizationRoleName  string
	RequestedDepartmentID string
	RequestedOrgRoleID    string
	CreatedAt             time.Time
}

type RefreshSession struct {
	ID, AccountID, TokenHash, LoginSessionID string
	ExpiresAt                                time.Time
	RevokedAt                                *time.Time
}

type accessClaims struct {
	SessionVersion int    `json:"ver"`
	LoginSessionID string `json:"sid"`
	Purpose        string `json:"purpose,omitempty"`
	jwt.RegisteredClaims
}

// AccountRepository atomically persists each account mutation and its audit.
// Password, status and account updates must also revoke every refresh session
// in that same transaction; callers must never perform a second revocation step.
type AccountRepository interface {
	Create(context.Context, Account, audit.Mutation) error
	FindByLoginName(context.Context, string) (Account, error)
	FindByID(context.Context, string) (Account, error)
	UpdatePassword(context.Context, string, string, bool, int, audit.Mutation) error
	ListPending(context.Context) ([]Account, error)
	ReviewRegistration(context.Context, string, string, string, string, time.Time, audit.Mutation) (Account, error)
	UpdateAccount(context.Context, Account, audit.Mutation) (Account, error)
	SetStatus(context.Context, string, string, int, audit.Mutation) (Account, error)
}

type SessionRepository interface {
	// Save rechecks the account status/version under a lock before persisting a
	// login session, so an earlier password check cannot outlive account changes.
	Save(context.Context, RefreshSession, int) error
	FindRefreshSession(context.Context, string, time.Time) (RefreshSession, error)
	// Rotate atomically consumes the old session and saves its replacement after
	// rechecking the account's active status and expected session version.
	Rotate(context.Context, string, time.Time, RefreshSession, int) error
	Revoke(context.Context, string, time.Time) error
	RevokeAll(context.Context, string, time.Time) error
	CheckAccessSession(context.Context, string, string, time.Time) error
}

type RegisterInput struct {
	StudentNo, Name, Password                 string
	RequestedDepartmentID, RequestedOrgRoleID string
}

type AdminCreateUserInput struct {
	StudentNo, Name, TemporaryPassword, SystemRole string
}

type AdminUpdateUserInput struct {
	StudentNo  string `json:"studentNo"`
	Name       string `json:"name"`
	SystemRole string `json:"systemRole"`
	Version    int    `json:"version"`
}

// NewTemporaryPassword creates a unique credential for a single account operation.
func NewTemporaryPassword() (string, error) {
	secret := make([]byte, 18)
	if _, err := rand.Read(secret); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(secret), nil
}

type Tokens struct {
	AccessToken, RefreshToken         string
	AccessExpiresAt, RefreshExpiresAt time.Time
}

type Service struct {
	accounts              AccountRepository
	sessions              SessionRepository
	secret                []byte
	accessTTL, refreshTTL time.Duration
	now                   func() time.Time
	purpose               string
}

func NewService(a AccountRepository, s SessionRepository, secret []byte, accessTTL, refreshTTL time.Duration) *Service {
	return &Service{accounts: a, sessions: s, secret: secret, accessTTL: accessTTL, refreshTTL: refreshTTL, now: time.Now}
}

// NewMobileService creates an independently signed mobile authentication service.
func NewMobileService(a AccountRepository, sessions SessionRepository, secret []byte, accessTTL, refreshTTL time.Duration) *Service {
	return &Service{accounts: a, sessions: sessions, secret: secret, accessTTL: accessTTL, refreshTTL: refreshTTL, now: time.Now, purpose: "MOBILE"}
}

// BootstrapAdmin 幂等创建不依赖学号的系统管理员；已有管理员不会被启动配置覆盖。
func (s *Service) BootstrapAdmin(ctx context.Context, loginName, name, password string, metadata ...audit.Metadata) (Account, error) {
	loginName, name = strings.TrimSpace(loginName), strings.TrimSpace(name)
	if loginName == "" || name == "" || len(password) < 12 {
		return Account{}, ErrInvalidInput
	}
	if existing, err := s.accounts.FindByLoginName(ctx, loginName); err == nil {
		if !existing.IsSuperAdmin || existing.AccountKind != AccountKindSystem {
			return Account{}, ErrLoginNameExists
		}
		return existing, nil
	} else if !errors.Is(err, ErrAccountNotFound) {
		return Account{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return Account{}, err
	}
	a := Account{
		ID: uuid.NewString(), LoginName: loginName, Name: name, PasswordHash: hash,
		Status: StatusActive, AccountKind: AccountKindSystem, IsSuperAdmin: true,
		SystemRole: SystemRoleSuperAdmin, MustChangePassword: true, CreatedAt: s.now().UTC(),
	}
	mutation := accountMutation(metadata, "", audit.ActionAccountCreated, a.ID, nil, accountAuditState(a), "")
	if err := s.accounts.Create(ctx, a, mutation); err != nil {
		if errors.Is(err, ErrLoginNameExists) {
			return s.accounts.FindByLoginName(ctx, loginName)
		}
		return Account{}, err
	}
	return a, nil
}

// Register 创建待审核个人账号，登录名固定等于学号，避免用户自行选择可混淆的账号名。
func (s *Service) Register(ctx context.Context, in RegisterInput, metadata ...audit.Metadata) (Account, error) {
	in.StudentNo, in.Name = strings.TrimSpace(in.StudentNo), strings.TrimSpace(in.Name)
	if in.StudentNo == "" || in.Name == "" || len(in.Password) < 8 || in.RequestedDepartmentID == "" || in.RequestedOrgRoleID == "" {
		return Account{}, ErrInvalidInput
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return Account{}, err
	}
	a := Account{
		ID: uuid.NewString(), LoginName: in.StudentNo, StudentNo: in.StudentNo, Name: in.Name,
		PasswordHash: hash, Status: StatusPending, AccountKind: AccountKindPerson, SystemRole: SystemRoleMember,
		RequestedDepartmentID: in.RequestedDepartmentID, RequestedOrgRoleID: in.RequestedOrgRoleID,
		CreatedAt: s.now().UTC(),
	}
	mutation := accountMutation(metadata, "", audit.ActionAccountCreated, a.ID, nil, accountAuditState(a), "")
	if err := s.accounts.Create(ctx, a, mutation); err != nil {
		return Account{}, err
	}
	return a, nil
}

// AdminCreateUser 创建可立即启用的个人账号，并强制首次登录修改临时密码。
func (s *Service) AdminCreateUser(ctx context.Context, actor Account, in AdminCreateUserInput, metadata ...audit.Metadata) (Account, error) {
	if !actor.IsSuperAdmin {
		return Account{}, ErrForbidden
	}
	in.StudentNo, in.Name, in.SystemRole = strings.TrimSpace(in.StudentNo), strings.TrimSpace(in.Name), strings.TrimSpace(in.SystemRole)
	if in.StudentNo == "" || in.Name == "" || len(in.TemporaryPassword) < 12 || !validManagedSystemRole(in.SystemRole) {
		return Account{}, ErrInvalidInput
	}
	hash, err := hashPassword(in.TemporaryPassword)
	if err != nil {
		return Account{}, err
	}
	account := Account{ID: uuid.NewString(), LoginName: in.StudentNo, StudentNo: in.StudentNo, Name: in.Name, PasswordHash: hash,
		Status: StatusActive, AccountKind: AccountKindPerson, SystemRole: in.SystemRole, MustChangePassword: true, CreatedAt: s.now().UTC()}
	mutation := accountMutation(metadata, actor.ID, audit.ActionAccountCreated, account.ID, nil, accountAuditState(account), "")
	if err := s.accounts.Create(ctx, account, mutation); err != nil {
		return Account{}, err
	}
	return account, nil
}

// AdminUpdateUser 更新普通账号身份信息；系统管理员账号不能通过普通用户接口改写。
func (s *Service) AdminUpdateUser(ctx context.Context, actor Account, accountID string, in AdminUpdateUserInput, metadata ...audit.Metadata) (Account, error) {
	if !actor.IsSuperAdmin {
		return Account{}, ErrForbidden
	}
	target, err := s.accounts.FindByID(ctx, accountID)
	if err != nil {
		return Account{}, err
	}
	if target.IsSuperAdmin || target.AccountKind == AccountKindSystem {
		return Account{}, ErrForbidden
	}
	if in.Version <= 0 {
		return Account{}, ErrInvalidInput
	}
	// The public version token starts at one; session_version remains an internal
	// authentication epoch that starts at zero.
	if in.Version != target.SessionVersion+1 {
		return Account{}, ErrVersionConflict
	}
	in.StudentNo, in.Name, in.SystemRole = strings.TrimSpace(in.StudentNo), strings.TrimSpace(in.Name), strings.TrimSpace(in.SystemRole)
	if in.StudentNo == "" || in.Name == "" || !validManagedSystemRole(in.SystemRole) {
		return Account{}, ErrInvalidInput
	}
	before := accountAuditState(target)
	target.StudentNo, target.LoginName, target.Name, target.SystemRole = in.StudentNo, in.StudentNo, in.Name, in.SystemRole
	mutation := accountMutation(metadata, actor.ID, audit.ActionAccountUpdated, target.ID, before, accountAuditState(target), "")
	updated, err := s.accounts.UpdateAccount(ctx, target, mutation)
	if err != nil {
		return Account{}, err
	}
	return updated, nil
}

func (s *Service) AdminSetUserStatus(ctx context.Context, actor Account, accountID, status string, version int, metadata ...audit.Metadata) (Account, error) {
	if !actor.IsSuperAdmin {
		return Account{}, ErrForbidden
	}
	target, err := s.accounts.FindByID(ctx, accountID)
	if err != nil {
		return Account{}, err
	}
	if target.IsSuperAdmin || (status != StatusActive && status != StatusDisabled) {
		return Account{}, ErrForbidden
	}
	if version <= 0 {
		return Account{}, ErrInvalidInput
	}
	if version != target.SessionVersion+1 {
		return Account{}, ErrVersionConflict
	}
	mutation := accountMutation(metadata, actor.ID, audit.ActionAccountStatusChanged, target.ID,
		map[string]any{"status": target.Status}, map[string]any{"status": status}, "")
	updated, err := s.accounts.SetStatus(ctx, accountID, status, target.SessionVersion, mutation)
	if err != nil {
		return Account{}, err
	}
	return updated, nil
}

func (s *Service) AdminResetPassword(ctx context.Context, actor Account, accountID, temporaryPassword string, version int, metadata ...audit.Metadata) error {
	if !actor.IsSuperAdmin {
		return ErrForbidden
	}
	target, err := s.accounts.FindByID(ctx, accountID)
	if err != nil {
		return err
	}
	if target.IsSuperAdmin || len(temporaryPassword) < 12 {
		return ErrForbidden
	}
	if version <= 0 {
		return ErrInvalidInput
	}
	if version != target.SessionVersion+1 {
		return ErrVersionConflict
	}
	hash, err := hashPassword(temporaryPassword)
	if err != nil {
		return err
	}
	mutation := accountMutation(metadata, actor.ID, audit.ActionAccountPasswordReset, target.ID,
		map[string]any{"mustChangePassword": target.MustChangePassword}, map[string]any{"mustChangePassword": true}, "")
	if err := s.accounts.UpdatePassword(ctx, accountID, hash, true, target.SessionVersion, mutation); err != nil {
		return err
	}
	return nil
}

func validManagedSystemRole(role string) bool {
	return role == SystemRoleAdmin || role == SystemRoleMember
}

func (s *Service) Login(ctx context.Context, loginName, password string) (Tokens, error) {
	a, err := s.accounts.FindByLoginName(ctx, strings.TrimSpace(loginName))
	if errors.Is(err, ErrAccountNotFound) {
		return Tokens{}, ErrInvalidCredentials
	}
	if err != nil {
		return Tokens{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(password)) != nil || a.Status != StatusActive {
		return Tokens{}, ErrInvalidCredentials
	}
	return s.issueTokens(ctx, a)
}

// ChangePassword 校验当前密码并撤销全部刷新会话，防止旧会话在改密后继续续期。
func (s *Service) ChangePassword(ctx context.Context, actor Account, currentPassword, newPassword string, metadata ...audit.Metadata) error {
	return s.changePassword(ctx, actor, "", time.Time{}, currentPassword, newPassword, metadata...)
}

// ChangeMobilePassword rechecks the mobile sid inside the password transaction.
func (s *Service) ChangeMobilePassword(ctx context.Context, actor Account, sid string, accessExpiresAt time.Time, currentPassword, newPassword string, metadata ...audit.Metadata) error {
	if s.purpose != "MOBILE" || sid == "" {
		return ErrInvalidAccessToken
	}
	// bcrypt limits the encoded password to 72 bytes, including multibyte text.
	if len(newPassword) > 72 {
		return ErrInvalidInput
	}
	return s.changePassword(ctx, actor, sid, accessExpiresAt, currentPassword, newPassword, metadata...)
}

func (s *Service) changePassword(ctx context.Context, actor Account, sid string, accessExpiresAt time.Time, currentPassword, newPassword string, metadata ...audit.Metadata) error {
	if len(newPassword) < 12 || currentPassword == newPassword {
		return ErrInvalidInput
	}
	current, err := s.accounts.FindByID(ctx, actor.ID)
	if errors.Is(err, ErrAccountNotFound) {
		return ErrInvalidCredentials
	}
	if err != nil {
		return err
	}
	// Authentication can finish before a concurrent invalidation commits.
	// Do not adopt the newer account version as authority for the old actor.
	if current.Status != StatusActive || current.SessionVersion != actor.SessionVersion {
		return ErrInvalidAccessToken
	}
	if bcrypt.CompareHashAndPassword([]byte(current.PasswordHash), []byte(currentPassword)) != nil {
		return ErrInvalidCredentials
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	mutation := accountMutation(metadata, actor.ID, audit.ActionAccountPasswordReset, current.ID,
		map[string]any{"mustChangePassword": current.MustChangePassword}, map[string]any{"mustChangePassword": false}, "")
	if sid != "" {
		repository, ok := s.accounts.(interface {
			UpdateMobilePassword(context.Context, string, string, string, int, time.Time, audit.Mutation) error
		})
		if !ok {
			return ErrInvalidAccessToken
		}
		if err := repository.UpdateMobilePassword(ctx, current.ID, sid, hash, current.SessionVersion, accessExpiresAt, mutation); err != nil {
			return err
		}
	} else if err := s.accounts.UpdatePassword(ctx, current.ID, hash, false, current.SessionVersion, mutation); err != nil {
		return err
	}
	return nil
}

func (s *Service) ListPendingRegistrations(ctx context.Context, actor Account) ([]Account, error) {
	if !actor.IsSuperAdmin {
		return nil, ErrForbidden
	}
	return s.accounts.ListPending(ctx)
}

func (s *Service) ReviewRegistration(ctx context.Context, actor Account, accountID, decision, reason string, metadata ...audit.Metadata) (Account, error) {
	if !actor.IsSuperAdmin {
		return Account{}, ErrForbidden
	}
	if decision != ReviewApprove && decision != ReviewReject {
		return Account{}, ErrInvalidInput
	}
	reason = strings.TrimSpace(reason)
	if decision == ReviewReject && reason == "" {
		return Account{}, ErrInvalidInput
	}
	newStatus := StatusRejected
	if decision == ReviewApprove {
		newStatus = StatusActive
	}
	mutation := accountMutation(metadata, actor.ID, audit.ActionRegistrationReviewed, accountID,
		map[string]any{"status": StatusPending}, map[string]any{"status": newStatus, "decision": decision}, reason)
	return s.accounts.ReviewRegistration(ctx, accountID, actor.ID, decision, reason, s.now().UTC(), mutation)
}

func accountMutation(metadata []audit.Metadata, actorID string, action audit.Action, resourceID string, before, after any, reason string) audit.Mutation {
	request := audit.Metadata{}
	if len(metadata) > 0 {
		request = metadata[0]
	}
	if request.ActorID == "" {
		request.ActorID = actorID
	}
	if request.Reason == "" {
		request.Reason = reason
	}
	return audit.Mutation{Metadata: request, Entry: audit.Entry{
		Action: action, ResourceType: "account", ResourceID: resourceID, Before: before, After: after,
	}}
}

func accountAuditState(account Account) map[string]any {
	return map[string]any{
		"id": account.ID, "loginName": account.LoginName, "studentNo": account.StudentNo, "name": account.Name,
		"status": account.Status, "accountKind": account.AccountKind, "systemRole": account.SystemRole,
		"mustChangePassword": account.MustChangePassword, "primaryDepartmentId": account.PrimaryDepartmentID, "departmentIds": account.DepartmentIDs,
	}
}

func (s *Service) Refresh(ctx context.Context, token string) (Tokens, error) {
	now := s.now().UTC()
	session, err := s.sessions.FindRefreshSession(ctx, s.refreshHash(token), now)
	if err != nil {
		return Tokens{}, err
	}
	a, err := s.accounts.FindByID(ctx, session.AccountID)
	if errors.Is(err, ErrAccountNotFound) || (err == nil && a.Status != StatusActive) {
		return Tokens{}, ErrInvalidRefreshToken
	}
	if err != nil {
		return Tokens{}, err
	}
	tokens, replacement, err := s.prepareTokens(a, session.LoginSessionID, now)
	if err != nil {
		return Tokens{}, err
	}
	if err = s.sessions.Rotate(ctx, s.refreshHash(token), now, replacement, a.SessionVersion); err != nil {
		return Tokens{}, err
	}
	return tokens, nil
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.sessions.Revoke(ctx, s.refreshHash(token), s.now().UTC())
}

func (s *Service) AuthenticateAccessToken(ctx context.Context, raw string) (Account, error) {
	a, _, _, err := s.AuthenticateAccessTokenWithSession(ctx, raw)
	return a, err
}

// LogoutMobile revokes the authenticated session, even if a late response
// replaced its browser cookie. An expired access token cannot authorize a
// revocation by itself. It can only restrict a live refresh to the same sid.
func (s *Service) LogoutMobile(ctx context.Context, bearer, cookie string) error {
	if s.purpose != "MOBILE" {
		return ErrInvalidAccessToken
	}
	if bearer == "" {
		return s.Logout(ctx, cookie)
	}
	a, sid, _, err := s.AuthenticateAccessTokenWithSession(ctx, bearer)
	if err == nil {
		repo, ok := s.sessions.(interface {
			RevokeMobileSession(context.Context, string, string, time.Time) error
		})
		if !ok {
			return ErrInvalidAccessToken
		}
		return repo.RevokeMobileSession(ctx, a.ID, sid, s.now().UTC())
	}
	if !errors.Is(err, ErrInvalidAccessToken) || cookie == "" {
		return err
	}
	claims, ok := s.signedMobileClaims(bearer)
	if !ok {
		return ErrInvalidAccessToken
	}
	live, e := s.sessions.FindRefreshSession(ctx, s.refreshHash(cookie), s.now().UTC())
	if e != nil {
		return e
	}
	if live.LoginSessionID != claims.LoginSessionID || live.AccountID != claims.Subject {
		return ErrInvalidAccessToken
	}
	return s.Logout(ctx, cookie)
}

// IsMobileCredential recognizes a signed mobile credential even after expiry.
// It is used only to deny legacy routes, never to grant access.
func (s *Service) IsMobileCredential(raw string) bool {
	_, ok := s.signedMobileClaims(raw)
	return ok
}
func (s *Service) signedMobileClaims(raw string) (accessClaims, bool) {
	if s.purpose != "MOBILE" {
		return accessClaims{}, false
	}
	claims := accessClaims{}
	token, err := jwt.ParseWithClaims(raw, &claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidAccessToken
		}
		return s.secret, nil
	}, jwt.WithoutClaimsValidation())
	return claims, err == nil && token.Valid && claims.Purpose == "MOBILE" && len(claims.Audience) == 1 && claims.Audience[0] == "mobile"
}

// AuthenticateAccessTokenWithSession verifies token purpose and the live parent session.
func (s *Service) AuthenticateAccessTokenWithSession(ctx context.Context, raw string) (Account, string, time.Time, error) {
	claims := accessClaims{}
	t, err := jwt.ParseWithClaims(raw, &claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidAccessToken
		}
		return s.secret, nil
	})
	if err != nil || !t.Valid {
		return Account{}, "", time.Time{}, ErrInvalidAccessToken
	}
	if s.purpose == "MOBILE" {
		if claims.Purpose != "MOBILE" || len(claims.Audience) != 1 || claims.Audience[0] != "mobile" || claims.ExpiresAt == nil {
			return Account{}, "", time.Time{}, ErrInvalidAccessToken
		}
	} else if claims.Purpose != "" && claims.Purpose != "WEB" {
		return Account{}, "", time.Time{}, ErrInvalidAccessToken
	}
	sub, err := claims.GetSubject()
	if err != nil || sub == "" {
		return Account{}, "", time.Time{}, ErrInvalidAccessToken
	}
	a, err := s.accounts.FindByID(ctx, sub)
	if errors.Is(err, ErrAccountNotFound) {
		return Account{}, "", time.Time{}, ErrInvalidAccessToken
	}
	if err != nil {
		return Account{}, "", time.Time{}, err
	}
	if a.Status != StatusActive || claims.SessionVersion != a.SessionVersion {
		return Account{}, "", time.Time{}, ErrInvalidAccessToken
	}
	if claims.LoginSessionID == "" {
		return Account{}, "", time.Time{}, ErrInvalidAccessToken
	}
	if err := s.sessions.CheckAccessSession(ctx, a.ID, claims.LoginSessionID, s.now().UTC()); err != nil {
		return Account{}, "", time.Time{}, err
	}
	var expiresAt time.Time
	if claims.ExpiresAt != nil {
		expiresAt = claims.ExpiresAt.Time
	}
	return a, claims.LoginSessionID, expiresAt, nil
}

func (s *Service) issueTokens(ctx context.Context, a Account) (Tokens, error) {
	tokens, session, err := s.prepareTokens(a, uuid.NewString(), s.now().UTC())
	if err != nil {
		return Tokens{}, err
	}
	if err = s.sessions.Save(ctx, session, a.SessionVersion); err != nil {
		return Tokens{}, err
	}
	return tokens, nil
}

// prepareTokens has no persistence side effects, so rotation can commit both
// session changes together only after all credential generation succeeds.
func (s *Service) prepareTokens(a Account, loginSessionID string, now time.Time) (Tokens, RefreshSession, error) {
	accessExp, refreshExp := now.Add(s.accessTTL), now.Add(s.refreshTTL)
	claims := accessClaims{
		SessionVersion: a.SessionVersion,
		LoginSessionID: loginSessionID,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: a.ID, IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(accessExp), Issuer: "four-check-management-system",
		},
	}
	if s.purpose == "MOBILE" {
		claims.Purpose = "MOBILE"
		claims.Audience = jwt.ClaimStrings{"mobile"}
	}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.secret)
	if err != nil {
		return Tokens{}, RefreshSession{}, err
	}
	refreshBytes := make([]byte, 32)
	if _, err := rand.Read(refreshBytes); err != nil {
		return Tokens{}, RefreshSession{}, err
	}
	refresh := base64.RawURLEncoding.EncodeToString(refreshBytes)
	return Tokens{AccessToken: access, RefreshToken: refresh, AccessExpiresAt: accessExp, RefreshExpiresAt: refreshExp}, RefreshSession{ID: uuid.NewString(), AccountID: a.ID, TokenHash: s.refreshHash(refresh), LoginSessionID: loginSessionID, ExpiresAt: refreshExp}, nil
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return fmt.Sprintf("%x", sum[:])
}

func (s *Service) refreshHash(token string) string {
	if s.purpose == "MOBILE" {
		return tokenHash("mobile-refresh-v1:" + token)
	}
	return tokenHash(token)
}
