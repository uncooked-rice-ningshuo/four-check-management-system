package httpapi

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type rumEvent struct {
	App          string `json:"app"`
	Kind         string `json:"kind"`
	Action       string `json:"action"`
	ErrorType    string `json:"errorType"`
	Category     string `json:"category"`
	Status       int    `json:"status"`
	DurationMs   int    `json:"durationMs"`
	DiagnosticID string `json:"diagnosticId"`
}

var rumCategories = map[string]bool{"home": true, "auth": true, "account": true, "records": true, "reports": true, "discipline": true, "admin": true, "other": true}
var rumActions = map[string]bool{"none": true, "import_preview": true, "import_confirm": true, "review": true, "report_publish": true, "report_submit": true, "report_approve": true, "report_finalize": true, "student_submit": true, "document_preview": true, "document_download": true}
var rumErrorTypes = map[string]bool{"none": true, "script": true, "rejection": true}
var rumKinds = map[string]bool{"route": true, "request": true, "error": true, "performance": true, "business": true}

type rumLimiter struct {
	mu     sync.Mutex
	tokens float64
	at     time.Time
}

func (l *rumLimiter) allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.at.IsZero() {
		l.tokens = 20
	} else {
		l.tokens += now.Sub(l.at).Seconds() * 10
		if l.tokens > 20 {
			l.tokens = 20
		}
	}
	l.at = now
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}
func rumHandler(registries ...*diagnosticRegistry) gin.HandlerFunc {
	var issued *diagnosticRegistry
	if len(registries) > 0 {
		issued = registries[0]
	}
	limiter := &rumLimiter{}
	return func(c *gin.Context) {
		mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if err != nil || mediaType != "application/json" {
			c.Status(http.StatusUnsupportedMediaType)
			return
		}
		if !limiter.allow() {
			c.Status(http.StatusTooManyRequests)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1024)
		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()
		var event rumEvent
		if err := decoder.Decode(&event); err != nil {
			c.Status(http.StatusBadRequest)
			return
		}
		if decoder.Decode(&struct{}{}) != io.EOF || (event.App != "web" && event.App != "student") || !rumKinds[event.Kind] || !rumActions[event.Action] || !rumErrorTypes[event.ErrorType] || (event.Kind == "error") != (event.ErrorType != "none") || (event.Kind == "business") != (event.Action != "none") || !rumCategories[event.Category] || event.Status < 0 || event.Status > 599 || event.DurationMs < 0 || event.DurationMs > 600000 {
			c.Status(http.StatusBadRequest)
			return
		}
		if event.DiagnosticID != "" {
			if _, err := uuid.Parse(event.DiagnosticID); err != nil {
				c.Status(http.StatusBadRequest)
				return
			}
		}
		if event.DiagnosticID != "" && !issued.contains(event.DiagnosticID) {
			event.DiagnosticID = ""
		}
		requestLogger().Info("rum_event", "app", event.App, "kind", event.Kind, "category", event.Category, "action", event.Action, "error_type", event.ErrorType, "status", event.Status, "duration_ms", event.DurationMs, "client_diagnostic_id", event.DiagnosticID)
		c.Status(http.StatusNoContent)
	}
}
