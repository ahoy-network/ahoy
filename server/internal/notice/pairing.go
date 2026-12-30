package notice

import (
	"strings"
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

// PairingState is how a connector is with the account it has to be linked to.
type PairingState string

// Pairing states.
const (
	PairingNeeded PairingState = "needed"
	PairingCode   PairingState = "code" // there is a code to scan
	PairingDone   PairingState = "done"
)

const (
	// WantedFor is how long a code is wanted after someone last asked for it.
	// The page asks all the time while it is open.
	WantedFor = 30 * time.Second
	// MaxCodeLen is what fits in a code that a phone reads well.
	MaxCodeLen = 1000
	// MaxCodeFor is the longest that a code may be shown.
	MaxCodeFor  = 10 * time.Minute
	maxNoteSize = 300
)

// Pair is what a connector says about its account.
type Pair struct {
	State   PairingState
	Code    string        // what the phone reads
	For     time.Duration // how long the code is good for
	How     string        // where to scan it
	Account string        // the one it is linked to, for people
	Problem string        // why it is not linked
}

// Validate checks the input.
func (p Pair) Validate() error {
	wrong := func(field, message string) error { return errx.Validation(message).WithDetail("field", field) }
	switch p.State {
	case PairingNeeded, PairingCode, PairingDone:
	default:
		return wrong("state", "state is needed, code or done")
	}
	if p.State == PairingCode {
		if p.Code == "" || len(p.Code) > MaxCodeLen {
			return wrong("code", "code is required, with at most 1000 characters")
		}
		if p.For < time.Second || p.For > MaxCodeFor {
			return wrong("seconds", "seconds goes from 1 to 600: how long the code is good for")
		}
	} else if p.Code != "" || p.For != 0 || p.How != "" {
		return wrong("code", "code, seconds and how go with the state code")
	}
	if p.State != PairingDone && p.Account != "" {
		return wrong("account", "account goes with the state done")
	}
	if p.State != PairingNeeded && p.Problem != "" {
		return wrong("problem", "problem goes with the state needed")
	}
	if len([]rune(p.Account)) > MaxNameLen {
		return wrong("account", "account has at most 80 characters")
	}
	for field, text := range map[string]string{"how": p.How, "problem": p.Problem} {
		if len([]rune(text)) > maxNoteSize {
			return wrong(field, field+" has at most 300 characters")
		}
	}
	return nil
}

// Pairing is what is known of the account of a connector. It has no state for
// one that never spoke of it, which has nothing to link.
type Pairing struct {
	State       PairingState
	Account     string
	How         string
	Problem     string
	Code        string
	CodeUntil   *time.Time
	WantedUntil *time.Time
	SaidAt      time.Time // when the connector last said or asked something about it
}

// Said is what was said at that time.
func (p Pair) Said(at time.Time) Pairing {
	out := Pairing{State: p.State, Account: word(p.Account), How: word(p.How), Problem: word(p.Problem), Code: strings.TrimSpace(p.Code), SaidAt: at}
	if p.State == PairingCode {
		until := at.Add(p.For)
		out.CodeUntil = &until
	}
	return out
}

// Now returns it without a code that is no longer good.
func (p Pairing) Now(at time.Time) Pairing {
	if p.State == PairingCode && (p.Code == "" || p.CodeUntil == nil || !at.Before(*p.CodeUntil)) {
		p.State, p.Code, p.How, p.CodeUntil = PairingNeeded, "", "", nil
	}
	return p
}

// Wanted reports whether someone waits for a code.
func (p Pairing) Wanted(at time.Time) bool {
	return p.State != "" && p.State != PairingDone && p.WantedUntil != nil && at.Before(*p.WantedUntil)
}

// PairingView is a pairing for who may scan the code.
type PairingView struct {
	Pairing
	// Connected says that the connector is there to give a code.
	Connected bool
}

// ErrNoPairing is the answer for a connector that has nothing to link.
func ErrNoPairing() error {
	return errx.Business("this connector has not said that it has to be linked")
}
