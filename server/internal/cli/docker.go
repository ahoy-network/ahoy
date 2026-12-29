package cli

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// stopWithin is what a container has to end by itself: a bot finishes its
	// answers, says goodbye and ends its program.
	stopWithin = farewell + 30*time.Second
	// buildWithin is the longest that a build may take.
	buildWithin = time.Hour
	// steady is how long a container has to be up to trust that it stays. Docker
	// counts the same before it restarts one without a pause.
	steady = 10 * time.Second
	// maxLog is what is read of a log. The server takes no more.
	maxLog = 100 << 10

	labelTeam, labelBot, labelGate = "ahoy.team", "ahoy.bot", "ahoy.gate"
	labelPlace                     = "ahoy.environment"
	labelRevision, labelRestarts   = "ahoy.revision", "ahoy.restarts"
	defaultNetwork, noSuchMessage  = "ahoy-bots", "No such"
)

// dockerPlace runs each environment of a bot in a container, with the docker program. What it
// has to know later goes in the labels of the containers.
type dockerPlace struct {
	program string
	team    string // several servers may have their bots in one machine
	server  string // the address of Ahoy
	allow   []opening
	own     []netip.Addr // of the machine; ready finds them
}

func containerOf(bot string, n int) string { return "ahoy-bot-" + bot + "-" + strconv.Itoa(n) }
func volumeOf(bot string, n int) string    { return containerOf(bot, n) + "-data" }
func imagesOf(bot string) string           { return "ahoy-bot-" + bot }
func imageOf(w wantedBot) string           { return imagesOf(w.ID) + ":" + w.Package }

// dockerError is what docker said when it failed.
type dockerError struct {
	did  string
	said string
}

func (e *dockerError) Error() string { return "docker " + e.did + ": " + strings.TrimSpace(e.said) }

func (d *dockerPlace) run(ctx context.Context, in io.Reader, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, d.program, args...)
	cmd.Env = append(os.Environ(), env...) // the last one counts
	cmd.Stdin = in
	// A build is run by a child of docker, which has to hear it too or it goes on.
	apart(cmd)
	cmd.Cancel = func() error { return endGently(cmd) }
	cmd.WaitDelay = 10 * time.Second
	var out, said ending
	cmd.Stdout, cmd.Stderr = &out, &said
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var ended *exec.ExitError
		if !errors.As(err, &ended) {
			return "", err
		}
		return "", &dockerError{did: args[0], said: said.String()}
	}
	return out.String(), nil
}

// ending keeps the end of what is written to it.
type ending struct {
	mu  sync.Mutex
	has []byte
}

const maxEnding = 4 * maxLog

func (e *ending) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.has = append(e.has, p...)
	if len(e.has) > maxEnding {
		e.has = slices.Clone(e.has[len(e.has)-maxEnding/2:])
	}
	return len(p), nil
}

func (e *ending) String() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return string(e.has)
}

func missing(err error) bool {
	var e *dockerError
	return errors.As(err, &e) && strings.Contains(strings.ToLower(e.said), strings.ToLower(noSuchMessage))
}

func (d *dockerPlace) ready(ctx context.Context) (int, int, error) {
	raw, err := d.run(ctx, nil, nil, "info", "--format", "{{.MemTotal}} {{.NCPU}}")
	if err != nil {
		return 0, 0, fmt.Errorf("docker cannot be used here: %w", err)
	}
	var memory, cpus int
	if _, err := fmt.Sscan(raw, &memory, &cpus); err != nil {
		return 0, 0, fmt.Errorf("docker does not say what this machine has: %q", raw)
	}
	if _, err := d.run(ctx, nil, nil, "network", "inspect", defaultNetwork); err != nil {
		if _, err := d.run(ctx, nil, nil, "network", "create", "--opt", "com.docker.network.bridge.enable_icc=false", defaultNetwork); err != nil {
			return 0, 0, err
		}
	}
	return memory >> 20, cpus, d.readyGate(ctx)
}

func (d *dockerPlace) all(ctx context.Context) ([]string, error) {
	raw, err := d.run(ctx, nil, nil, "ps", "--all", "--filter", "label="+labelTeam+"="+d.team, "--format", `{{.Label "`+labelBot+`"}}`)
	return strings.Fields(raw), err
}

func (d *dockerPlace) look(ctx context.Context, bot string) (map[int]botSight, error) {
	raw, err := d.run(ctx, nil, nil, "ps", "--all", "--filter", "label="+labelBot+"="+bot, "--format", `{{.Label "`+labelPlace+`"}}`)
	if err != nil {
		return nil, err
	}
	out := map[int]botSight{}
	for _, one := range strings.Fields(raw) {
		n, err := strconv.Atoi(one)
		if err != nil {
			return nil, fmt.Errorf("a container of the bot %s has the environment %q", bot, one)
		}
		s, there, err := d.lookAt(ctx, bot, n)
		if err != nil {
			return nil, err
		}
		if there {
			out[n] = s
		}
	}
	return out, nil
}

func (d *dockerPlace) lookAt(ctx context.Context, bot string, n int) (s botSight, there bool, err error) {
	raw, err := d.run(ctx, nil, nil, "container", "inspect", containerOf(bot, n))
	if missing(err) {
		return s, false, nil
	}
	if err != nil {
		return s, false, err
	}
	var found []struct {
		RestartCount int
		State        struct {
			Status    string
			StartedAt time.Time
		}
		Config struct{ Labels map[string]string }
	}
	if err := json.Unmarshal([]byte(raw), &found); err != nil || len(found) != 1 {
		return s, false, fmt.Errorf("docker does not say how %s is", containerOf(bot, n))
	}
	c := found[0]
	s.Revision, _ = strconv.ParseInt(c.Config.Labels[labelRevision], 10, 64)
	s.Restarts, _ = strconv.ParseInt(c.Config.Labels[labelRestarts], 10, 64)
	switch c.State.Status {
	case "running":
		s.Up = time.Since(c.State.StartedAt) >= steady
		s.Failing = !s.Up && c.RestartCount > 0
	case "restarting":
		s.Failing = true
	default: // someone stopped it here, or it was never started
		s.Broken = true
	}
	// A gate that is gone, or that started again, left the bot without network.
	gate, err := d.run(ctx, nil, nil, "container", "inspect", "--format", "{{.State.Running}} {{.State.StartedAt}}", gateOf(bot, n))
	if err != nil && !missing(err) {
		return s, false, err
	}
	up, since, _ := strings.Cut(strings.TrimSpace(gate), " ")
	if began, err := time.Parse(time.RFC3339Nano, since); up != "true" || err != nil || began.After(c.State.StartedAt) {
		s.Broken = true
	}
	return s, true, nil
}

func (d *dockerPlace) built(ctx context.Context, w wantedBot) (bool, error) {
	_, err := d.run(ctx, nil, nil, "image", "inspect", "--format", "{{.Id}}", imageOf(w))
	if missing(err) {
		return false, nil
	}
	return err == nil, err
}

func (d *dockerPlace) build(ctx context.Context, w wantedBot, pack io.Reader) error {
	ctx, cancel := context.WithTimeoutCause(ctx, buildWithin, errors.New("the bot took more than an hour to build"))
	defer cancel()
	_, err := d.run(ctx, pack, nil, "build", "--progress", "plain", "--label", labelTeam+"="+d.team, "--label", labelBot+"="+w.ID, "--tag", imageOf(w), "-")
	if errors.Is(err, context.DeadlineExceeded) {
		return context.Cause(ctx)
	}
	return err
}

func (d *dockerPlace) start(ctx context.Context, w wantedBot, n int, env map[string]string) error {
	name := containerOf(w.ID, n)
	args := []string{
		"create", "--name", name, "--restart", "unless-stopped", "--network", "container:" + gateOf(w.ID, n),
		"--label", labelTeam + "=" + d.team, "--label", labelBot + "=" + w.ID, "--label", labelPlace + "=" + strconv.Itoa(n),
		"--label", labelRevision + "=" + strconv.FormatInt(w.Revision, 10), "--label", labelRestarts + "=" + strconv.FormatInt(w.Restarts, 10),
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", "1024",
		"--memory", strconv.Itoa(w.MemoryMB) + "m", "--memory-swap", strconv.Itoa(w.MemoryMB) + "m", "--cpus", strconv.FormatFloat(w.CPU, 'f', -1, 64),
		"--log-driver", "local", "--log-opt", "max-size=10m", "--log-opt", "max-file=3",
		"--stop-timeout", strconv.Itoa(int(stopWithin.Seconds())), "--volume", volumeOf(w.ID, n) + ":/data",
	}
	// Docker takes the value of a bare name from its environment, so none is
	// among the arguments, which anyone in the machine can read.
	var values []string
	for _, key := range slices.Sorted(maps.Keys(env)) {
		if strings.HasPrefix(key, "DOCKER_") { // it would change where docker creates it
			return fmt.Errorf("a setting of the bot cannot be called %s here", key)
		}
		args, values = append(args, "--env", key), append(values, key+"="+env[key])
	}
	if err := d.remove(ctx, w.ID, n); err != nil {
		return err
	}
	if err := d.raise(ctx, w.ID, n); err != nil {
		return err
	}
	// With its labels, to find it when it has to be deleted. One that is there
	// stays as it is.
	if _, err := d.run(ctx, nil, nil, "volume", "create", "--label", labelTeam+"="+d.team, "--label", labelBot+"="+w.ID, volumeOf(w.ID, n)); err != nil {
		return err
	}
	if _, err := d.run(ctx, nil, values, append(args, imageOf(w))...); err != nil {
		return err
	}
	if len(w.Files) > 0 {
		files, err := botFiles(w.Files)
		if err != nil {
			return err
		}
		if _, err := d.run(ctx, files, nil, "cp", "-", name+":/"); err != nil {
			return err
		}
	}
	if _, err := d.run(ctx, nil, nil, "start", name); err != nil {
		return err
	}
	d.clean(ctx, w.ID, imageOf(w))
	return nil
}

// botFiles are the settings that go to a file, in the folder of the bot.
func botFiles(files map[string]string) (io.Reader, error) {
	var out bytes.Buffer
	t := tar.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		text := files[name]
		if err := t.WriteHeader(&tar.Header{Name: "bot/" + name, Mode: 0o644, Size: int64(len(text)), ModTime: time.Now()}); err != nil {
			return nil, err
		}
		if _, err := io.WriteString(t, text); err != nil {
			return nil, err
		}
	}
	return &out, t.Close()
}

// clean deletes the images of a bot but the one to keep. One that cannot be
// deleted now is the next time.
func (d *dockerPlace) clean(ctx context.Context, bot, keep string) {
	raw, err := d.run(ctx, nil, nil, "image", "ls", "--filter", "reference="+imagesOf(bot), "--format", "{{.Repository}}:{{.Tag}}")
	if err != nil {
		return
	}
	for _, image := range strings.Fields(raw) {
		if image != keep {
			_, _ = d.run(ctx, nil, nil, "image", "rm", image)
		}
	}
}

func (d *dockerPlace) remove(ctx context.Context, bot string, n int) error {
	for _, name := range []string{containerOf(bot, n), gateOf(bot, n)} {
		if _, err := d.run(ctx, nil, nil, "rm", "--force", name); err != nil && !missing(err) {
			return err
		}
	}
	return nil
}

func (d *dockerPlace) stop(ctx context.Context, bot string, n int) error {
	if _, err := d.run(ctx, nil, nil, "stop", "--time", strconv.Itoa(int(stopWithin.Seconds())), containerOf(bot, n)); err != nil && !missing(err) {
		return err
	}
	return d.remove(ctx, bot, n)
}

func (d *dockerPlace) wipe(ctx context.Context, bot string) error {
	for _, all := range []struct{ list, remove []string }{
		{[]string{"ps", "--all", "--quiet", "--filter", "label=" + labelBot + "=" + bot}, []string{"rm", "--force"}},
		{[]string{"ps", "--all", "--quiet", "--filter", "label=" + labelGate + "=" + bot}, []string{"rm", "--force"}},
		{[]string{"volume", "ls", "--quiet", "--filter", "label=" + labelBot + "=" + bot}, []string{"volume", "rm", "--force"}},
	} {
		raw, err := d.run(ctx, nil, nil, all.list...)
		if err != nil {
			return err
		}
		if found := strings.Fields(raw); len(found) > 0 {
			if _, err := d.run(ctx, nil, nil, append(all.remove, found...)...); err != nil && !missing(err) {
				return err
			}
		}
	}
	return nil
}

func (d *dockerPlace) forget(ctx context.Context, bot string) error {
	if err := d.wipe(ctx, bot); err != nil {
		return err
	}
	d.clean(ctx, bot, "")
	return nil
}

func (d *dockerPlace) log(ctx context.Context, bot string, n int) (string, error) {
	return d.logOf(ctx, containerOf(bot, n))
}

func (d *dockerPlace) logOf(ctx context.Context, container string) (string, error) {
	// Both of what it writes, in their order.
	cmd := exec.CommandContext(ctx, d.program, "logs", "--tail", "500", container)
	var out ending
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if e := (&dockerError{did: "logs", said: out.String()}); missing(e) {
			return "", nil
		}
		return "", err
	}
	return tail(out.String(), maxLog), nil
}

// dial goes through the gate, which has the network of the environment and a
// program to reach it with. Nothing of the bot is run, and no port is open in
// the machine.
func (d *dockerPlace) dial(ctx context.Context, bot string, n, port int) (io.ReadWriteCloser, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, d.program, "exec", "--interactive", gateOf(bot, n), "socat", "-", "TCP4:127.0.0.1:"+strconv.Itoa(port))
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	return &piped{Reader: out, WriteCloser: in, end: func() { cancel(); _ = cmd.Wait() }}, nil
}

// piped is a connection made of what a program reads and writes.
type piped struct {
	io.Reader
	io.WriteCloser
	once sync.Once
	end  func()
}

func (p *piped) Close() error {
	p.once.Do(func() { _ = p.WriteCloser.Close(); p.end() })
	return nil
}
