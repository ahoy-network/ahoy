package botpack

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"

	"go.yaml.in/yaml/v3"
)

// Limits of a turn of the person in charge, in minutes.
const (
	MinTurnMinutes   = 1
	MaxTurnMinutes   = 60
	usualTurnMinutes = 10
)

// Beside is how a page of a bot is used beside the conversation. Without a mode,
// it opens in another tab.
type Beside struct {
	Mode  BesideMode
	Turns Turns // zero unless it is by turns
}

// BesideMode is who may use a page that is beside the conversation.
type BesideMode string

// Modes.
const (
	BesideShared BesideMode = "shared" // the person and the bot, at once
	BesideTurns  BesideMode = "turns"  // one of them: the bot stops while the person has it
)

// Turns is how the person in charge and the bot share what only one can use.
type Turns struct {
	Minutes   int  `json:"minutes"` // how long one of the person lasts, unless they take more
	BotCanAsk bool `json:"bot_can_ask"`
}

var usualTurns = Turns{Minutes: usualTurnMinutes, BotCanAsk: true}

var minutesPattern = regexp.MustCompile(`^([1-9][0-9]{0,3})m$`)

// UnmarshalYAML takes a mode alone, or turns with what changes in them.
func (b *Beside) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		if n.Tag != "!!null" {
			b.set(BesideMode(n.Value))
		}
		return nil
	}
	if n.Kind != yaml.MappingNode || len(n.Content) != 2 || n.Content[0].Value != string(BesideTurns) {
		return fmt.Errorf("line %d: beside is shared, turns, or turns with its fields", n.Line)
	}
	b.set(BesideTurns)
	in := n.Content[1]
	if in.Kind == yaml.ScalarNode && in.Tag == "!!null" {
		return nil
	}
	if in.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: turns has time_limit and bot_can_ask", in.Line)
	}
	seen := map[string]bool{}
	for i := 0; i+1 < len(in.Content); i += 2 {
		key, value := in.Content[i], in.Content[i+1]
		if seen[key.Value] {
			return fmt.Errorf("line %d: %s is twice in turns", key.Line, key.Value)
		}
		seen[key.Value] = true
		switch key.Value {
		case "time_limit":
			parts := minutesPattern.FindStringSubmatch(value.Value)
			if value.Kind != yaml.ScalarNode || parts == nil {
				return fmt.Errorf("line %d: time_limit must be such as 10m", value.Line)
			}
			b.Turns.Minutes, _ = strconv.Atoi(parts[1])
		case "bot_can_ask":
			if value.Kind != yaml.ScalarNode || value.Tag != "!!bool" || value.Decode(&b.Turns.BotCanAsk) != nil {
				return fmt.Errorf("line %d: bot_can_ask must be true or false", value.Line)
			}
		default:
			return fmt.Errorf("line %d: field %s not found in turns", key.Line, key.Value)
		}
	}
	return nil
}

func (b *Beside) set(mode BesideMode) {
	*b = Beside{Mode: mode}
	if mode == BesideTurns {
		b.Turns = usualTurns
	}
}

// MarshalJSON writes it as it is stored: the mode alone, or turns with its
// fields.
func (b Beside) MarshalJSON() ([]byte, error) {
	if b.Mode == BesideTurns {
		return json.Marshal(map[BesideMode]Turns{BesideTurns: b.Turns})
	}
	return json.Marshal(b.Mode)
}

// UnmarshalJSON reads what MarshalJSON writes.
func (b *Beside) UnmarshalJSON(raw []byte) error {
	if raw = bytes.TrimSpace(raw); !bytes.HasPrefix(raw, []byte("{")) {
		var mode BesideMode
		if err := json.Unmarshal(raw, &mode); err != nil {
			return err
		}
		b.set(mode)
		return nil
	}
	in := struct {
		Turns Turns `json:"turns"`
	}{usualTurns}
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	*b = Beside{Mode: BesideTurns, Turns: in.Turns}
	return nil
}

// check says what is wrong with how a page is used. The rest of it is read.
func (b Beside) check(where string) error {
	switch {
	case b.Mode != BesideShared && b.Mode != BesideTurns:
		return invalid("%s: beside must be shared or turns; without it, the page opens in another tab", where)
	case b.Mode == BesideTurns && (b.Turns.Minutes < MinTurnMinutes || b.Turns.Minutes > MaxTurnMinutes):
		return invalid("%s: time_limit goes from %dm to %dm", where, MinTurnMinutes, MaxTurnMinutes)
	}
	return nil
}

// Turns returns how the turns of the bot are, and false when it has no page that
// is used so. All of its pages say the same: who has the turn has all of them.
func (m Manifest) Turns() (Turns, bool) {
	for _, p := range m.Pages {
		if p.Beside.Mode == BesideTurns {
			return p.Beside.Turns, true
		}
	}
	return Turns{}, false
}
