package mobile

import "testing"

func TestUniqueJSON(t *testing.T) {
	for _, body := range []string{
		`{"record":{"semesterId":"a","\u017femesterId":"b"}}`,
		`{"record":{"semesterId":"a","SemesterId":"b"}}`,
		`{"records":[{"id":"a","id":"b"}]}`,
	} {
		if UniqueJSON([]byte(body)) {
			t.Fatal("ambiguous field name")
		}
	}
	if !UniqueJSON([]byte(`{"record":{"details":{"remark":"中文正常"}}}`)) {
		t.Fatal("valid payload rejected")
	}
}
