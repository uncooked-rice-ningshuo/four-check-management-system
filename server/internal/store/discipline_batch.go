package store

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"four-check-management-system/server/internal/audit"
	"four-check-management-system/server/internal/reportoutput"
	"github.com/jackc/pgx/v5"
)

// ProcessDisciplineBatch holds a single snapshot until every document and audit entry is ready.
func (p *Postgres) ProcessDisciplineBatch(ctx context.Context, input reportoutput.DisciplineBatchRequest, meta audit.Metadata, export bool) ([]reportoutput.DisciplineBatchItem, []byte, error) {
	tx, err := p.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback(ctx)
	var buffer bytes.Buffer
	archive := zip.NewWriter(&buffer)
	items := make([]reportoutput.DisciplineBatchItem, 0, len(input.CaseIDs))
	for _, id := range input.CaseIDs {
		var number string
		err = tx.QueryRow(ctx, `SELECT coalesce(n.issue_number,'') FROM discipline_cases d LEFT JOIN discipline_issue_numbers n ON n.case_id=d.id WHERE d.id=$1 AND d.status='APPROVED'`, id).Scan(&number)
		item := reportoutput.DisciplineBatchItem{CaseID: id, Missing: []string{}}
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			item.Missing = append(item.Missing, "事项未确定或已不可用")
		case err != nil:
			return nil, nil, err
		case number == "":
			item.Missing = append(item.Missing, "待编号")
		}
		req := reportoutput.DocumentRequest{IssueNumber: number, IssueDate: input.IssueDate, DecisionDate: input.DecisionDate}
		if len(item.Missing) == 0 {
			preview, _, err := processDocumentTx(ctx, tx, id, req, meta, false)
			switch {
			case errors.Is(err, reportoutput.ErrNotFound), errors.Is(err, reportoutput.ErrDisciplineTemplateNotConfigured):
				item.Missing = append(item.Missing, "缺少适用模板")
			case errors.Is(err, reportoutput.ErrDisciplineBasisRetired):
				item.Missing = append(item.Missing, "处分依据已退役")
			case err != nil:
				return nil, nil, err
			default:
				item.Missing = append(item.Missing, preview.Missing...)
				if input.Variant != "letterhead" && !reportoutput.HasDisciplineLetterhead(preview.Document) {
					item.Missing = append(item.Missing, "模板未标记红头行")
				}
			}
		}
		items = append(items, item)
		if !export {
			continue
		}
		if len(item.Missing) > 0 {
			return nil, nil, reportoutput.ErrInvalidSelection
		}
		for _, edition := range []struct{ variant, folder string }{{"letterhead", "红头版"}, {"plain", "正文版"}} {
			if input.Variant != "both" && input.Variant != edition.variant {
				continue
			}
			req.Variant = edition.variant
			_, data, err := processDocumentTx(ctx, tx, id, req, meta, true)
			if err != nil {
				return nil, nil, err
			}
			entry, err := archive.Create(edition.folder + "/" + number + ".docx")
			if err != nil {
				return nil, nil, err
			}
			if _, err = entry.Write(data); err != nil {
				return nil, nil, err
			}
		}
	}
	if err = archive.Close(); err != nil {
		return nil, nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, nil, err
	}
	return items, buffer.Bytes(), nil
}
