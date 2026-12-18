// Package studentremoval defines invariants for student record removal requests.
package studentremoval

import (
	"errors"
	"strings"

	"four-check-management-system/server/internal/inspection"
)

var ErrInvalidRequest = errors.New("invalid student removal request")

const (
	Pending   = "PENDING"
	Approved  = "APPROVED"
	Rejected  = "REJECTED"
	Withdrawn = "WITHDRAWN"
	Applied   = "APPLIED"
	Published = "PUBLISHED"
)

// ValidateSubmission rejects empty explanations, too many attachments, and
// attendance periods that are not part of the published responsibility item.
// Other supported types are whole-occurrence requests and cannot specify periods.
func ValidateSubmission(kind, description string, original, requested []int, attachmentCount int) error {
	if strings.TrimSpace(description) == "" || attachmentCount < 0 || attachmentCount > 3 {
		return ErrInvalidRequest
	}
	switch kind {
	case inspection.InspectionTypeAttendance:
		if len(requested) == 0 || len(original) == 0 {
			return ErrInvalidRequest
		}
		allowed := make(map[int]bool, len(original))
		for _, period := range original {
			if period <= 0 || allowed[period] {
				return ErrInvalidRequest
			}
			allowed[period] = true
		}
		seen := make(map[int]bool, len(requested))
		for _, period := range requested {
			if !allowed[period] || seen[period] {
				return ErrInvalidRequest
			}
			seen[period] = true
		}
	case inspection.InspectionTypeMorning, inspection.InspectionTypeEveningSelfStudy, inspection.InspectionTypeLateReturn:
		if len(requested) != 0 {
			return ErrInvalidRequest
		}
	default:
		return ErrInvalidRequest
	}
	return nil
}

// NextStatus permits only the actions explicitly available in the workflow.
func NextStatus(current, action string) (string, error) {
	switch {
	case current == Pending && action == "approve":
		return Approved, nil
	case current == Pending && action == "reject":
		return Rejected, nil
	case current == Pending && action == "withdraw":
		return Withdrawn, nil
	case (current == Rejected || current == Withdrawn) && action == "resubmit":
		return Pending, nil
	case current == Approved && action == "apply":
		return Applied, nil
	case current == Applied && action == "publish":
		return Published, nil
	default:
		return "", ErrInvalidRequest
	}
}
