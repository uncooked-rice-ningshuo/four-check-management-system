package studentremoval

import (
	"context"
	"errors"
	"strings"
)

var ErrForbidden = errors.New("student removal forbidden")
var ErrConflict = errors.New("student removal conflict")
var ErrNotFound = errors.New("student removal not found")

type SubmitInput struct {
	RecordID             string   `json:"recordId"`
	PublicationVersionID string   `json:"publicationVersionId"`
	Version              int      `json:"version"`
	Description          string   `json:"description"`
	Periods              []int    `json:"periods"`
	AttachmentIDs        []string `json:"attachmentIds"`
}
type CommandRepository interface {
	SubmitStudentRemoval(context.Context, string, string, string, string, SubmitInput) (Application, error)
	WithdrawStudentRemoval(context.Context, string, string, string, int) error
}

func (s *Service) Submit(ctx context.Context, studentID, actorID, applicationID, key string, in SubmitInput) (Application, error) {
	repo, ok := s.repo.(CommandRepository)
	if !ok {
		return Application{}, errors.New("removal repository unavailable")
	}
	key = strings.TrimSpace(key)
	in.Description = strings.TrimSpace(in.Description)
	if key == "" || len(key) > 128 || len(in.Description) == 0 || len(in.Description) > 4000 || len(in.AttachmentIDs) > 3 || in.PublicationVersionID == "" || (applicationID == "" && in.RecordID == "") || (applicationID != "" && in.Version < 1) {
		return Application{}, ErrInvalidRequest
	}
	return repo.SubmitStudentRemoval(ctx, studentID, actorID, applicationID, key, in)
}
func (s *Service) Withdraw(ctx context.Context, studentID, actorID, applicationID string, version int) error {
	repo, ok := s.repo.(CommandRepository)
	if !ok {
		return errors.New("removal repository unavailable")
	}
	if applicationID == "" || version < 1 {
		return ErrInvalidRequest
	}
	return repo.WithdrawStudentRemoval(ctx, studentID, actorID, applicationID, version)
}
