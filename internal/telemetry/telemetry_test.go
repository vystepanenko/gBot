package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"go.opentelemetry.io/otel"
)

func TestLogsAreCorrelatedWithoutACollector(t *testing.T) {
	t.Setenv(endpointEnv, "")
	shutdown, err := Setup(context.Background(), "v0.0.0-test")
	if err != nil {
		t.Fatal(err)
	}

	ctx, span := otel.Tracer("test").Start(context.Background(), "operation")
	defer span.End()
	var out bytes.Buffer
	NewLogger(&out).InfoContext(ctx, "message")

	var entry map[string]any
	if err := json.Unmarshal(out.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if !span.SpanContext().IsValid() || entry["trace_id"] != span.SpanContext().TraceID().String() {
		t.Errorf("log line has no valid trace id: %s", out.String())
	}
	if err := shutdown(); err != nil {
		t.Errorf("shutdown without a collector failed: %v", err)
	}
}
