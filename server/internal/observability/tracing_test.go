package observability

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestQueryTracerDoesNotRecordSQLOrArguments(t *testing.T) {
	old := otel.GetTracerProvider()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	defer otel.SetTracerProvider(old)
	tracer := QueryTracer{}
	ctx := tracer.TraceQueryStart(context.Background(), nil, pgx.TraceQueryStartData{SQL: "private-sql", Args: []any{"secret"}})
	tracer.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{})
	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Name() != "postgres.query" || len(spans[0].Attributes()) != 0 {
		t.Fatalf("unexpected query span: %v", spans)
	}
}

func TestTracingRejectsInvalidConfiguration(t *testing.T) {
	for _, test := range []struct {
		endpoint string
		rate     float64
	}{{"http://user:secret@host", 1}, {"file:///tmp/a", 1}, {"http://host", 2}} {
		if _, err := Start(context.Background(), test.endpoint, test.rate); err == nil {
			t.Fatalf("accepted invalid endpoint or sample rate")
		}
	}
}
