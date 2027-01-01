package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// askWithin is more than the server holds a request for the outbox.
	askWithin = time.Minute
	// moveWithin is for a request with a piece of a file, or a whole one.
	moveWithin = 5 * time.Minute
	maxPause   = time.Minute
)

// refusal is an answer that would be the same if it were asked again.
type refusal struct {
	Status  int
	Code    string
	Message string
	// Received is how much of a file there is, when a part was not the next.
	Received int64
}

func (r *refusal) Error() string { return fmt.Sprintf("Ahoy answered %d: %s", r.Status, r.Message) }

// ahoy is the contract of docs/integrations/connectors.md.
type ahoy struct {
	url, key string
	client   *http.Client
	pause    time.Duration // the first one between two tries
}

func newAhoy(address, key string) *ahoy {
	return &ahoy{url: strings.TrimRight(address, "/") + "/connect/v1", key: key, client: &http.Client{}, pause: time.Second}
}

type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// message is one that goes to the channel.
type message struct {
	ID     string   `json:"id"`
	Thread string   `json:"thread,omitempty"`
	Title  string   `json:"title,omitempty"`
	From   *person  `json:"from,omitempty"`
	Team   bool     `json:"team,omitempty"`
	Quiet  bool     `json:"quiet,omitempty"` // shown, and wakes no agent
	Wait   int      `json:"wait,omitempty"`  // seconds in which they may write the rest
	Text   string   `json:"text,omitempty"`
	Files  []string `json:"files,omitempty"`
}

// item is one that goes outside.
type item struct {
	ID     string `json:"id"`
	Thread string `json:"thread"`
	Text   string `json:"text"`
	Files  []file `json:"files"`
}

type file struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"`
}

type upload struct {
	ID        string `json:"id"`
	Received  int64  `json:"received"`
	Ready     bool   `json:"ready"`
	PartBytes int64  `json:"part_bytes"`
}

// try makes one request. again says that it is worth repeating, after wait.
func (a *ahoy) try(ctx context.Context, method, path string, body []byte, kind string, take func(io.Reader) error) (again bool, wait time.Duration, err error) {
	request, err := http.NewRequestWithContext(ctx, method, a.url+path, bytes.NewReader(body))
	if err != nil {
		return false, 0, err
	}
	request.Header.Set("Authorization", "Bearer "+a.key)
	if body != nil {
		request.Header.Set("Content-Type", kind)
	}
	answer, err := a.client.Do(request)
	if err != nil {
		return true, 0, err
	}
	defer func() { _ = answer.Body.Close() }()
	if answer.StatusCode < 300 {
		if take == nil {
			return false, 0, nil
		}
		err := take(answer.Body)
		return err != nil, 0, err
	}
	raw, _ := io.ReadAll(io.LimitReader(answer.Body, 64<<10))
	var said struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details struct {
				Received int64 `json:"received"`
			} `json:"details"`
		} `json:"error"`
	}
	no := &refusal{Status: answer.StatusCode, Message: http.StatusText(answer.StatusCode)}
	if json.Unmarshal(raw, &said) == nil && said.Error.Message != "" {
		no.Code, no.Message, no.Received = said.Error.Code, said.Error.Message, said.Error.Details.Received
	}
	if answer.StatusCode == http.StatusTooManyRequests || answer.StatusCode >= 500 {
		seconds, _ := strconv.Atoi(answer.Header.Get("Retry-After"))
		return true, time.Duration(seconds) * time.Second, no
	}
	return false, 0, no
}

// call asks until there is an answer that would not change. It only gives up
// when ctx ends.
func (a *ahoy) call(ctx context.Context, within time.Duration, method, path string, body []byte, kind string, take func(io.Reader) error) error {
	pause, told := a.pause, false
	for {
		one, cancel := context.WithTimeout(ctx, within)
		again, wait, err := a.try(one, method, path, body, kind, take)
		cancel()
		if err == nil || !again {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !told {
			slog.Warn("Ahoy cannot answer now; trying again", "what", method+" "+path, "error", err)
			told = true
		}
		if wait <= 0 {
			wait, pause = pause, min(2*pause, maxPause)
		}
		if !sleep(ctx, wait) {
			return ctx.Err()
		}
	}
}

func sleep(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func (a *ahoy) json(ctx context.Context, method, path string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	var take func(io.Reader) error
	if out != nil {
		take = func(r io.Reader) error { return json.NewDecoder(r).Decode(out) }
	}
	return a.call(ctx, askWithin, method, path, body, "application/json", take)
}

func (a *ahoy) name(ctx context.Context) (string, error) {
	var out struct {
		Name string `json:"name"`
	}
	err := a.json(ctx, http.MethodGet, "", nil, &out)
	return out.Name, err
}

// post brings a message, and returns its id in Ahoy.
func (a *ahoy) post(ctx context.Context, m message) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := a.json(ctx, http.MethodPost, "/messages", m, &out)
	return out.ID, err
}

// work is what Ahoy has for the connector.
type work struct {
	Items []item `json:"items"`
	Calls []call `json:"calls"`
}

// call is something that an agent asks for. It comes once.
type call struct {
	ID        string          `json:"id"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
	Caller    struct {
		Message string `json:"message"` // the one that the agent attends to, as post returned it
	} `json:"caller"`
}

// outbox waits for something to do, and returns nothing when there was none.
func (a *ahoy) outbox(ctx context.Context) (work, error) {
	var out work
	err := a.json(ctx, http.MethodGet, "/outbox", nil, &out)
	return out, err
}

// tool is something that an agent may do with the connector.
type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Input       map[string]any `json:"input"`
	For         string         `json:"for"`
	Delicate    bool           `json:"delicate"` // whether its owner has to approve it each time, when they are asked
}

func (a *ahoy) offer(ctx context.Context, all []tool) error {
	return a.json(ctx, http.MethodPut, "/tools", map[string]any{"tools": all}, nil)
}

// done says what became of a call: it was done, unless there is a problem.
func (a *ahoy) done(ctx context.Context, id, result, problem string) error {
	body := map[string]string{"state": "done", "result": result}
	if problem != "" {
		body = map[string]string{"state": "failed", "error": problem}
	}
	return a.json(ctx, http.MethodPost, "/calls/"+url.PathEscape(id), body, nil)
}

// pairing is how the connector is with its phone.
type pairing struct {
	State   string `json:"state"`
	Code    string `json:"code,omitempty"`
	Seconds int    `json:"seconds,omitempty"`
	How     string `json:"how,omitempty"`
	Account string `json:"account,omitempty"`
	Problem string `json:"problem,omitempty"`
}

type wanted struct {
	Wanted bool `json:"wanted"`
}

// pair tells Ahoy how the phone is, and returns whether someone waits for a code.
func (a *ahoy) pair(ctx context.Context, p pairing) (bool, error) {
	var out wanted
	err := a.json(ctx, http.MethodPut, "/pairing", p, &out)
	return out.Wanted, err
}

// pairingWanted waits for someone who wants a code, and returns false when there
// was none.
func (a *ahoy) pairingWanted(ctx context.Context) (bool, error) {
	var out wanted
	err := a.json(ctx, http.MethodGet, "/pairing", nil, &out)
	return out.Wanted, err
}

// setting is something that an administrator may change in Ahoy.
type setting struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Hint    string `json:"hint,omitempty"`
	Type    string `json:"type"`
	Default string `json:"default"`

	Options []option `json:"options,omitempty"`
	When    *when    `json:"when,omitempty"`
}

// when is what another setting has to have for this one to be shown.
type when struct {
	ID string `json:"id"`
	Is string `json:"is"`
}

type option struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

type settings struct {
	Revision int64             `json:"revision"`
	Values   map[string]string `json:"values"`
}

// declare says what may be configured, and returns what was chosen.
func (a *ahoy) declare(ctx context.Context, all []setting) (settings, error) {
	var out settings
	err := a.json(ctx, http.MethodPut, "/settings", map[string]any{"settings": all}, &out)
	return out, err
}

// settings waits for others than those of a revision, and returns the same when
// there were none.
func (a *ahoy) settings(ctx context.Context, after int64) (settings, error) {
	var out settings
	err := a.json(ctx, http.MethodGet, "/settings?after="+strconv.FormatInt(after, 10), nil, &out)
	return out, err
}

// complain says which settings of a revision are wrong, and why.
func (a *ahoy) complain(ctx context.Context, revision int64, problems map[string]string) error {
	err := a.json(ctx, http.MethodPost, "/settings", map[string]any{"revision": revision, "problems": problems}, nil)
	var no *refusal
	if errors.As(err, &no) && no.Status == http.StatusConflict {
		return nil // they changed meanwhile
	}
	return err
}

// settle says what became of an item: it was sent, unless there is a problem.
func (a *ahoy) settle(ctx context.Context, id, problem string) error {
	body := map[string]string{"state": "sent"}
	if problem != "" {
		body = map[string]string{"state": "failed", "error": clip(problem, 300)}
	}
	err := a.json(ctx, http.MethodPost, "/outbox/"+url.PathEscape(id), body, nil)
	var no *refusal
	if errors.As(err, &no) && (no.Status == http.StatusNotFound || no.Status == http.StatusConflict) {
		return nil // it was answered already, or its message is gone
	}
	return err
}

// upload gives a file to Ahoy, and returns the id for its message.
func (a *ahoy) upload(ctx context.Context, name string, size int64, content io.ReaderAt) (string, error) {
	var up upload
	if err := a.json(ctx, http.MethodPost, "/files", map[string]any{"name": name, "size": size}, &up); err != nil {
		return "", err
	}
	if up.PartBytes <= 0 {
		return "", errors.New("no size of the parts in the answer of Ahoy")
	}
	id, buf := up.ID, make([]byte, up.PartBytes)
	for !up.Ready {
		at := up.Received
		n, err := content.ReadAt(buf[:min(up.PartBytes, size-at)], at)
		if n == 0 {
			return "", fmt.Errorf("read the file to upload: %w", err)
		}
		err = a.call(ctx, moveWithin, http.MethodPut, "/files/"+url.PathEscape(id)+"?offset="+strconv.FormatInt(at, 10), buf[:n], "application/octet-stream",
			func(r io.Reader) error { return json.NewDecoder(r).Decode(&up) })
		var no *refusal
		if errors.As(err, &no) && no.Status == http.StatusConflict && no.Received > at {
			up.Received, up.Ready = no.Received, no.Received == size
			continue
		}
		if err != nil {
			return "", err
		}
		if !up.Ready && up.Received <= at {
			return "", errors.New("the file does not go on in Ahoy")
		}
	}
	return id, nil
}

// download writes a file of an item. It begins again when it is cut.
func (a *ahoy) download(ctx context.Context, id string, to io.WriteSeeker) error {
	return a.call(ctx, moveWithin, http.MethodGet, "/files/"+url.PathEscape(id), nil, "", func(r io.Reader) error {
		if _, err := to.Seek(0, io.SeekStart); err != nil {
			return err
		}
		_, err := io.Copy(to, r)
		return err
	})
}
