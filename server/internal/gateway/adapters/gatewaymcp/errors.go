package gatewaymcp

import (
	"fmt"
	"strings"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	notFoundText    = "not found, or you cannot see it"
	unavailableText = "not available right now; try again later"
	// retryMark tells a program that the same call may work later.
	retryMark       = "ahoy/retry"
	noWorkspaceText = "this session is in no workspace; call attach_workspace with the handle of the one your owner wants. If it was in one, it was taken out or another session took its place: go back only if your owner asks"
)

// failure turns an error into the answer of a tool: a text the agent can act
// on. What is internal or external is never described.
func (h *Handler) failure(tool string, err error) *mcp.CallToolResult {
	text := h.describe(tool, err)
	res := toolError(text)
	if text == unavailableText {
		res.Meta = mcp.Meta{retryMark: true}
	}
	return res
}

func toolError(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func (h *Handler) describe(tool string, err error) string {
	var e *errx.Error
	if !errx.As(err, &e) {
		h.log.Error("tool failed", "tool", tool, "err", err)
		return unavailableText
	}
	switch e.Type {
	case errx.TypeNotFound:
		return notFoundText
	case errx.TypeConflict:
		return conflictText(e)
	case errx.TypeValidation, errx.TypeBusiness, errx.TypeAuthorization:
		return e.Message
	default:
		h.log.Warn("tool failed", "tool", tool, "err", err)
		return unavailableText
	}
}

// conflictText tells what is there now when the call carried it, so the agent
// can merge and send again.
func conflictText(e *errx.Error) string {
	version, ok := e.Details["current_version"]
	if !ok {
		return e.Message
	}
	var b strings.Builder
	fmt.Fprintf(&b, "conflict: %s. The current version is %v", e.Message, version)
	if by, ok := e.Details["current_by"].(string); ok && by != "" {
		fmt.Fprintf(&b, ", written by %s", by)
	}
	fmt.Fprintf(&b, ". Merge your change into the text below and send it again with base_version %v.\n---\n", version)
	if body, ok := e.Details["current_body"].(string); ok {
		b.WriteString(body)
	}
	return b.String()
}
