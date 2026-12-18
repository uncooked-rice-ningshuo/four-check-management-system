package reporting

import "errors"

// ReportStatusFinalized is the terminal state. Publishing and archiving were
// designed but never had a route, so they are not part of the state machine:
// every listed status must be reachable from an existing action.
const (
	ReportStatusDraft      = "DRAFT"
	ReportStatusPending    = "PENDING_REVIEW"
	ReportStatusReturned   = "RETURNED"
	ReportStatusFinalizing = "FINALIZING"
	ReportStatusFinalized  = "FINALIZED"
)

const (
	ReportActionSubmit    = "SUBMITTED"
	ReportActionApprove   = "APPROVED"
	ReportActionReturn    = "RETURNED"
	ReportActionFinalized = "FINALIZED"
)

var ErrInvalidReportTransition = errors.New("invalid weekly report state transition")

// NextReportStatus defines the report state machine in one place so handlers
// cannot create state transitions by assigning arbitrary status strings.
func NextReportStatus(current, action string) (string, error) {
	switch action {
	case ReportActionSubmit:
		if current == ReportStatusDraft || current == ReportStatusReturned {
			return ReportStatusPending, nil
		}
	case ReportActionReturn:
		if current == ReportStatusPending || current == ReportStatusFinalizing {
			return ReportStatusReturned, nil
		}
	case ReportActionApprove:
		if current == ReportStatusPending {
			return ReportStatusFinalizing, nil
		}
	case ReportActionFinalized:
		if current == ReportStatusFinalizing {
			return ReportStatusFinalized, nil
		}
	}
	return "", ErrInvalidReportTransition
}
