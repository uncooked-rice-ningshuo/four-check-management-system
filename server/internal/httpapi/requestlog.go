package httpapi

import (
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel/trace"
	"io"
	"log"
	"log/slog"
	"time"
)

// requestLogMiddleware emits controlled fields and a server-generated identifier.
func requestLogMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.FullPath() == "/api/v1/observability/events" {
			c.Next()
			return
		}
		started := time.Now()
		logRequestStage(c, "request", "started")
		c.Next()
		requestLogger().Info("api_request_completed", "diagnostic_id", c.GetString(diagnosticIDKey), "trace_id", trace.SpanContextFromContext(c.Request.Context()).TraceID().String(), "method", safeMethod(c.Request.Method), "route", safeRoute(c), "status", c.Writer.Status(), "duration_ms", time.Since(started).Milliseconds(), "aborted", c.IsAborted())
	}
}
func logRequestStage(c *gin.Context, stage, result string) {
	requestLogger().Info("api_request_stage", "diagnostic_id", c.GetString(diagnosticIDKey), "trace_id", trace.SpanContextFromContext(c.Request.Context()).TraceID().String(), "method", safeMethod(c.Request.Method), "route", safeRoute(c), "stage", stage, "result", result)
}

var observeLog io.Writer

// SetObservationLog adds a dedicated JSON-only sink; call before starting the server.
func SetObservationLog(w io.Writer) { observeLog = w }
func requestLogger() *slog.Logger {
	w := log.Writer()
	if observeLog != nil {
		w = io.MultiWriter(w, observeLog)
	}
	return slog.New(slog.NewJSONHandler(w, nil))
}
func safeRoute(c *gin.Context) string {
	if route := c.FullPath(); route != "" {
		return route
	}
	return "unmatched"
}
func safeMethod(method string) string {
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return method
	}
	return "OTHER"
}
