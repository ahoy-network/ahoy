package person

import "time"

// hereFor is how long someone is taken to be here after Ahoy was last heard to
// be in front of them. It is said again on every heartbeat of their stream, so
// it is longer than two of those.
const hereFor = 45 * time.Second

// Online reports whether they have Ahoy in front of them.
func (p Person) Online(now time.Time) bool {
	return !p.HidesPresence && !p.HereAt.IsZero() && now.Sub(p.HereAt) < hereFor
}

// PresenceFor is what viewer may know of p: whether they are here, and when
// they last were, zero when that is not known. Whoever hides theirs does not
// see that of others either.
func (p Person) PresenceFor(viewer Person, now time.Time) (online bool, seen time.Time) {
	if p.HidesPresence || viewer.HidesPresence {
		return false, time.Time{}
	}
	return p.Online(now), p.HereAt
}
