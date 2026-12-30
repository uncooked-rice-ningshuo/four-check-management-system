package store

import (
	"context"
	"errors"
	"sort"

	"four-check-management-system/server/internal/studentauth"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const studentDirectoryFrom = ` FROM students s JOIN grades g ON g.id=s.grade_id LEFT JOIN majors m ON m.id=s.major_id LEFT JOIN classes c ON c.id=s.class_id LEFT JOIN student_accounts a ON a.student_id=s.id WHERE ($1='' OR s.student_no ILIKE '%'||$1||'%') AND ($2='' OR s.name ILIKE '%'||$2||'%') AND ($3='' OR s.grade_id::text=$3) AND ($4='' OR s.major_id::text=$4) AND ($5='' OR s.class_id::text=$5) AND ($6='' OR COALESCE(a.status,'UNACTIVATED')=$6)`

func (s StudentAuthStore) ListStudentAccounts(ctx context.Context, f studentauth.AccountFilter) (studentauth.AccountPage, error) {
	p := studentauth.AccountPage{Items: []studentauth.AccountRow{}, Page: f.Page, PageSize: f.PageSize}
	args := []any{f.StudentNo, f.Name, f.GradeID, f.MajorID, f.ClassID, f.AccountStatus}
	if err := s.DB.Pool.QueryRow(ctx, `SELECT count(*)`+studentDirectoryFrom, args...).Scan(&p.Total); err != nil {
		return p, err
	}
	args = append(args, f.PageSize, (f.Page-1)*f.PageSize)
	order := "s.student_no ASC,s.id ASC"
	switch f.Sort {
	case "-studentNo":
		order = "s.student_no DESC,s.id ASC"
	case "name":
		order = "s.name ASC,s.id ASC"
	case "-name":
		order = "s.name DESC,s.id ASC"
	}
	rows, err := s.DB.Pool.Query(ctx, `SELECT s.id,s.student_no,s.name,g.name,COALESCE(m.name,''),COALESCE(c.name,''),s.enabled,s.enrollment_status,COALESCE((SELECT di.label FROM dictionary_items di JOIN dictionary_types dt ON dt.id=di.type_id WHERE dt.code='ENROLLMENT_STATUS' AND di.value=s.enrollment_status),'未知状态'),COALESCE(a.id::text,''),COALESCE(a.status,'UNACTIVATED'),COALESCE(a.must_change_password,false),COALESCE(a.version,0),a.activated_at,a.last_login_at`+studentDirectoryFrom+` ORDER BY `+order+` LIMIT $7 OFFSET $8`, args...)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var r studentauth.AccountRow
		if err = rows.Scan(&r.StudentID, &r.StudentNo, &r.Name, &r.Grade, &r.Major, &r.Class, &r.StudentEnabled, &r.EnrollmentStatus, &r.EnrollmentStatusLabel, &r.AccountID, &r.AccountStatus, &r.MustChangePassword, &r.Version, &r.ActivatedAt, &r.LastLoginAt); err != nil {
			return p, err
		}
		p.Items = append(p.Items, r)
	}
	return p, rows.Err()
}
func (s StudentAuthStore) SetStudentAccountStatus(ctx context.Context, actor string, targets []studentauth.AccountTarget, status, reason string) error {
	tx, err := s.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	indices := make(map[string]int, len(targets))
	for i, target := range targets {
		indices[target.AccountID] = i
	}
	sorted := append([]studentauth.AccountTarget(nil), targets...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].AccountID < sorted[j].AccountID })
	for _, target := range sorted {
		var before string
		var version int64
		err = tx.QueryRow(ctx, `SELECT status,version FROM student_accounts WHERE id=$1 FOR NO KEY UPDATE`, target.AccountID).Scan(&before, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return studentauth.VersionConflict{Index: indices[target.AccountID]}
		}
		if err != nil {
			return err
		}
		if version != target.Version {
			return studentauth.VersionConflict{Index: indices[target.AccountID]}
		}
		if before == status {
			continue
		}
		_, err = tx.Exec(ctx, `UPDATE student_accounts SET status=$2,version=version+1,updated_at=now() WHERE id=$1`, target.AccountID, status)
		if err != nil {
			return err
		}
		if status == "DISABLED" {
			if _, err = tx.Exec(ctx, `UPDATE student_sessions SET revoked_at=now() WHERE student_account_id=$1 AND revoked_at IS NULL`, target.AccountID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,actor_id,action,resource_type,resource_id,before_json,after_json,reason) VALUES($1,$2,'STUDENT_ACCOUNT_STATUS_CHANGED','student_account',$3,jsonb_build_object('status',$4::text),jsonb_build_object('status',$5::text),$6)`, uuid.NewString(), actor, target.AccountID, before, status, reason)
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
func (s StudentAuthStore) ResetStudentAccountPassword(ctx context.Context, actor string, target studentauth.AccountTarget, hash, reason string) error {
	tx, err := s.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE student_accounts SET password_hash=$2,must_change_password=true,version=version+1,updated_at=now() WHERE id=$1 AND version=$3`, target.AccountID, hash, target.Version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return studentauth.ErrVersionConflict
	}
	_, err = tx.Exec(ctx, `UPDATE student_sessions SET revoked_at=now() WHERE student_account_id=$1 AND revoked_at IS NULL`, target.AccountID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,actor_id,action,resource_type,resource_id,reason) VALUES($1,$2,'STUDENT_PASSWORD_RESET','student_account',$3,$4)`, uuid.NewString(), actor, target.AccountID, reason)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s StudentAuthStore) ListStudentAccountOptions(ctx context.Context) (studentauth.DirectoryOptions, error) {
	out := studentauth.DirectoryOptions{Grades: []studentauth.DirectoryOption{}, Majors: []studentauth.DirectoryOption{}, Classes: []studentauth.DirectoryOption{}}
	gradeRows, err := s.DB.Pool.Query(ctx, `SELECT DISTINCT g.id,g.name FROM grades g JOIN students s ON s.grade_id=g.id ORDER BY g.name,g.id`)
	if err != nil {
		return out, err
	}
	for gradeRows.Next() {
		var option studentauth.DirectoryOption
		if err = gradeRows.Scan(&option.ID, &option.Name); err != nil {
			gradeRows.Close()
			return out, err
		}
		out.Grades = append(out.Grades, option)
	}
	err = gradeRows.Err()
	gradeRows.Close()
	if err != nil {
		return out, err
	}

	majorGradeIDs := map[string][]string{}
	mgRows, err := s.DB.Pool.Query(ctx, `SELECT DISTINCT s.major_id::text,s.grade_id::text FROM students s WHERE s.major_id IS NOT NULL ORDER BY s.major_id::text,s.grade_id::text`)
	if err != nil {
		return out, err
	}
	for mgRows.Next() {
		var majorID, gradeID string
		if err = mgRows.Scan(&majorID, &gradeID); err != nil {
			mgRows.Close()
			return out, err
		}
		majorGradeIDs[majorID] = append(majorGradeIDs[majorID], gradeID)
	}
	err = mgRows.Err()
	mgRows.Close()
	if err != nil {
		return out, err
	}

	majorRows, err := s.DB.Pool.Query(ctx, `SELECT DISTINCT m.id,m.name FROM majors m JOIN students s ON s.major_id=m.id ORDER BY m.name,m.id`)
	if err != nil {
		return out, err
	}
	for majorRows.Next() {
		var option studentauth.DirectoryOption
		if err = majorRows.Scan(&option.ID, &option.Name); err != nil {
			majorRows.Close()
			return out, err
		}
		option.GradeIDs = majorGradeIDs[option.ID]
		out.Majors = append(out.Majors, option)
	}
	err = majorRows.Err()
	majorRows.Close()
	if err != nil {
		return out, err
	}

	classRows, err := s.DB.Pool.Query(ctx, `SELECT DISTINCT c.id,c.name,c.grade_id::text,g.name,COALESCE(c.major_id::text,'') FROM classes c JOIN students s ON s.class_id=c.id JOIN grades g ON g.id=c.grade_id ORDER BY g.name,c.name,c.id`)
	if err != nil {
		return out, err
	}
	for classRows.Next() {
		var option studentauth.DirectoryOption
		if err = classRows.Scan(&option.ID, &option.Name, &option.GradeID, &option.Grade, &option.MajorID); err != nil {
			classRows.Close()
			return out, err
		}
		out.Classes = append(out.Classes, option)
	}
	err = classRows.Err()
	classRows.Close()
	if err != nil {
		return out, err
	}
	return out, nil
}
