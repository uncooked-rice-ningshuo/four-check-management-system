package httpapi

import (
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func tracingMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.FullPath() == "/api/v1/observability/events" {
			c.Next()
			return
		}
		ctx := c.Request.Context()
		ctx, span := otel.Tracer("four-check/http").Start(ctx, "http.request", trace.WithSpanKind(trace.SpanKindServer), trace.WithNewRoot())
		c.Request = c.Request.WithContext(ctx)
		c.Next()
		span.SetName(safeMethod(c.Request.Method) + " " + safeRoute(c))
		span.SetAttributes(attribute.String("http.route", safeRoute(c)), attribute.String("http.request.method", safeMethod(c.Request.Method)), attribute.Int("http.response.status_code", c.Writer.Status()), attribute.String("diagnostic.id", c.GetString(diagnosticIDKey)))
		if c.Writer.Status() >= 500 {
			span.SetStatus(codes.Error, "request failed")
		}
		span.End()
	}
}
