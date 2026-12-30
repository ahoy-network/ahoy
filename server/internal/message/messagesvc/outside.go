package messagesvc

import (
	"context"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/message"
	"github.com/ahoy-network/ahoy/server/internal/room"
)

// mayWriteOutside refuses who has no one to write to, before their files are
// taken. Who is outside in a thread never changes.
func (s *Service) mayWriteOutside(ctx context.Context, tenant identity.TenantID, in identity.RoomID, who room.Participant, thread identity.MessageID) error {
	root, err := s.repo.Find(ctx, tenant, in, thread)
	if err != nil {
		return err
	}
	if root.Outside == "" {
		return message.NobodyOutside()
	}
	names, err := s.rooms.Names(ctx, tenant, []room.Participant{who})
	if err != nil {
		return err
	}
	if names[who].Guest {
		return errx.Forbidden("a guest does not write to people outside of Ahoy")
	}
	return nil
}

// Delivered writes down what became of a message sent outside.
func (s *Service) Delivered(ctx context.Context, tenant identity.TenantID, in identity.RoomID, id identity.MessageID, input message.Delivered) error {
	if err := input.Validate(); err != nil {
		return err
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		stream, err := s.repo.Lock(ctx, tenant, in)
		if err != nil {
			return ignoreMissing(err)
		}
		m, err := s.repo.Find(ctx, tenant, in, id)
		if err != nil {
			return ignoreMissing(err)
		}
		if m.DeletedAt != nil || m.Delivery != message.DeliveryWaiting {
			return nil
		}
		m.Delivery, m.DeliveryError = input.State, input.Error
		if err := s.touch(ctx, &stream, &m); err != nil {
			return err
		}
		if err := s.repo.UpdateStream(ctx, stream); err != nil {
			return err
		}
		return s.events.Publish(ctx, message.NewDelivered(m, stream.Rev, s.now()))
	})
}

func ignoreMissing(err error) error {
	if isNotFound(err) {
		return nil
	}
	return err
}
