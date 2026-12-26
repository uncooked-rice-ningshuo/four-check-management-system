package httpapi

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestLogRecordsLifecycleWithoutSensitiveInput(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	var output bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(previous)
	router := gin.New()
	router.Use(requestMetadataMiddleware(), requestLogMiddleware())
	router.GET("/api/v1/items/:id", func(c *gin.Context) {
		logRequestStage(c, "handler", "lookup")
		writeError(c, http.StatusForbidden, "FORBIDDEN", "无权执行")
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/items/private-student-id?name=secret-name", nil)
	request.Header.Set("Authorization", "Bearer secret-token")
	request.Header.Set("Cookie", "refresh_token=secret-cookie")
	request.Header.Set("X-Request-ID", "secret-client-id")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	id := response.Header().Get("X-Diagnostic-ID")
	if _, err := uuid.Parse(id); err != nil {
		t.Fatalf("invalid diagnostic id: %q", id)
	}
	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body["diagnosticId"] != id {
		t.Fatalf("diagnostic response mismatch: %s", response.Body.String())
	}
	var events []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(output.String()), "\n") {
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
		if event["diagnostic_id"] != id {
			t.Fatalf("wrong diagnostic id: %v", event)
		}
	}
	if len(events) != 3 || events[2]["msg"] != "api_request_completed" || events[2]["route"] != "/api/v1/items/:id" || events[2]["status"] != float64(403) {
		t.Fatalf("unexpected events: %v", events)
	}
	for _, secret := range []string{"private-student-id", "secret-name", "secret-token", "secret-cookie", "secret-client-id"} {
		if strings.Contains(output.String(), secret) {
			t.Errorf("log contains sensitive input %q", secret)
		}
	}
}
