package botpage

import "github.com/ahoy-network/ahoy/server/internal/panel"

// Card is what is said of who looks at a panel. Connectors read it, in the
// header Ahoy-Viewer and in the panel: fields are only added.
type Card struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Role    string  `json:"role"` // in the channel
	Guest   bool    `json:"guest"`
	Channel Channel `json:"channel"`
}

// Channel is where a panel is looked at.
type Channel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// CardOf is the card of a viewer.
func CardOf(v panel.Viewer) Card {
	return Card{ID: v.User.String(), Name: v.Name, Role: string(v.Role), Guest: v.Guest, Channel: Channel{ID: v.Room.String(), Name: v.Slug}}
}
