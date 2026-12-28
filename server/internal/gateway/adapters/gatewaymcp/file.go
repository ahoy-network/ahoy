package gatewaymcp

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/file"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/httpx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/modelcontextprotocol/go-sdk/auth"
)

const (
	// filesPath is where a program uploads and downloads the files its agent
	// sends and reads. It is beside the protocol so that the content does not go
	// through the model.
	filesPath = "/mcp/files"
	// fileSizeHeader says how large the whole file is.
	fileSizeHeader = "Ahoy-File-Size"
	// maxStart is the longest announcement of a file read.
	maxStart = 4 << 10
)

type startFileIn struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

type uploadOut struct {
	ID        string `json:"id"`
	Received  int64  `json:"received"`
	Ready     bool   `json:"ready"`
	PartBytes int    `json:"part_bytes"`
}

// files takes with POST the name and size of a file, with PUT on its id the
// next part, and answers GET with a part. Parts go from an offset.
func (h *Handler) files(w http.ResponseWriter, r *http.Request) {
	c, err := connectionOf(auth.TokenInfoFromContext(r.Context()), r.Header.Get(mcpSessionHeader))
	if err != nil {
		h.refuseFile(w, errx.Validation("say which session this is in "+sessionHeader))
		return
	}
	agent, ok, err := h.commands.Speaker(r.Context(), c)
	if err == nil && !ok {
		err = errx.Business(noWorkspaceText)
	}
	if err != nil {
		h.refuseFile(w, err)
		return
	}
	raw := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, filesPath), "/")
	if raw == "" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "use POST to announce a file", http.StatusMethodNotAllowed)
			return
		}
		h.startFile(w, r, agent)
		return
	}
	id, err := identity.ParseFileID(raw)
	if err != nil {
		h.refuseFile(w, file.NotFound())
		return
	}
	offset, err := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		h.refuseFile(w, errx.Validation("say with offset where the part starts"))
		return
	}
	switch r.Method {
	case http.MethodPut:
		h.appendFile(w, r, agent, id, offset)
	case http.MethodGet:
		h.sendPart(w, r, agent, id, offset)
	default:
		w.Header().Set("Allow", "GET, PUT")
		http.Error(w, "use PUT to upload and GET to download", http.StatusMethodNotAllowed)
	}
}

func (h *Handler) startFile(w http.ResponseWriter, r *http.Request, a gateway.Agent) {
	var in startFileIn
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxStart)).Decode(&in); err != nil {
		h.refuseFile(w, errx.Validation("send the name and the size as JSON"))
		return
	}
	f, err := h.commands.StartFile(r.Context(), a, file.Upload(in))
	h.uploaded(w, f, err)
}

func (h *Handler) appendFile(w http.ResponseWriter, r *http.Request, a gateway.Agent, id identity.FileID, offset int64) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, file.PartBytes))
	if err != nil {
		h.refuseFile(w, errx.Validation("send at most 512 KB at a time"))
		return
	}
	f, err := h.commands.AppendFile(r.Context(), a, id, file.Part{Offset: offset, Data: data})
	h.uploaded(w, f, err)
}

func (h *Handler) uploaded(w http.ResponseWriter, f file.File, err error) {
	if err != nil {
		h.refuseFile(w, err)
		return
	}
	writeJSON(w, http.StatusOK, uploadOut{ID: f.ID.String(), Received: f.Received, Ready: f.Ready(), PartBytes: file.PartBytes})
}

func (h *Handler) sendPart(w http.ResponseWriter, r *http.Request, a gateway.Agent, id identity.FileID, offset int64) {
	f, content, err := h.queries.File(r.Context(), a, id, offset)
	if err != nil {
		h.refuseFile(w, err)
		return
	}
	defer func() { _ = content.Close() }()
	part := make([]byte, max(0, min(file.PartBytes, f.Size-offset)))
	if _, err = content.Seek(offset, io.SeekStart); err == nil {
		_, err = io.ReadFull(content, part)
	}
	if err != nil && !errors.Is(err, io.EOF) {
		h.refuseFile(w, errx.Wrap(err, "read file", errx.TypeInternal))
		return
	}
	for name, value := range (httpx.File{Name: f.Name}).Headers() {
		w.Header().Set(name, value)
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set(fileSizeHeader, strconv.FormatInt(f.Size, 10))
	_, _ = w.Write(part)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// refuseFile answers with a text the agent can act on, in the shape of the
// errors of the API.
func (h *Handler) refuseFile(w http.ResponseWriter, err error) {
	status, code := http.StatusServiceUnavailable, "UNAVAILABLE"
	var e *errx.Error
	if errx.As(err, &e) {
		switch e.Type {
		case errx.TypeValidation, errx.TypeAuthorization, errx.TypeNotFound, errx.TypeConflict, errx.TypeBusiness:
			status, code = e.HTTPStatus, e.Code
		}
	}
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": h.describe("files", err)}})
}
