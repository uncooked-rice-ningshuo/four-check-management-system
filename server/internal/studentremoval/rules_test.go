package studentremoval

import "testing"

func TestValidateSubmission(t *testing.T) {
	cases := []struct {
		name, kind, description string
		original, requested     []int
		attachments             int
		ok                      bool
	}{
		{"partial attendance", "ATTENDANCE_RATE", "核实到课", []int{3, 4}, []int{4}, 3, true},
		{"foreign period", "ATTENDANCE_RATE", "说明", []int{3, 4}, []int{5}, 0, false},
		{"duplicate period", "ATTENDANCE_RATE", "说明", []int{3, 4}, []int{3, 3}, 0, false},
		{"no period", "ATTENDANCE_RATE", "说明", []int{3, 4}, nil, 0, false},
		{"whole evening", "EVENING_SELF_STUDY", "说明", nil, nil, 0, true},
		{"split evening", "EVENING_SELF_STUDY", "说明", nil, []int{9}, 0, false},
		{"unsupported", "hygiene", "说明", nil, nil, 0, false},
		{"blank", "LATE_RETURN", "  ", nil, nil, 0, false},
		{"too many", "LATE_RETURN", "说明", nil, nil, 4, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateSubmission(tc.kind, tc.description, tc.original, tc.requested, tc.attachments)
			if (err == nil) != tc.ok {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestNextStatus(t *testing.T) {
	for _, tc := range []struct{ from, action, want string }{{Pending, "approve", Approved}, {Pending, "reject", Rejected}, {Pending, "withdraw", Withdrawn}, {Approved, "withdraw", ""}, {Rejected, "resubmit", Pending}, {Approved, "apply", Applied}, {Applied, "publish", Published}, {Published, "withdraw", ""}, {Approved, "reject", ""}} {
		got, err := NextStatus(tc.from, tc.action)
		if got != tc.want || (err == nil) != (tc.want != "") {
			t.Errorf("%s/%s = %s, %v", tc.from, tc.action, got, err)
		}
	}
}
