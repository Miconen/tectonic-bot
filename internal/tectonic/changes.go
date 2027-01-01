package tectonic

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// RecordsChanged: these bosses' records changed in a guild, from any app.
type RecordsChanged struct {
	GuildID string   `json:"guild_id"`
	Bosses  []string `json:"bosses"`
}

// PointsChanged: these members' points changed, or they were added or
// removed, from any app.
type PointsChanged struct {
	GuildID string   `json:"guild_id"`
	UserIDs []string `json:"user_ids"`
}

// RequestsResolved: member requests were approved, denied or cancelled, from
// any app.
type RequestsResolved struct {
	GuildID    string  `json:"guild_id"`
	RequestIDs []int64 `json:"request_ids"`
}

// Change is one notification from the API's change feed (tectonic-api#97).
// Exactly one of Records, Points and Requests is set. ActionID is the history action
// the change came from.
type Change struct {
	ActionID string
	Records  *RecordsChanged
	Points   *PointsChanged
	Requests *RequestsResolved
}

// StreamChanges connects to the change feed and calls onOpen once connected,
// then onChange for each notification, until ctx ends or the stream breaks.
// It always returns a non-nil error saying why it stopped. Notifications of
// kinds this bot doesn't know are skipped.
func (c *Client) StreamChanges(ctx context.Context, onOpen func(), onChange func(Change)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiURL+"changes", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", c.authKey)
	req.Header.Set("X-Client", "bot")
	req.Header.Set("User-Agent", "tectonic-bot")

	// The stream stays open indefinitely, so not c.http and its timeout.
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("change feed: status %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		return fmt.Errorf("change feed: content type %q", ct)
	}
	onOpen()
	return readChanges(bufio.NewReader(res.Body), onChange)
}

// readChanges parses server-sent events until the reader ends.
func readChanges(r *bufio.Reader, onChange func(Change)) error {
	var id, event, data string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return fmt.Errorf("change feed closed: %w", err)
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line != "" {
			field, value, _ := strings.Cut(line, ":")
			value = strings.TrimPrefix(value, " ")
			switch field {
			case "id":
				id = value
			case "event":
				event = value
			case "data":
				data = value
			}
			continue
		}
		if ch, ok := decodeChange(id, event, data); ok {
			onChange(ch)
		}
		event, data = "", ""
	}
}

func decodeChange(id, event, data string) (Change, bool) {
	ch := Change{ActionID: id}
	switch event {
	case "records.changed":
		ch.Records = &RecordsChanged{}
		return ch, json.Unmarshal([]byte(data), ch.Records) == nil
	case "points.changed":
		ch.Points = &PointsChanged{}
		return ch, json.Unmarshal([]byte(data), ch.Points) == nil
	case "requests.resolved":
		ch.Requests = &RequestsResolved{}
		return ch, json.Unmarshal([]byte(data), ch.Requests) == nil
	}
	return ch, false
}
