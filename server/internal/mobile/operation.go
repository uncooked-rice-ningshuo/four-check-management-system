// Package mobile defines the identity and recovery contract for mobile writes.
package mobile

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"four-check-management-system/server/internal/inspection"
	"four-check-management-system/server/internal/workflow"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrMissing  = errors.New("no committed receipt")
	ErrInvalid  = errors.New("invalid mobile operation")
	ErrConflict = errors.New("operation key reused")
	ErrQuota    = errors.New("operation resolution quota reached")
	ErrSession  = errors.New("inactive mobile session")
)

type Session struct {
	ActorID, SID    string
	Version         int
	AccessExpiresAt time.Time
}

type Request struct {
	OperationKey string          `json:"operationKey"`
	Operation    string          `json:"operation"`
	TargetID     string          `json:"targetId,omitempty"`
	Payload      json.RawMessage `json:"payload"`
}

type Operation struct {
	Key, Kind   string
	Fingerprint [sha256.Size]byte
}

func ValidID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}

// Normalize ignores object key order and whitespace, preserving array order and number precision.
func (r Request) Normalize() (Operation, error) {
	if !ValidID(r.OperationKey) || !UniqueJSON(r.Payload) || !r.validPayload() {
		return Operation{}, ErrInvalid
	}
	switch r.Operation {
	case "CREATE", "SUBMIT":
		if r.TargetID != "" {
			return Operation{}, ErrInvalid
		}
	case "UPDATE", "RESUBMIT":
		if !ValidID(r.TargetID) {
			return Operation{}, ErrInvalid
		}
	default:
		return Operation{}, ErrInvalid
	}
	d := json.NewDecoder(bytes.NewReader(r.Payload))
	d.UseNumber()
	var payload map[string]any
	if d.Decode(&payload) != nil || len(payload) == 0 {
		return Operation{}, ErrInvalid
	}
	canonical, err := json.Marshal(payload)
	if err != nil {
		return Operation{}, ErrInvalid
	}
	r.Payload = canonical
	body, err := json.Marshal(r)
	if err != nil {
		return Operation{}, ErrInvalid
	}
	return Operation{Key: r.OperationKey, Kind: r.Operation, Fingerprint: sha256.Sum256(body)}, nil
}

// Receipt deliberately exposes no resource references without a separate read authorization.
type Receipt struct {
	Operation  string `json:"operation,omitempty"`
	ResourceID string `json:"resourceId,omitempty"`
	RowVersion int    `json:"rowVersion,omitempty"`
	RevisionNo int    `json:"revisionNo,omitempty"`
	Key        string `json:"operationKey"`
	Outcome    string `json:"outcome"`
}

// Validate the original envelope before reserving a key. Mutable business rules
// and resource permissions belong to the write, never to an outcome lookup.
func (r Request) validPayload() bool {
	var p struct {
		Record  *inspection.InspectionInput `json:"record"`
		Scope   *workflow.Scope             `json:"scope"`
		Records []workflow.VersionedRecord  `json:"records"`
		Version int                         `json:"version"`
		Reason  string                      `json:"reason"`
	}
	d := json.NewDecoder(bytes.NewReader(r.Payload))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil {
		return false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(r.Payload, &fields) != nil {
		return false
	}
	switch r.Operation {
	case "CREATE", "UPDATE":
		if p.Record == nil || !ValidID(p.Record.SemesterID) || !ValidID(p.Record.WeekID) || !ValidID(p.Record.InspectionTypeID) || (p.Record.DepartmentID != "" && p.Record.DepartmentID != inspection.CollegeDepartmentOptionID && !ValidID(p.Record.DepartmentID)) {
			return false
		}
		var details map[string]json.RawMessage
		if json.Unmarshal(p.Record.Details, &details) != nil || len(details) == 0 {
			return false
		}
		if r.Operation == "CREATE" {
			return len(fields) == 1
		}
		return len(fields) == 3 && p.Version > 0 && strings.TrimSpace(p.Reason) != ""
	case "SUBMIT", "RESUBMIT":
		if len(fields) != 2 || len(p.Records) == 0 || len(p.Records) > 100 {
			return false
		}
		seen := map[string]bool{}
		for _, item := range p.Records {
			if !ValidID(item.ID) || item.Version < 1 || seen[item.ID] {
				return false
			}
			seen[item.ID] = true
		}
		if r.Operation == "RESUBMIT" {
			return p.Version > 0
		}
		return p.Scope != nil && ValidID(p.Scope.SemesterID) && ValidID(p.Scope.WeekID) && ValidID(p.Scope.InspectionTypeID) && (p.Scope.DepartmentID == "" || p.Scope.DepartmentID == inspection.CollegeDepartmentOptionID || ValidID(p.Scope.DepartmentID))
	}
	return false
}

// UniqueJSON rejects ambiguous duplicate fields before Go's case-insensitive
// struct decoding or map decoding can discard part of an operation.
func UniqueJSON(body []byte) bool {
	if !json.Valid(body) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.UseNumber()
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 32 {
			return false
		}
		token, err := d.Token()
		if err != nil {
			return false
		}
		if token != json.Delim('{') && token != json.Delim('[') {
			return true
		}
		seen := map[string]bool{}
		for d.More() {
			if token == json.Delim('{') {
				name, err := d.Token()
				if err != nil {
					return false
				}
				field, ok := name.(string)
				// Contract fields are ASCII. Reject Unicode aliases before struct decoding.
				if strings.IndexFunc(field, func(r rune) bool { return r > 127 }) >= 0 {
					return false
				}
				field = strings.ToLower(field)
				if !ok || seen[field] {
					return false
				}
				seen[field] = true
			}
			if !value(depth + 1) {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	}
	return value(0)
}
