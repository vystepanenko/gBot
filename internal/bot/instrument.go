package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	telebot "gopkg.in/telebot.v4"
)

const instrumentationName = "github.com/vystepanenko/gBot/internal/bot"

// The SDK default buckets are meant for milliseconds, these histograms record seconds
var durationBuckets = metric.WithExplicitBucketBoundaries(
	0.005, 0.01, 0.025, 0.05, 0.075, 0.1, 0.25, 0.5, 0.75, 1, 1.5, 2, 2.5, 3, 3.5, 5, 10,
)

type instrumentation struct {
	tracer          trace.Tracer
	updates         metric.Int64Counter
	updateDuration  metric.Float64Histogram
	requestDuration metric.Float64Histogram
	running         sync.WaitGroup
}

func newInstrumentation() (*instrumentation, error) {
	meter := otel.Meter(instrumentationName)

	updates, errUpdates := meter.Int64Counter("gbot.updates",
		metric.WithDescription("Telegram updates handled by the bot"),
	)
	updateDuration, errUpdate := meter.Float64Histogram("gbot.update.duration",
		metric.WithDescription("Time to handle a Telegram update"),
		metric.WithUnit("s"),
		durationBuckets,
	)
	requestDuration, errRequest := meter.Float64Histogram("gbot.telegram.request.duration",
		metric.WithDescription("Time of a Telegram Bot API request"),
		metric.WithUnit("s"),
		durationBuckets,
	)

	return &instrumentation{
		tracer:          otel.Tracer(instrumentationName),
		updates:         updates,
		updateDuration:  updateDuration,
		requestDuration: requestDuration,
	}, errors.Join(errUpdates, errUpdate, errRequest)
}

// command must be a fixed name, never user input: it becomes a metric label.
func (i *instrumentation) instrument(command string, handler telebot.HandlerFunc) telebot.HandlerFunc {
	// Without a zero value Prometheus sees no increase when the first update of a command arrives
	for _, status := range []string{"ok", "error"} {
		i.updates.Add(context.Background(), 0, metric.WithAttributes(
			attribute.String("command", command), attribute.String("status", status),
		))
	}

	return func(tc telebot.Context) error {
		i.running.Add(1)
		defer i.running.Done()

		start := time.Now()
		ctx, span := i.tracer.Start(context.Background(), "update "+command,
			trace.WithSpanKind(trace.SpanKindConsumer),
			trace.WithAttributes(
				attribute.String("gbot.command", command),
				attribute.Int("telegram.update_id", tc.Update().ID),
			),
		)

		err := recoverPanic(ctx, func() error {
			return handler(&tracedContext{Context: tc, ctx: ctx, instrumentation: i})
		})

		duration := time.Since(start)
		endSpan(span, err)

		labels := metric.WithAttributes(attribute.String("command", command), statusOf(err))
		i.updates.Add(ctx, 1, labels)
		i.updateDuration.Record(ctx, duration.Seconds(), labels)

		level := slog.LevelInfo
		attrs := []slog.Attr{
			slog.String("command", command),
			slog.String("status", statusOf(err).Value.AsString()),
			slog.Int64("duration_ms", duration.Milliseconds()),
			slog.Int("update_id", tc.Update().ID),
		}
		if err != nil {
			level = slog.LevelError
			attrs = append(attrs, slog.String("error", err.Error()))
		}
		slog.LogAttrs(ctx, level, "update handled", attrs...)

		// Already reported: telebot would log the error again, without the trace id
		return nil
	}
}

// telebot does not recover from panics: the process would die before the update is reported.
func recoverPanic(ctx context.Context, call func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(ctx, "handler panic", "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return call()
}

// wait blocks until the running handlers return: telebot's Stop does not wait for them.
func (i *instrumentation) wait(timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		i.running.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(timeout):
		slog.Warn("handlers are still running, shutting down anyway")
	}
}

// tracedContext adds client spans to the Telegram calls the handlers make: Send and Respond, any other
// method needs its own wrapper. An instrumented HTTP client can't do it: telebot drops the caller's
// context, and the request URL contains the bot token.
type tracedContext struct {
	telebot.Context
	ctx             context.Context
	instrumentation *instrumentation
}

func (c *tracedContext) Send(what interface{}, opts ...interface{}) error {
	return c.request("sendMessage", func() error { return c.Context.Send(what, opts...) })
}

func (c *tracedContext) Respond(resp ...*telebot.CallbackResponse) error {
	return c.request("answerCallbackQuery", func() error { return c.Context.Respond(resp...) })
}

func (c *tracedContext) request(method string, call func() error) error {
	start := time.Now()
	ctx, span := c.instrumentation.tracer.Start(c.ctx, "telegram "+method,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("telegram.method", method)),
	)

	err := call()

	endSpan(span, err)
	c.instrumentation.requestDuration.Record(ctx, time.Since(start).Seconds(),
		metric.WithAttributes(attribute.String("method", method), statusOf(err)),
	)
	return err
}

func endSpan(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}

func statusOf(err error) attribute.KeyValue {
	if err != nil {
		return attribute.String("status", "error")
	}
	return attribute.String("status", "ok")
}
