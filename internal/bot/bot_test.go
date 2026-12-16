package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	telebot "gopkg.in/telebot.v4"

	"github.com/vystepanenko/gBot/internal/telemetry"
)

const (
	// telebot redacts only tokens of this shape
	testToken   = "123456:AAfake-token"
	testVersion = "v0.0.0-test"
	userName    = "Oleksandra"
	chatID      = 987654321
)

type telegramRequest struct {
	method string
	body   string
}

type testBot struct {
	*telebot.Bot
	server   *httptest.Server
	requests []telegramRequest
	spans    *tracetest.InMemoryExporter
	reader   *sdkmetric.ManualReader
	logs     *bytes.Buffer
}

func newTestBot(t *testing.T) *testBot {
	t.Helper()

	tb := &testBot{
		spans:  tracetest.NewInMemoryExporter(),
		reader: sdkmetric.NewManualReader(),
		logs:   &bytes.Buffer{},
	}
	tb.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		method := path.Base(r.URL.Path)
		tb.requests = append(tb.requests, telegramRequest{method: method, body: string(body)})

		result := `{"message_id":1,"chat":{"id":42}}`
		if method == "answerCallbackQuery" {
			result = "true"
		}
		fmt.Fprintf(w, `{"ok":true,"result":%s}`, result)
	}))
	t.Cleanup(tb.server.Close)

	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSyncer(tb.spans)))
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(tb.reader)))

	previousLogger := slog.Default()
	slog.SetDefault(telemetry.NewLogger(tb.logs))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })

	gbot, err := telebot.NewBot(telebot.Settings{
		URL:         tb.server.URL,
		Token:       testToken,
		Offline:     true,
		Synchronous: true,
		OnError:     func(err error, _ telebot.Context) { slog.Error("telebot error", "error", err) },
	})
	if err != nil {
		t.Fatal(err)
	}
	tb.Bot = gbot
	if _, err := Register(gbot, testVersion); err != nil {
		t.Fatal(err)
	}
	return tb
}

func (tb *testBot) sendText(text string) {
	tb.ProcessUpdate(telebot.Update{ID: 7, Message: &telebot.Message{
		Text:   text,
		Sender: &telebot.User{ID: chatID, FirstName: userName},
		Chat:   &telebot.Chat{ID: chatID},
	}})
}

func (tb *testBot) pressButton(unique string) {
	user := &telebot.User{ID: chatID, FirstName: userName}
	tb.ProcessUpdate(telebot.Update{ID: 8, Callback: &telebot.Callback{
		ID:      "1",
		Data:    "\f" + unique,
		Sender:  user,
		Message: &telebot.Message{ID: 1, Sender: user, Chat: &telebot.Chat{ID: chatID}},
	}})
}

func (tb *testBot) logLines(t *testing.T) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for line := range strings.Lines(tb.logs.String()) {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		lines = append(lines, entry)
	}
	return lines
}

func (tb *testBot) metrics(t *testing.T) map[string]metricdata.Aggregation {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := tb.reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	byName := map[string]metricdata.Aggregation{}
	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			byName[m.Name] = m.Data
		}
	}
	return byName
}

func (tb *testBot) countedUpdates(t *testing.T) []metricdata.DataPoint[int64] {
	t.Helper()
	points := tb.metrics(t)["gbot.updates"].(metricdata.Sum[int64]).DataPoints
	return slices.DeleteFunc(points, func(p metricdata.DataPoint[int64]) bool { return p.Value == 0 })
}

func (tb *testBot) rootSpan(t *testing.T) tracetest.SpanStub {
	t.Helper()
	var roots []tracetest.SpanStub
	for _, span := range tb.spans.GetSpans() {
		if !span.Parent.IsValid() {
			roots = append(roots, span)
		}
	}
	if len(roots) != 1 {
		t.Fatalf("got %d root spans, want 1", len(roots))
	}
	return roots[0]
}

func TestUpdateProducesOneCorrelatedTrace(t *testing.T) {
	tests := []struct {
		name     string
		update   func(*testBot)
		command  string
		children []string
	}{
		{"start", func(b *testBot) { b.sendText("/start") }, "start", []string{"telegram sendMessage"}},
		{"help", func(b *testBot) { b.sendText("/help") }, "help", []string{"telegram sendMessage"}},
		{"version", func(b *testBot) { b.sendText("/version") }, "version", []string{"telegram sendMessage"}},
		{"conversation", func(b *testBot) { b.sendText("/conversation") }, "conversation", []string{"telegram sendMessage"}},
		{"about", func(b *testBot) { b.sendText("/about") }, "about", []string{"telegram sendMessage"}},
		{"plain text", func(b *testBot) { b.sendText("hello") }, "text", []string{"telegram sendMessage"}},
		{"unknown command", func(b *testBot) { b.sendText("/nope") }, "text", []string{"telegram sendMessage"}},
		{"conversation no", func(b *testBot) { b.pressButton("conversation_no") }, "conversation_no",
			[]string{"telegram answerCallbackQuery", "telegram sendMessage"}},
		{"secret yes", func(b *testBot) { b.pressButton("secret_yes") }, "secret_yes",
			[]string{"telegram answerCallbackQuery", "telegram sendMessage"}},
		{"secret no", func(b *testBot) { b.pressButton("secret_no") }, "secret_no",
			[]string{"telegram answerCallbackQuery", "telegram sendMessage"}},
		{"inline button", func(b *testBot) { b.pressButton("conversation_yes") }, "conversation_yes",
			[]string{"telegram answerCallbackQuery", "telegram sendMessage"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tb := newTestBot(t)
			tt.update(tb)

			root := tb.rootSpan(t)
			if want := "update " + tt.command; root.Name != want {
				t.Errorf("root span %q, want %q", root.Name, want)
			}
			traceID := root.SpanContext.TraceID()

			var children []string
			for _, span := range tb.spans.GetSpans() {
				if span.SpanContext.TraceID() != traceID {
					t.Errorf("span %q belongs to another trace", span.Name)
				}
				if span.Parent.SpanID() == root.SpanContext.SpanID() {
					children = append(children, span.Name)
				}
			}
			if fmt.Sprint(children) != fmt.Sprint(tt.children) {
				t.Errorf("child spans %v, want %v", children, tt.children)
			}

			lines := tb.logLines(t)
			if len(lines) != 1 {
				t.Fatalf("got %d log lines, want 1: %s", len(lines), tb.logs)
			}
			if lines[0]["trace_id"] != traceID.String() || lines[0]["command"] != tt.command || lines[0]["status"] != "ok" {
				t.Errorf("log line does not match the trace %s: %v", traceID, lines[0])
			}

			updates := tb.countedUpdates(t)
			if len(updates) != 1 || updates[0].Value != 1 {
				t.Fatalf("unexpected update counter: %+v", updates)
			}
			if command, _ := updates[0].Attributes.Value("command"); command.AsString() != tt.command {
				t.Errorf("counter has command %q, want %q", command.AsString(), tt.command)
			}
			if ex := updates[0].Exemplars; len(ex) != 1 || !bytes.Equal(ex[0].TraceID, traceID[:]) {
				t.Errorf("counter exemplar does not point to the trace: %+v", ex)
			}

			duration := tb.metrics(t)["gbot.update.duration"].(metricdata.Histogram[float64]).DataPoints[0]
			if ex := duration.Exemplars; len(ex) != 1 || !bytes.Equal(ex[0].TraceID, traceID[:]) {
				t.Errorf("histogram exemplar does not point to the trace: %+v", ex)
			}
			for i, count := range duration.BucketCounts {
				if count > 0 && (i >= len(duration.Bounds) || duration.Bounds[i] > 1) {
					t.Errorf("a fast update landed outside the sub-second buckets: %v", duration.BucketCounts)
				}
			}
		})
	}
}

func TestCountersAreExportedBeforeTheFirstUpdate(t *testing.T) {
	tb := newTestBot(t)

	statuses := map[string]int{}
	for _, point := range tb.metrics(t)["gbot.updates"].(metricdata.Sum[int64]).DataPoints {
		if point.Value != 0 {
			t.Errorf("counter %v starts at %d, want 0", point.Attributes, point.Value)
		}
		if command, _ := point.Attributes.Value("command"); command.AsString() == "demo_error" {
			status, _ := point.Attributes.Value("status")
			statuses[status.AsString()]++
		}
	}
	if statuses["ok"] != 1 || statuses["error"] != 1 || len(statuses) != 2 {
		t.Errorf("demo_error counters by status: %v, want one ok and one error", statuses)
	}
}

func TestDemoErrorIsReportedOnceAndAnswered(t *testing.T) {
	tb := newTestBot(t)
	tb.sendText("/demo_error")

	root := tb.rootSpan(t)
	traceID := root.SpanContext.TraceID().String()
	if root.Status.Code != codes.Error {
		t.Errorf("root span status %v, want error", root.Status)
	}

	lines := tb.logLines(t)
	if len(lines) != 1 {
		t.Fatalf("got %d log lines, want 1: %s", len(lines), tb.logs)
	}
	if lines[0]["level"] != "ERROR" || lines[0]["status"] != "error" || lines[0]["trace_id"] != traceID {
		t.Errorf("unexpected log line: %v", lines[0])
	}

	updates := tb.countedUpdates(t)
	if len(updates) != 1 {
		t.Fatalf("unexpected update counter: %+v", updates)
	}
	if status, _ := updates[0].Attributes.Value("status"); status.AsString() != "error" {
		t.Errorf("counter status %q, want error", status.AsString())
	}

	if len(tb.requests) != 1 || !strings.Contains(tb.requests[0].body, traceID) {
		t.Errorf("the user did not get a reply with the trace id: %+v", tb.requests)
	}
}

func TestDemoSlowTimeIsVisibleInTheDependencySpan(t *testing.T) {
	tb := newTestBot(t)
	i, err := newInstrumentation()
	if err != nil {
		t.Fatal(err)
	}
	const delay = 30 * time.Millisecond
	tb.Handle(cmdDemoSlow.name, i.instrument("demo_slow", i.demoSlowHandler(func() time.Duration { return delay })))
	tb.sendText("/demo_slow")

	for _, span := range tb.spans.GetSpans() {
		if span.Name == "demo dependency" {
			if took := span.EndTime.Sub(span.StartTime); took < delay {
				t.Errorf("dependency span took %v, want at least %v", took, delay)
			}
			return
		}
	}
	t.Error("no dependency span")
}

func TestRandomDemoDelayIsCapped(t *testing.T) {
	for range 1000 {
		if d := randomDemoDelay(); d < demoMinDelay || d >= demoMaxDelay {
			t.Fatalf("delay %v is out of range", d)
		}
	}
}

func TestUserDataStaysOutOfTelemetry(t *testing.T) {
	const secretText = "my private message"
	tb := newTestBot(t)
	tb.sendText(secretText)
	tb.sendText("hello")

	telemetryDump := fmt.Sprintf("%+v %+v %s", tb.spans.GetSpans(), tb.metrics(t), tb.logs)
	for _, private := range []string{secretText, userName, strconv.Itoa(chatID)} {
		if strings.Contains(telemetryDump, private) {
			t.Errorf("telemetry contains %q", private)
		}
	}
}

func TestTelegramFailureIsReportedWithoutTheToken(t *testing.T) {
	tb := newTestBot(t)
	tb.server.Close()
	tb.sendText("/start")

	for _, span := range tb.spans.GetSpans() {
		if span.Status.Code != codes.Error {
			t.Errorf("span %q status %v, want error", span.Name, span.Status)
		}
	}
	if lines := tb.logLines(t); len(lines) != 1 || lines[0]["status"] != "error" {
		t.Errorf("unexpected log: %s", tb.logs)
	}
	if dump := fmt.Sprintf("%+v %+v %s", tb.spans.GetSpans(), tb.metrics(t), tb.logs); strings.Contains(dump, testToken) {
		t.Error("the bot token leaked into telemetry")
	}
}

func TestPanicIsReportedAndDoesNotStopTheBot(t *testing.T) {
	tb := newTestBot(t)
	i, err := newInstrumentation()
	if err != nil {
		t.Fatal(err)
	}
	tb.Handle("/panic", i.instrument("panic", func(telebot.Context) error { panic("broken handler") }))
	tb.sendText("/panic")

	root := tb.rootSpan(t)
	if root.Status.Code != codes.Error {
		t.Errorf("span status %v, want error", root.Status)
	}
	lines := tb.logLines(t)
	if len(lines) != 2 {
		t.Fatalf("got %d log lines, want the panic and the update: %s", len(lines), tb.logs)
	}
	for _, line := range lines {
		if line["level"] != "ERROR" || line["trace_id"] != root.SpanContext.TraceID().String() {
			t.Errorf("log line does not match the trace: %v", line)
		}
	}
	if updates := tb.countedUpdates(t); len(updates) != 1 {
		t.Errorf("the failed update was not counted: %+v", updates)
	}
}

func TestStopLetsTheReplyInFlightFinish(t *testing.T) {
	replying, reply := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		switch path.Base(r.URL.Path) {
		case "getUpdates":
			<-r.Context().Done()
		case "sendMessage":
			close(replying)
			<-reply
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":1,"chat":{"id":1}}}`)
		}
	}))
	defer server.Close()
	gbot, err := telebot.NewBot(telebot.Settings{
		URL:     server.URL,
		Token:   testToken,
		Offline: true,
		Client:  NewHTTPClient(),
		Poller:  &telebot.LongPoller{Timeout: time.Minute},
	})
	if err != nil {
		t.Fatal(err)
	}
	stopped, sent := make(chan struct{}), make(chan error, 1)
	go func() { gbot.Start(); close(stopped) }()
	go func() {
		_, err := gbot.Send(&telebot.Chat{ID: 1}, "hello")
		sent <- err
	}()
	<-replying

	gbot.Stop()
	<-stopped
	// The cancellation, if any, reaches the request in another goroutine
	time.Sleep(50 * time.Millisecond)
	close(reply)
	if err := <-sent; err != nil {
		t.Errorf("the reply was cancelled: %v", err)
	}
}

func TestWaitLetsRunningHandlersFinish(t *testing.T) {
	newTestBot(t)
	i, err := newInstrumentation()
	if err != nil {
		t.Fatal(err)
	}
	started, finished := make(chan struct{}), false
	handler := i.instrument("slow", func(telebot.Context) error {
		close(started)
		time.Sleep(50 * time.Millisecond)
		finished = true
		return nil
	})
	go handler(telebot.NewContext(nil, telebot.Update{}))
	<-started

	i.wait(5 * time.Second)
	if !finished {
		t.Error("wait returned before the handler finished")
	}
}
