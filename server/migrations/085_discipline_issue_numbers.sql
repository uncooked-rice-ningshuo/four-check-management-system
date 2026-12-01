-- Each semester owns one counter shared by every discipline group.
CREATE TABLE discipline_issue_counters (
    semester_id uuid PRIMARY KEY REFERENCES semesters(id),
    last_number integer NOT NULL CHECK (last_number > 0)
);

-- Keep the printed number even if the decision is later voided or the semester renamed.
CREATE TABLE discipline_issue_numbers (
    case_id uuid PRIMARY KEY REFERENCES discipline_cases(id),
    semester_id uuid NOT NULL REFERENCES semesters(id),
    serial_number integer NOT NULL CHECK (serial_number > 0),
    issue_number text NOT NULL UNIQUE CHECK (btrim(issue_number) <> ''),
    issued_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (semester_id, serial_number)
);
