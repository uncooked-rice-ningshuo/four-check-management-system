package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestTracingUsesServerRootAndSafeFields(t *testing.T) {
	old := otel.GetTracerProvider()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	defer otel.SetTracerProvider(old)
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(requestMetadataMiddleware(), tracingMiddleware())
	router.GET("/items/:id", func(c *gin.Context) { c.Status(http.StatusInternalServerError) })
	request := httptest.NewRequest(http.MethodGet, "/items/private?name=secret", nil)
	request.Header.Set("traceparent", "00-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa-bbbbbbbbbbbbbbbb-01")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Parent().IsValid() || spans[0].SpanContext().TraceID().String() == "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("untrusted parent accepted: %v", spans)
	}
	if spans[0].Name() != "GET /items/:id" || spans[0].SpanKind() != trace.SpanKindServer {
		t.Fatalf("unexpected span %s", spans[0].Name())
	}
	for _, a := range spans[0].Attributes() {
		if a.Key == "diagnostic.id" && a.Value.AsString() != response.Header().Get("X-Diagnostic-ID") {
			t.Fatal("diagnostic id mismatch")
		}
	}
}
