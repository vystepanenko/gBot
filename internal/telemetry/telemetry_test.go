package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"slices"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	metricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	tracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/grpc"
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

type received struct {
	mu    sync.Mutex
	names []string
}

func (r *received) add(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.names = append(r.names, name)
}

type traceService struct {
	tracepb.UnimplementedTraceServiceServer
	*received
}

func (s traceService) Export(_ context.Context, req *tracepb.ExportTraceServiceRequest) (*tracepb.ExportTraceServiceResponse, error) {
	for _, resource := range req.ResourceSpans {
		for _, scope := range resource.ScopeSpans {
			for _, span := range scope.Spans {
				s.add("span " + span.Name)
			}
		}
	}
	return &tracepb.ExportTraceServiceResponse{}, nil
}

type metricsService struct {
	metricspb.UnimplementedMetricsServiceServer
	*received
}

func (s metricsService) Export(_ context.Context, req *metricspb.ExportMetricsServiceRequest) (*metricspb.ExportMetricsServiceResponse, error) {
	for _, resource := range req.ResourceMetrics {
		for _, scope := range resource.ScopeMetrics {
			for _, metric := range scope.Metrics {
				s.add("metric " + metric.Name)
			}
		}
	}
	return &metricspb.ExportMetricsServiceResponse{}, nil
}

func TestShutdownDeliversTracesAndMetricsToTheCollector(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	got := &received{}
	server := grpc.NewServer()
	tracepb.RegisterTraceServiceServer(server, traceService{received: got})
	metricspb.RegisterMetricsServiceServer(server, metricsService{received: got})
	go server.Serve(listener)
	defer server.Stop()

	t.Setenv(endpointEnv, "http://"+listener.Addr().String())
	shutdown, err := Setup(context.Background(), "v0.0.0-test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, span := otel.Tracer("test").Start(context.Background(), "operation")
	counter, err := otel.Meter("test").Int64Counter("operations")
	if err != nil {
		t.Fatal(err)
	}
	counter.Add(ctx, 1)
	span.End()
	if err := shutdown(); err != nil {
		t.Fatal(err)
	}

	got.mu.Lock()
	defer got.mu.Unlock()
	for _, want := range []string{"span operation", "metric operations"} {
		if !slices.Contains(got.names, want) {
			t.Errorf("the collector did not receive %q, got %v", want, got.names)
		}
	}
}
