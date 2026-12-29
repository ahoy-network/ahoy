package push

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/event"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Event types.
const (
	EventDeviceAdded   = "push.device_added"
	EventDeviceRemoved = "push.device_removed"
)

// DeviceChanged v1 is the payload of both. Add fields freely; renaming or
// removing one means v2.
type DeviceChanged struct {
	Device identity.PushDeviceID `json:"device"`
	User   identity.UserID       `json:"user"`
}

// NewDeviceAdded is published when a person turns notices on somewhere.
func NewDeviceAdded(d Device) event.Event {
	return newEvent(EventDeviceAdded, d, "Turned on notices on a device", d.CreatedAt)
}

// NewDeviceRemoved is published when a device stops getting them.
func NewDeviceRemoved(d Device, at time.Time) event.Event {
	return newEvent(EventDeviceRemoved, d, "Notices were turned off on a device", at)
}

func newEvent(typ string, d Device, summary string, at time.Time) event.Event {
	return event.New(typ, 1, d.Tenant, event.Actor{Tenant: d.Tenant, User: d.User}, event.Subject{Kind: "push_device", ID: d.ID.String()},
		summary, at, DeviceChanged{Device: d.ID, User: d.User})
}
