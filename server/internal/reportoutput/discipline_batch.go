package reportoutput

import (
	"context"
	"four-check-management-system/server/internal/audit"
	"github.com/google/uuid"
	"slices"
)

// DisciplineBatchRequest identifies the cases selected for one document download.
type DisciplineBatchRequest struct {
	CaseIDs      []string `json:"caseIds"`
	Variant      string   `json:"variant"`
	IssueDate    string   `json:"issueDate"`
	DecisionDate string   `json:"decisionDate"`
}

type DisciplineBatchItem struct {
	CaseID  string   `json:"caseId"`
	Missing []string `json:"missing"`
}

func (s *Service) DisciplineBatch(ctx context.Context, input DisciplineBatchRequest, meta audit.Metadata, export bool) ([]DisciplineBatchItem, []byte, error) {
	if len(input.CaseIDs) == 0 || !slices.Contains([]string{"letterhead", "plain", "both"}, input.Variant) {
		return nil, nil, ErrInvalidSelection
	}
	seen := map[uuid.UUID]bool{}
	for _, id := range input.CaseIDs {
		parsed, err := uuid.Parse(id)
		if err != nil || seen[parsed] {
			return nil, nil, ErrInvalidSelection
		}
		seen[parsed] = true
	}
	repo, ok := s.repository.(interface {
		ProcessDisciplineBatch(context.Context, DisciplineBatchRequest, audit.Metadata, bool) ([]DisciplineBatchItem, []byte, error)
	})
	if !ok {
		return nil, nil, ErrNotFound
	}
	return repo.ProcessDisciplineBatch(ctx, input, meta, export)
}
