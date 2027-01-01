package gatewaysvc

import (
	"context"
	"encoding/json"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/ahoy-network/ahoy/server/internal/permission"
)

// Tools returns what the connectors of an agent can do.
func (s *Service) Tools(ctx context.Context, a gateway.Agent, messages []identity.MessageID) ([]notice.Offered, error) {
	if err := s.require(ctx, a, permission.RoomRead); err != nil {
		return nil, err
	}
	w, err := s.workspace(ctx, a)
	if err != nil {
		return nil, err
	}
	return s.connectors.Offered(ctx, a.Tenant, a.Participant(), messages, w.TrustsOutside())
}

// UseTool uses a tool of a connector as the agent.
func (s *Service) UseTool(ctx context.Context, a gateway.Agent, input notice.Ask) (gateway.Acted, error) {
	if err := input.Validate(); err != nil {
		return gateway.Acted{}, err
	}
	if err := s.require(ctx, a, permission.MessageSend); err != nil {
		return gateway.Acted{}, err
	}
	w, err := s.workspace(ctx, a)
	if err != nil {
		return gateway.Acted{}, err
	}
	input.Trusted = w.TrustsOutside()
	used, err := s.connectors.UseTool(ctx, a.Tenant, a.Participant(), input)
	if err != nil || !used.Offered.Replies() {
		return gateway.Acted{Call: used.Call}, err
	}
	var said struct {
		Text  string            `json:"text"`
		Files []identity.FileID `json:"files"`
	}
	if err := json.Unmarshal(input.Object(), &said); err != nil {
		return gateway.Acted{}, errx.Validation("say in text what to write, and in files the ids that upload_file returned")
	}
	sent, err := s.post(ctx, a, used.Room, message.Post{
		Body: said.Text, Files: said.Files, Thread: used.Thread, ClientKey: input.ClientKey, Tool: a.Tool, ToOutside: true,
	}, used.Offered.Grant == notice.GrantAsk)
	return gateway.Acted{Sent: &sent}, err
}
