package workspace_test

import (
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/workspace"
)

func TestCreateValidate(t *testing.T) {
	ok := workspace.Create{Handle: "my-agent", Name: "My agent"}
	tests := []struct {
		name   string
		mutate func(*workspace.Create)
		field  string // expected error field, "" = valid
	}{
		{"valid", func(*workspace.Create) {}, ""},
		{"single char handle", func(c *workspace.Create) { c.Handle = "a" }, ""},
		{"digits handle", func(c *workspace.Create) { c.Handle = "agent-007" }, ""},
		{"empty handle", func(c *workspace.Create) { c.Handle = "" }, "handle"},
		{"uppercase handle", func(c *workspace.Create) { c.Handle = "Agent" }, "handle"},
		{"leading hyphen", func(c *workspace.Create) { c.Handle = "-agent" }, "handle"},
		{"trailing hyphen", func(c *workspace.Create) { c.Handle = "agent-" }, "handle"},
		{"space in handle", func(c *workspace.Create) { c.Handle = "my agent" }, "handle"},
		{"too long handle", func(c *workspace.Create) { c.Handle = strings.Repeat("a", 41) }, "handle"},
		{"blank name", func(c *workspace.Create) { c.Name = "   " }, "name"},
		{"too long name", func(c *workspace.Create) { c.Name = strings.Repeat("n", 81) }, "name"},
		{"too long description", func(c *workspace.Create) { c.Description = strings.Repeat("d", 501) }, "description"},
		{"public visibility", func(c *workspace.Create) { c.Visibility = workspace.VisibilityPublic }, ""},
		{"unknown visibility", func(c *workspace.Create) { c.Visibility = "secret" }, "visibility"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := ok
			tc.mutate(&c)
			err := c.Validate()
			if tc.field == "" {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("want validation error")
			}
			if !strings.Contains(err.Error(), "VALIDATION") {
				t.Fatalf("want a validation error, got %v", err)
			}
		})
	}
}

func TestVisibilityValid(t *testing.T) {
	for _, v := range []workspace.Visibility{workspace.VisibilityPrivate, workspace.VisibilityContacts, workspace.VisibilityPublic} {
		if !v.Valid() {
			t.Errorf("%q should be valid", v)
		}
	}
	if workspace.Visibility("").Valid() || workspace.Visibility("x").Valid() {
		t.Error("empty and unknown must be invalid")
	}
}
