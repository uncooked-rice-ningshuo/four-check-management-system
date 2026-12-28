package main

import "testing"

func TestMobileSigningKeyIsolation(t *testing.T) {
	web := []byte("web-secret-012345678901234567890")
	student := []byte("student-secret-01234567890123456789")
	for _, tc := range []struct {
		name  string
		key   []byte
		valid bool
	}{{"missing", nil, false}, {"short", []byte("short"), false}, {"web", web, false}, {"student", student, false}, {"independent", []byte("mobile-secret-01234567890123456789"), true}} {
		t.Run(tc.name, func(t *testing.T) {
			if got := mobileSecretValid(tc.key, web, student); got != tc.valid {
				t.Fatalf("valid=%v", got)
			}
		})
	}
}
