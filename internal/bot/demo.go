package bot

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"go.opentelemetry.io/otel/trace"
	telebot "gopkg.in/telebot.v4"
)

const (
	demoMinDelay = 1500 * time.Millisecond
	demoMaxDelay = 3 * time.Second
)

var errDemo = errors.New("demo dependency is unavailable")

func (i *instrumentation) handleDemoError(tc telebot.Context) error {
	traceID, err := i.callDemoDependency(tc, func() error { return errDemo })
	return errors.Join(err, tc.Send(fmt.Sprintf("Something went wrong. Trace id: %s", traceID)))
}

func (i *instrumentation) demoSlowHandler(delay func() time.Duration) telebot.HandlerFunc {
	return func(tc telebot.Context) error {
		traceID, err := i.callDemoDependency(tc, func() error {
			time.Sleep(delay())
			return nil
		})
		return errors.Join(err, tc.Send(fmt.Sprintf("That was slow. Trace id: %s", traceID)))
	}
}

func (i *instrumentation) callDemoDependency(tc telebot.Context, call func() error) (trace.TraceID, error) {
	_, span := i.tracer.Start(tc.(*tracedContext).ctx, "demo dependency")
	err := call()
	endSpan(span, err)
	return span.SpanContext().TraceID(), err
}

func randomDemoDelay() time.Duration {
	return demoMinDelay + rand.N(demoMaxDelay-demoMinDelay)
}
