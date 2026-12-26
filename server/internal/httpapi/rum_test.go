package httpapi

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRUMWhitelistAndBoundedInput(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	router := gin.New()
	router.POST("/events", rumHandler())
	cases := []struct {
		body   string
		status int
	}{
		{`{"app":"student","kind":"business","category":"reports","action":"student_submit","errorType":"none","status":200,"durationMs":2,"diagnosticId":""}`, 204},
		{`{"app":"student","kind":"business","category":"reports","action":"student_submit","errorType":"none","status":200,"durationMs":2,"diagnosticId":"","name":"private"}`, 400},
		{`{"app":"student","kind":"route","category":"private","action":"none","errorType":"none","status":0,"durationMs":0,"diagnosticId":""}`, 400},
		{`{"app":"web","kind":"route","category":"home","action":"none","errorType":"none","status":0,"durationMs":0,"diagnosticId":"private"}`, 400},
		{strings.Repeat("x", 1025), 400},
	}
	for _, tc := range cases {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(tc.body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, request)
		if response.Code != tc.status {
			t.Fatalf("status=%d want=%d", response.Code, tc.status)
		}
	}
	if strings.Contains(logs.String(), "private") || !strings.Contains(logs.String(), "student_submit") {
		t.Fatalf("invalid log %s", logs.String())
	}
}

func TestRUMRateLimited(t *testing.T) {
	router := gin.New()
	router.POST("/events", rumHandler())
	body := `{"app":"web","kind":"route","category":"home","action":"none","errorType":"none","status":0,"durationMs":0,"diagnosticId":""}`
	var limited bool
	for i := 0; i < 50; i++ {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(response, request)
		limited = limited || response.Code == 429
	}
	if !limited {
		t.Fatal("expected rate limit")
	}
}

func TestRUMAcceptsOnlyRecentlyIssuedDiagnosticIDs(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	issued := &diagnosticRegistry{}
	valid := "12345678-1234-4123-8123-123456789abc"
	forged := "87654321-4321-4321-8321-cba987654321"
	issued.add(valid)
	router := gin.New()
	router.POST("/events", rumHandler(issued))
	for _, id := range []string{valid, forged} {
		body := `{"app":"web","kind":"request","category":"reports","action":"none","errorType":"none","status":200,"durationMs":0,"diagnosticId":"` + id + `"}`
		request := httptest.NewRequest(http.MethodPost, "/events", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != 204 {
			t.Fatalf("event rejected: %d", response.Code)
		}
	}
	if !strings.Contains(logs.String(), valid) || strings.Contains(logs.String(), forged) {
		t.Fatalf("unexpected identifiers in log: %s", logs.String())
	}
}
