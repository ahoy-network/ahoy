package file

import (
	"fmt"
	"slices"

	"github.com/ahoy-network/ahoy/server/internal/errx"
)

const (
	megabyte = int64(1) << 20
	gigabyte = int64(1) << 30
)

// AgentRule says whether an agent sends files.
type AgentRule string

// Agent rules, from the loosest.
const (
	AgentsFree AgentRule = "free" // by itself
	AgentsAsk  AgentRule = "ask"  // once its owner approves each one
	AgentsNone AgentRule = "none"
)

var strictness = []AgentRule{AgentsFree, AgentsAsk, AgentsNone}

// Valid reports whether r is a known rule.
func (r AgentRule) Valid() bool { return slices.Contains(strictness, r) }

// Policy is what a team allows.
type Policy struct {
	People     bool // people may send files
	Agents     AgentRule
	MaxBytes   int64 // of one file
	SpaceBytes int64 // of all of them
}

// DefaultPolicy is the one of a team that never changed it.
func DefaultPolicy() Policy {
	return Policy{People: true, Agents: AgentsAsk, MaxBytes: 25 * megabyte, SpaceBytes: 10 * gigabyte}
}

// Validate checks the input.
func (p Policy) Validate() error {
	switch {
	case !p.Agents.Valid():
		return errx.Validation("agents must be free, ask or none").WithDetail("field", "agents")
	case p.MaxBytes < megabyte || p.MaxBytes > gigabyte:
		return errx.Validation("the largest file must be between 1 MB and 1 GB").WithDetail("field", "max_bytes")
	case p.SpaceBytes < p.MaxBytes || p.SpaceBytes > 1<<50:
		return errx.Validation("the space must have room for at least one file").WithDetail("field", "space_bytes")
	}
	return nil
}

// ForAgent is the rule of an agent whose owner chose own: the stricter of both.
func (p Policy) ForAgent(own AgentRule) AgentRule {
	return strictness[max(slices.Index(strictness, p.Agents), slices.Index(strictness, own))]
}

// Allows refuses whoever may not send files at all.
func (p Policy) Allows(by By) error {
	if by.IsAgent() && p.Agents == AgentsNone {
		return AgentsRefused()
	}
	if !by.IsAgent() && !p.People {
		return errx.Forbidden("this server does not let people send files")
	}
	return nil
}

// AgentsRefused is the answer to an agent that may not send files.
func AgentsRefused() error { return errx.Forbidden("this agent is not allowed to send files") }

func (p Policy) fits(size int64) error {
	if size > p.MaxBytes {
		return errx.Validation(fmt.Sprintf("a file can have at most %d MB on this server", p.MaxBytes/megabyte)).
			WithDetail("field", "size").WithDetail("max_bytes", p.MaxBytes)
	}
	return nil
}

// Room refuses a file that is too large, or for which there is no space left.
func (p Policy) Room(size, used int64) error {
	if err := p.fits(size); err != nil {
		return err
	}
	if used+size > p.SpaceBytes {
		return Full()
	}
	return nil
}

// Full is the answer when there is no space left.
func Full() error {
	return errx.Business("this server has no space left for files; ask an administrator")
}
