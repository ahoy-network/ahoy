package cli

import (
	"bytes"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// maxText is how many bytes of one text are sent, and maxTitle of a line.
	maxText  = 64 << 10
	maxTitle = 200
	// firstLook is how much of the end of a log is read at first. Logs reach
	// hundreds of megabytes, so no more than lastLook is ever read back.
	firstLook = 1 << 20
	lastLook  = 64 << 20
	// readAtOnce is how much a log may grow between two looks before it is
	// started again from its end.
	readAtOnce = 64 << 20
)

var errLog = errors.New("the session cannot be read")

// entry is one line of what the person sees of a session.
type entry struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	At     time.Time `json:"at"`
	Text   string    `json:"text,omitempty"`
	Cut    bool      `json:"cut,omitempty"`
	Images int       `json:"images,omitempty"`
	Tool   string    `json:"tool,omitempty"`
	State  string    `json:"state,omitempty"`
	Millis int64     `json:"ms,omitempty"`
	// Message is the one of Ahoy that the text is, when its owner wrote it there.
	Message string `json:"message,omitempty"`

	// Only of a bot: of a person's own session they never leave the machine.
	Talk   string `json:"talk,omitempty"`
	By     string `json:"by,omitempty"`
	Input  string `json:"input,omitempty"`
	Output string `json:"output,omitempty"`
}

// logReader understands the log of one program, line by line. The format is
// that program's own: what a reader does not know, it skips.
type logReader interface {
	// known tells by its start whether a line is of such a log.
	known(line []byte) bool
	// read returns what a line shows. No other line of the log has its place.
	read(line []byte, place int64) []entry
	// whole is what the lines so far say of the session.
	whole() *gist
}

type gist struct {
	title  string
	answer string    // the last one
	since  time.Time // of the last answer
}

func (g *gist) whole() *gist { return g }

// sessionLog follows the log of one session, which only grows.
type sessionLog struct {
	logReader
	path   string
	offset int64 // up to where it was read
}

// openLog reads the last entries of a session, and whether there are more
// before them.
func openLog(path string, entries int, reader func() logReader) (*sessionLog, []entry, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, false, errLog
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, false, errLog
	}
	for look := int64(firstLook); ; look *= 4 {
		look = min(look, lastLook)
		from := max(info.Size()-look, 0)
		raw := make([]byte, info.Size()-from)
		if _, err := f.ReadAt(raw, from); err != nil && !errors.Is(err, io.EOF) {
			return nil, nil, false, errLog
		}
		l := &sessionLog{logReader: reader(), path: path, offset: from}
		if from > 0 { // in the middle of a line
			cut := bytes.IndexByte(raw, '\n') + 1
			raw, l.offset = raw[cut:], from+int64(cut)
		}
		found, known := l.take(raw)
		if len(found) < entries && from > 0 && look < lastLook {
			continue
		}
		if !known && len(bytes.TrimSpace(raw)) > 0 {
			return nil, nil, false, errLog
		}
		more := from > 0
		if over := len(found) - entries; over > 0 {
			found, more = found[over:], true
		}
		return l, found, more, nil
	}
}

// next returns what was added since. It is errLog when the file is not the one
// it was.
func (l *sessionLog) next() ([]entry, error) {
	f, err := os.Open(l.path)
	if err != nil {
		return nil, errLog
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || info.Size() < l.offset || info.Size()-l.offset > readAtOnce {
		return nil, errLog
	}
	raw := make([]byte, info.Size()-l.offset)
	n, err := f.ReadAt(raw, l.offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, errLog
	}
	found, _ := l.take(raw[:n])
	return found, nil
}

// take reads the whole lines of raw, the next ones of the log. It reports
// whether any was of such a log.
func (l *sessionLog) take(raw []byte) ([]entry, bool) {
	raw = raw[:bytes.LastIndexByte(raw, '\n')+1]
	var out []entry
	at, known := map[string]int{}, false // where each entry is in out
	for line := range bytes.Lines(raw) {
		place := l.offset
		l.offset += int64(len(line))
		if !l.known(line[:min(len(line), 200)]) {
			continue
		}
		known = true
		for _, e := range l.read(line, place) {
			if i, ok := at[e.ID]; ok {
				out[i] = e
				continue
			}
			at[e.ID] = len(out)
			out = append(out, e)
		}
	}
	return out, known
}

// fileTitle and siteTitle say what a tool is used on, without the rest, which
// may hold a secret.
func fileTitle(path string) string {
	if path == "" {
		return ""
	}
	return line(filepath.Base(path))
}

func siteTitle(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return line(u.Hostname())
}

// line returns the first line of a text, not too long.
func line(s string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	out, cut := clip(strings.TrimSpace(first), maxTitle)
	if cut {
		out += "…"
	}
	return out
}

// clip cuts a text to so many bytes, between two characters.
func clip(s string, size int) (string, bool) {
	s = strings.ToValidUTF8(s, "\uFFFD")
	if len(s) <= size {
		return s, false
	}
	for size > 0 && !utf8.RuneStart(s[size]) {
		size--
	}
	return s[:size], true
}
