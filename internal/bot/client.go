package bot

import (
	"context"
	"net/http"
	"path"
	"time"
)

const requestTimeout = 10 * time.Second

// NewHTTPClient returns a client for telebot that lets the replies in flight finish on shutdown:
// telebot's Stop cancels every request, not only the long poll.
func NewHTTPClient() *http.Client {
	return &http.Client{Timeout: time.Minute, Transport: finishReplies{http.DefaultTransport}}
}

type finishReplies struct {
	next http.RoundTripper
}

func (t finishReplies) RoundTrip(req *http.Request) (*http.Response, error) {
	if path.Base(req.URL.Path) == "getUpdates" {
		return t.next.RoundTrip(req)
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(req.Context()))
	// Not a deferred cancel: the response body is read after RoundTrip returns
	time.AfterFunc(requestTimeout, cancel)
	return t.next.RoundTrip(req.WithContext(ctx))
}
