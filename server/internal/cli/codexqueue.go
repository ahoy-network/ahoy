package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/google/uuid"
)

// codexQueue is what Codex keeps for a thread until it can start a turn with it.
// Codex calls these requests experimental: without them, what it keeps after its
// person interrupted a turn waits until they write there again.
type codexQueue struct {
	codex  *websocket.Conn
	thread string
	asked  int
}

// inCodexQueue does something with the queue of a thread.
func (c *CLI) inCodexQueue(ctx context.Context, thread string, do func(context.Context, *codexQueue) error) error {
	ctx, cancel := context.WithTimeout(ctx, codexAnswers)
	defer cancel()
	codex, hangUp, err := c.callCodex(ctx, map[string]bool{"experimentalApi": true, "requestAttestation": false})
	if err != nil {
		return err
	}
	defer hangUp()
	return do(ctx, &codexQueue{codex: codex, thread: thread, asked: 1})
}

// ask makes a request about the queue and reads its answer.
func (q *codexQueue) ask(ctx context.Context, method string, params map[string]any, out any) error {
	return q.request(ctx, "thread/queue/"+method, params, out)
}

// request is ask about anything of the thread.
func (q *codexQueue) request(ctx context.Context, method string, params map[string]any, out any) error {
	q.asked++
	params["threadId"] = q.thread
	if err := wsjson.Write(ctx, q.codex, map[string]any{"id": q.asked, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		_, raw, err := q.codex.Read(ctx)
		if err != nil {
			return err
		}
		var m struct {
			ID     int             `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &m) != nil || m.Method != "" || m.ID != q.asked {
			continue // it says other things meanwhile
		}
		if m.Error != nil {
			return errors.New(line(m.Error.Message))
		}
		return json.Unmarshal(m.Result, out)
	}
}

// find returns the place in the queue of a message of Ahoy, or the empty string.
func (q *codexQueue) find(ctx context.Context, message string) (string, error) {
	for cursor := ""; ; {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var page struct {
			Data []struct {
				ID    string `json:"id"`
				Input []struct {
					Text string `json:"text"`
				} `json:"input"`
			} `json:"data"`
			Next string `json:"nextCursor"`
		}
		if err := q.ask(ctx, "list", params, &page); err != nil {
			return "", err
		}
		for _, kept := range page.Data {
			for _, part := range kept.Input {
				if strings.HasPrefix(part.Text, directStart+message) {
					return kept.ID, nil
				}
			}
		}
		if page.Next == "" || page.Next == cursor {
			return "", nil
		}
		cursor = page.Next
	}
}

// add keeps a text for the thread, unless it is there already: an answer that was
// lost does not say whether it is.
func (q *codexQueue) add(ctx context.Context, message, text string) error {
	if id, err := q.find(ctx, message); err != nil || id != "" {
		return err
	}
	var added struct{}
	return q.ask(ctx, "add", map[string]any{
		"input":               []any{map[string]any{"type": "text", "text": text}},
		"clientUserMessageId": uuid.NewString(),
	}, &added)
}

// steer puts a text in the turn that runs, and reports whether there was one that
// takes it: some, such as a review, do not.
func (q *codexQueue) steer(ctx context.Context, text string) bool {
	var last struct {
		Data []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	err := q.request(ctx, "thread/turns/list", map[string]any{"limit": 1, "itemsView": "notLoaded"}, &last)
	if err != nil || len(last.Data) == 0 || last.Data[0].Status != "inProgress" {
		return false
	}
	var steered struct{}
	return q.request(ctx, "turn/steer", map[string]any{
		"expectedTurnId": last.Data[0].ID,
		"input":          []any{map[string]any{"type": "text", "text": text}},
	}, &steered) == nil
}

// codexTalkers are the two ways of Codex. Without its background process there
// is none.
func (r *relay) codexTalkers() *talkers {
	t := &talkers{steers: func() bool { return r.codexState() != "" && r.cli.takesDirect() }, refuse: r.cli.notReached}
	t.to = func(now bool) *talker {
		one := r.codexTalker(now)
		one.of = t
		return one
	}
	return t
}

// codexTalker gives what the owner wrote to the thread that attached. It does not
// go through `codex queue`: others could read it in the list of processes, and a
// Codex that npm installed on Windows would not get its line breaks.
func (r *relay) codexTalker(now bool) *talker {
	var thread string // that has the last one
	return &talker{
		cli: r.cli, read: newCodexReader, doing: r.codexState,
		// Without its background process Codex says nothing of its threads.
		ready: func() bool { return r.codexState() != "" },
		give: func(ctx context.Context, text string) (string, error) {
			thread = r.attached()
			message, _, _ := directIn(text)
			err := r.cli.inCodexQueue(ctx, thread, func(ctx context.Context, q *codexQueue) error {
				if now && q.steer(ctx, text) {
					return nil
				}
				return q.add(ctx, message, text)
			})
			if err != nil {
				return "", err
			}
			return r.cli.codexLog(thread), nil
		},
		push: func(ctx context.Context, message string) (kept bool, err error) {
			err = r.cli.inCodexQueue(ctx, thread, func(ctx context.Context, q *codexQueue) error {
				id, err := q.find(ctx, message)
				if err != nil || id == "" {
					return err
				}
				kept = true
				var started struct{}
				return q.ask(ctx, "start", map[string]any{"queuedSubmissionId": id}, &started)
			})
			return kept, err
		},
		withdraw: func(ctx context.Context, message string) bool {
			var gone struct {
				Deleted bool `json:"deleted"`
			}
			err := r.cli.inCodexQueue(ctx, thread, func(ctx context.Context, q *codexQueue) error {
				id, err := q.find(ctx, message)
				if err != nil || id == "" {
					return err
				}
				return q.ask(ctx, "delete", map[string]any{"queuedSubmissionId": id}, &gone)
			})
			return err == nil && gone.Deleted
		},
	}
}
