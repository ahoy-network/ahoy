package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"
)

const (
	acpVersion = 1
	// acpStart is how long a program may take to answer anything but a prompt.
	acpStart = 2 * time.Minute
	// acpSteer is how long it may take to say whether it took what it was told
	// in the middle of a turn.
	acpSteer = 30 * time.Second
	// codeAuthRequired is what a program that is not signed in answers.
	codeAuthRequired = -32000
	// lastWords is how long a program may take to end once it is told to.
	lastWords = 3 * time.Second
)

var errEnded = errors.New("the program of the bot ended")

// acpError is a refusal of the program.
type acpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *acpError) Error() string { return e.Message }

// acpAbilities is what a program says it can do, as far as a bot needs it.
type acpAbilities struct {
	LoadSession bool `json:"loadSession"`
	MCP         struct {
		HTTP bool `json:"http"`
	} `json:"mcpCapabilities"`
	Session struct {
		Resume json.RawMessage `json:"resume"`
		Close  json.RawMessage `json:"close"`
	} `json:"sessionCapabilities"`
}

func offered(ability json.RawMessage) bool { return len(ability) > 0 && string(ability) != "null" }

// acp is a running program that speaks the Agent Client Protocol over its
// standard input and output.
type acp struct {
	can  acpAbilities
	name string // what it calls itself
	// steers says that it takes what is said to it in the middle of a turn.
	steers bool
	// refused hears of each permission it asked for: a bot has nobody to ask.
	refused func(what string)
	// updated hears what it says of a turn while it works.
	updated func(session string, update json.RawMessage)

	in  io.WriteCloser
	end func()

	out  sync.Mutex // one message at a time
	mu   sync.Mutex
	last int
	wait map[int]chan acpAnswer
	done chan struct{}
}

type acpAnswer struct {
	Result json.RawMessage `json:"result"`
	Error  *acpError       `json:"error"`
}

// startACP starts the program and agrees on the protocol with it.
func startACP(ctx context.Context, command []string, dir string, env []string, say func(line string), refused func(string), updated func(string, json.RawMessage)) (*acp, error) {
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir, cmd.Env = dir, env
	apart(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	diagnostics, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("the program of the bot does not start: %w", err)
	}
	a := &acp{refused: refused, updated: updated, in: in, wait: map[int]chan acpAnswer{}, done: make(chan struct{})}
	a.end = func() {
		_ = in.Close()
		select {
		case <-a.done:
		case <-time.After(lastWords):
		}
		endAll(cmd)
		<-a.done
	}
	var reading sync.WaitGroup
	reading.Go(func() { eachLine(out, a.hear) })
	reading.Go(func() { eachLine(diagnostics, func(line []byte) { say(string(line)) }) })
	go func() {
		reading.Wait()
		_ = cmd.Wait()
		close(a.done)
	}()

	var hello struct {
		Version int          `json:"protocolVersion"`
		Can     acpAbilities `json:"agentCapabilities"`
		Info    struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"agentInfo"`
		Meta struct {
			Steering struct {
				Supported bool `json:"supported"`
			} `json:"steering"`
		} `json:"_meta"`
	}
	err = a.call(ctx, "initialize", map[string]any{
		"protocolVersion":    acpVersion,
		"clientInfo":         map[string]any{"name": "ahoy", "version": Version},
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": false, "writeTextFile": false}, "terminal": false},
	}, &hello)
	if err == nil && hello.Version != acpVersion {
		err = fmt.Errorf("it speaks version %d of ACP, and ahoy version %d", hello.Version, acpVersion)
	}
	if err != nil {
		a.end()
		return nil, fmt.Errorf("the program of the bot does not start: %w", err)
	}
	a.can, a.name, a.steers = hello.Can, hello.Info.Name+" "+hello.Info.Version, hello.Meta.Steering.Supported
	return a, nil
}

func eachLine(from io.Reader, then func([]byte)) {
	in := bufio.NewReader(from)
	for {
		line, err := in.ReadBytes('\n')
		if len(line) > 1 {
			then(line)
		}
		if err != nil {
			return
		}
	}
}

func (a *acp) running() bool {
	select {
	case <-a.done:
		return false
	default:
		return true
	}
}

// hear handles one message of the program.
func (a *acp) hear(line []byte) {
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
		acpAnswer
	}
	if json.Unmarshal(line, &m) != nil {
		return // programs print other things too
	}
	if m.Method == "" {
		var id int
		if json.Unmarshal(m.ID, &id) != nil {
			return
		}
		a.mu.Lock()
		waiting := a.wait[id]
		delete(a.wait, id)
		a.mu.Unlock()
		if waiting != nil {
			waiting <- m.acpAnswer
		}
		return
	}
	if len(m.ID) == 0 {
		var news struct {
			Session string          `json:"sessionId"`
			Update  json.RawMessage `json:"update"`
		}
		if m.Method == "session/update" && json.Unmarshal(m.Params, &news) == nil {
			a.updated(news.Session, news.Update)
		}
		return
	}
	answer := map[string]any{"jsonrpc": "2.0", "id": m.ID}
	if m.Method == "session/request_permission" {
		answer["result"] = map[string]any{"outcome": a.refuse(m.Params)}
	} else {
		answer["error"] = acpError{Code: codeMethodNotFound, Message: "ahoy does not offer " + m.Method}
	}
	_ = a.write(answer)
}

// refuse says no to a permission the program asks for. What a bot may do is
// decided by its container and by Ahoy, so the program should not ask.
func (a *acp) refuse(params json.RawMessage) map[string]any {
	var in struct {
		Tool struct {
			Title string `json:"title"`
		} `json:"toolCall"`
		Options []struct {
			ID   string `json:"optionId"`
			Kind string `json:"kind"`
		} `json:"options"`
	}
	_ = json.Unmarshal(params, &in)
	a.refused(in.Tool.Title)
	for _, o := range in.Options {
		if o.Kind == "reject_once" {
			return map[string]any{"outcome": "selected", "optionId": o.ID}
		}
	}
	return map[string]any{"outcome": "cancelled"}
}

func (a *acp) write(message any) error {
	raw, err := json.Marshal(message)
	if err != nil {
		return err
	}
	a.out.Lock()
	defer a.out.Unlock()
	if _, err := a.in.Write(append(raw, '\n')); err != nil {
		return errEnded
	}
	return nil
}

// call asks the program something and waits for as long as ctx lets it.
func (a *acp) call(ctx context.Context, method string, params, out any) error {
	if method != "session/prompt" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, acpStart)
		defer cancel()
	}
	answered := make(chan acpAnswer, 1)
	a.mu.Lock()
	a.last++
	id := a.last
	a.wait[id] = answered
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.wait, id)
		a.mu.Unlock()
	}()
	if err := a.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return err
	}
	select {
	case got := <-answered:
		if got.Error != nil {
			return got.Error
		}
		if out == nil {
			return nil
		}
		return json.Unmarshal(got.Result, out)
	case <-a.done:
		return errEnded
	case <-ctx.Done():
		return fmt.Errorf("%s: %w", method, ctx.Err())
	}
}

// prompt runs a turn. One that takes longer than ctx lets it is cancelled. When
// halt is closed the program is told to stop, and this waits until it did.
func (a *acp) prompt(ctx context.Context, session, text string, halt <-chan struct{}) error {
	var turn struct {
		StopReason string `json:"stopReason"`
	}
	cancel := func() {
		_ = a.write(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": session}})
	}
	ended := make(chan struct{})
	var telling sync.WaitGroup
	telling.Go(func() {
		select {
		case <-halt:
		case <-ended:
			return
		}
		for {
			cancel()
			select {
			case <-time.After(cancelAgain):
			case <-ended:
				return
			}
		}
	})
	err := a.call(ctx, "session/prompt", map[string]any{
		"sessionId": session, "prompt": []any{map[string]any{"type": "text", "text": text}},
	}, &turn)
	close(ended)
	telling.Wait()
	switch {
	case ctx.Err() != nil:
		cancel()
	case closed(halt) && (err != nil || turn.StopReason != "end_turn"):
		return errHalted
	}
	if err == nil && turn.StopReason != "end_turn" {
		return fmt.Errorf("the turn ended early: %s", turn.StopReason)
	}
	return err
}

// steer says something in the turn that runs in a session. It reports false when
// none runs there: then the program took nothing, and began nothing either. The
// method is an extension of ACP that several programs share.
func (a *acp) steer(ctx context.Context, session, text string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, acpSteer)
	defer cancel()
	var came struct {
		Outcome string `json:"outcome"`
	}
	err := a.call(ctx, "_session/steering", map[string]any{
		"sessionId": session, "prompt": []any{map[string]any{"type": "text", "text": text}},
		"_meta": map[string]any{"steering": map[string]any{"idleBehavior": "promptRequired"}},
	}, &came)
	switch {
	case err != nil:
		return false, err
	case came.Outcome == "injected", came.Outcome == "startedNewTurn": // either way the program has it
		return true, nil
	case came.Outcome == "promptRequired":
		return false, nil
	}
	return false, fmt.Errorf("it answered %q to what was said while it works", came.Outcome)
}
