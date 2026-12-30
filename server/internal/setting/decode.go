package setting

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"go.yaml.in/yaml/v3"
)

// UnmarshalYAML takes any scalar as it was written.
func (s *Scalar) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: a default is a single value", n.Line)
	}
	if n.Tag != "!!null" {
		*s = Scalar(n.Value)
	}
	return nil
}

// UnmarshalJSON takes any scalar as it was written.
func (s *Scalar) UnmarshalJSON(raw []byte) error {
	switch raw = bytes.TrimSpace(raw); {
	case bytes.Equal(raw, []byte("null")):
		return nil
	case bytes.HasPrefix(raw, []byte(`"`)):
		return json.Unmarshal(raw, (*string)(s))
	case bytes.HasPrefix(raw, []byte("{")), bytes.HasPrefix(raw, []byte("[")):
		return errx.Validation("a default is a single value")
	}
	*s = Scalar(raw)
	return nil
}

// UnmarshalYAML takes a value alone, which is its own name, or both.
func (o *Option) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		o.Value, o.Name = n.Value, n.Value
		return nil
	}
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: an option is a value, or a value and its name", n.Line)
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		switch key, value := n.Content[i], n.Content[i+1]; {
		case value.Kind != yaml.ScalarNode:
			return fmt.Errorf("line %d: %s of an option is a single value", value.Line, key.Value)
		case key.Value == "value":
			o.Value = value.Value
		case key.Value == "name":
			o.Name = value.Value
		default:
			return fmt.Errorf("line %d: field %s not found in an option", key.Line, key.Value)
		}
	}
	if o.Name == "" {
		o.Name = o.Value
	}
	return nil
}

// UnmarshalJSON takes a value alone, which is its own name, or both.
func (o *Option) UnmarshalJSON(raw []byte) error {
	if raw = bytes.TrimSpace(raw); !bytes.HasPrefix(raw, []byte("{")) {
		var value Scalar
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		o.Value, o.Name = string(value), string(value)
		return nil
	}
	type plain Option
	in := json.NewDecoder(bytes.NewReader(raw))
	in.DisallowUnknownFields()
	if err := in.Decode((*plain)(o)); err != nil {
		return err
	}
	if o.Name == "" {
		o.Name = o.Value
	}
	return nil
}
