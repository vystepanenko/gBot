// Package telemetry sets up logs, traces and metrics for gbot
package telemetry

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
)

const (
	endpointEnv     = "OTEL_EXPORTER_OTLP_ENDPOINT"
	metricInterval  = 10 * time.Second
	shutdownTimeout = 5 * time.Second
)

// Setup returns a function that flushes the telemetry. Without OTEL_EXPORTER_OTLP_ENDPOINT nothing
// is exported, but the providers are still installed: the no-op ones would leave logs without a trace id.
func Setup(ctx context.Context, version string) (func() error, error) {
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		slog.Error("telemetry error", "error", err)
	}))

	// A failed detector still leaves a usable resource, so it must not stop the bot
	res, err := resource.New(ctx,
		resource.WithAttributes(semconv.ServiceName("gbot"), semconv.ServiceVersion(version)),
		resource.WithTelemetrySDK(),
		resource.WithFromEnv(),
	)
	if err != nil {
		slog.Warn("incomplete telemetry resource", "error", err)
	}

	traceOptions := []sdktrace.TracerProviderOption{sdktrace.WithResource(res)}
	metricOptions := []sdkmetric.Option{sdkmetric.WithResource(res)}

	// The SDK itself treats an empty endpoint as localhost:4317
	if os.Getenv(endpointEnv) != "" {
		traceExporter, err := otlptracegrpc.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("create trace exporter: %w", err)
		}
		metricExporter, err := otlpmetricgrpc.New(ctx)
		if err != nil {
			return nil, fmt.Errorf("create metric exporter: %w", err)
		}
		traceOptions = append(traceOptions, sdktrace.WithBatcher(traceExporter))
		metricOptions = append(metricOptions, sdkmetric.WithReader(
			sdkmetric.NewPeriodicReader(metricExporter, sdkmetric.WithInterval(metricInterval)),
		))
	}

	tracerProvider := sdktrace.NewTracerProvider(traceOptions...)
	meterProvider := sdkmetric.NewMeterProvider(metricOptions...)
	otel.SetTracerProvider(tracerProvider)
	otel.SetMeterProvider(meterProvider)

	return func() error {
		return errors.Join(
			shutdownWithin(shutdownTimeout, tracerProvider.Shutdown),
			shutdownWithin(shutdownTimeout, meterProvider.Shutdown),
		)
	}, nil
}

// Each provider gets its own deadline: with an unreachable collector the first one would
// otherwise use up the time of the second.
func shutdownWithin(timeout time.Duration, shutdown func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return shutdown(ctx)
}
