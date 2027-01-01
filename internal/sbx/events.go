package sbx

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

// EventTypeLifecycle, EventTypePorts and EventTypePolicy are the daemon's event
// type families accepted by GET /events?type=...
const (
	EventTypeLifecycle = "sandbox.lifecycle"
	EventTypePorts     = "sandbox.ports"
	EventTypePolicy    = "policy.network"
)

// StreamEvents reads the daemon's newline-delimited JSON event stream, invoking
// handle for each event until ctx is cancelled or handle returns an error.
// Passing no types subscribes to every family.
//
// The daemon ends an idle stream with a synthetic {"type":"sync"} event; callers
// should treat that as a keepalive and reconnect on return.
func (c *Client) StreamEvents(ctx context.Context, types []string, handle func(Event) error) error {
	q := url.Values{}
	for _, t := range types {
		q.Add("type", t)
	}
	path := "/events"
	if len(types) > 0 {
		path += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	httpClient := c.streamHTTP
	if httpClient == nil {
		httpClient = c.http
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("subscribe events: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeError(resp)
	}

	reader := bufio.NewReader(resp.Body)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		line, readErr := reader.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			var ev Event
			if err := json.Unmarshal(trimmed, &ev); err == nil {
				ev.Raw = append(json.RawMessage(nil), trimmed...)
				if err := handle(ev); err != nil {
					return err
				}
			}
		}
		if readErr != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}
