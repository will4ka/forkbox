package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	sseMinRetry = 500 * time.Millisecond
	sseMaxRetry = 8 * time.Second
)

// handlerError marks an error returned by the caller's event handler.
type handlerError struct{ err error }

func (e *handlerError) Error() string { return e.err.Error() }
func (e *handlerError) Unwrap() error { return e.err }

// Events streams server events to handle until ctx is cancelled, handle
// fails, or the API rejects the stream (403/404). Transport failures are
// retried with exponential backoff from 500ms up to 8s.
func (c *Client) Events(ctx context.Context, handle func(Event) error) error {
	delay := sseMinRetry
	for {
		err := c.streamEvents(ctx, handle)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		var hErr *handlerError
		if errors.As(err, &hErr) {
			return hErr.err
		}
		var aErr *APIError
		if errors.As(err, &aErr) {
			return err
		}
		// Connection ended or failed: wait and reconnect.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
		if delay > sseMaxRetry {
			delay = sseMaxRetry
		}
	}
}

// streamEvents performs one SSE connection attempt.
func (c *Client) streamEvents(ctx context.Context, handle func(Event) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, BaseURL+PathEvents, nil)
	if err != nil {
		return fmt.Errorf("api: build events request: %w", err)
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
		return newAPIError(resp.StatusCode, body)
	}
	return parseEventStream(resp.Body, handle)
}

// parseEventStream parses SSE frames and calls handle per event. Comments
// start with ':' and are ignored.
func parseEventStream(r io.Reader, handle func(Event) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)

	var ev Event
	var data []byte
	dispatch := func() error {
		if ev.Type == "" && len(data) == 0 {
			ev = Event{}
			return nil
		}
		if len(data) > 0 {
			ev.Data = json.RawMessage(data)
		}
		out := ev
		if out.Time.IsZero() {
			out.Time = time.Now() // server without the time field: arrival time
		}
		ev = Event{}
		data = nil
		if err := handle(out); err != nil {
			return &handlerError{err: err}
		}
		return nil
	}

	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if err := dispatch(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "id":
			if id, err := strconv.ParseUint(value, 10, 64); err == nil {
				ev.ID = id
			}
		case "event":
			ev.Type = value
		case "time":
			if ts, err := time.Parse(time.RFC3339Nano, value); err == nil {
				ev.Time = ts
			}
		case "data":
			if data == nil {
				data = []byte(value)
			} else {
				data = append(append(data, '\n'), value...)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return dispatch()
}
