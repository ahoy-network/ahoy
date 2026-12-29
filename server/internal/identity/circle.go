package identity

import "slices"

// Circle is who someone finds in a team: everyone or, when they are a guest,
// whoever shares a conversation with them. The agents of a guest are found only
// by who shares one with the agent. The zero value finds nobody.
type Circle struct {
	Everyone bool
	Guests   []UserID      // who is one in the team, found or not
	People   []UserID      // who is found without Everyone
	Agents   []WorkspaceID // the ones they share a conversation with
}

// HasPerson reports whether the person is found.
func (c Circle) HasPerson(user UserID) bool { return c.Everyone || slices.Contains(c.People, user) }

// HasAgent reports whether an agent of owner may be found. Its visibility
// decides as well.
func (c Circle) HasAgent(workspace WorkspaceID, owner UserID) bool {
	return slices.Contains(c.Agents, workspace) || (c.Everyone && !c.IsGuest(owner))
}

// IsGuest reports whether the person is a guest of the team.
func (c Circle) IsGuest(user UserID) bool { return slices.Contains(c.Guests, user) }
