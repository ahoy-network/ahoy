package gatewaysvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/gateway"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/room"
	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

// bounds are how far a bot may go from the conversation it is in. The zero
// value has no limits.
type bounds struct {
	limited bool
	here    identity.RoomID
	reads   workspace.Reach
	writes  workspace.Reach
}

func (b bounds) within(reach workspace.Reach, r room.Room) bool {
	switch {
	case !b.limited, reach == workspace.ReachAll, r.ID == b.here:
		return true
	}
	return reach == workspace.ReachChannels && r.Kind == room.KindRoom
}

// bounds returns the limits that the person in charge gave a bot, as they are
// now. An agent of a person has none, nor has a bot that does not say where it
// is.
func (s *Service) bounds(ctx context.Context, a gateway.Agent) (bounds, error) {
	if !a.At.Known {
		return bounds{}, nil
	}
	w, err := s.workspace(ctx, a)
	if err != nil || !w.Bot {
		return bounds{}, err
	}
	b := bounds{limited: true, here: a.At.Room, reads: w.Reads, writes: w.Writes}
	if a.At.Message.IsZero() {
		return b, nil
	}
	found, err := s.messages.GetMany(ctx, a.Tenant, []identity.MessageID{a.At.Message})
	if err != nil {
		return bounds{}, err
	}
	for _, m := range found {
		if b.here.IsZero() {
			b.here = m.Room
		}
		if (m.Outside != "" || m.Outsider != "") && !w.TrustsOutside() {
			b.reads, b.writes = workspace.ReachHere, workspace.ReachHere
		}
	}
	return b, nil
}

// mayRead refuses what the person in charge of a bot does not let it read from
// where it is.
func (s *Service) mayRead(ctx context.Context, a gateway.Agent, in identity.RoomID) error {
	b, err := s.bounds(ctx, a)
	if err != nil {
		return err
	}
	return s.reaches(ctx, a, b, b.reads, in, "read")
}

// mayWrite is mayRead for what it writes.
func (s *Service) mayWrite(ctx context.Context, a gateway.Agent, in identity.RoomID) error {
	b, err := s.bounds(ctx, a)
	if err != nil {
		return err
	}
	return s.reaches(ctx, a, b, b.writes, in, "write in")
}

// mayWriteTo refuses a direct message, before there is one.
func (s *Service) mayWriteTo(ctx context.Context, a gateway.Agent) error {
	b, err := s.bounds(ctx, a)
	if err != nil || b.within(b.writes, room.Room{Kind: room.KindDM, ID: identity.NewRoomID()}) {
		return err
	}
	return tooFar("write in", b.writes)
}

func (s *Service) reaches(ctx context.Context, a gateway.Agent, b bounds, reach workspace.Reach, in identity.RoomID, what string) error {
	if b.within(reach, room.Room{ID: in}) {
		return nil
	}
	found, err := s.rooms.GetMany(ctx, a.Tenant, []identity.RoomID{in})
	if err != nil {
		return err
	}
	if len(found) == 1 && b.within(reach, found[0]) {
		return nil
	}
	return tooFar(what, reach)
}

// tooFar says the same about a room that there is and about one there is not.
func tooFar(what string, reach workspace.Reach) error {
	where := "the conversation you are in"
	if reach == workspace.ReachChannels {
		where += " and the channels you are in, not other direct messages"
	}
	return errx.Forbidden("the person in charge of you lets you " + what + " only " + where + ". Do not look for another way: if it is needed, say so in your answer")
}
