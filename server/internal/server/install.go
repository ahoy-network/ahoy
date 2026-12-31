package server

import (
	_ "embed"
	"strings"

	"github.com/gofiber/fiber/v3"
)

//go:embed install.sh
var installScript string

//go:embed install.ps1
var installScriptOnWindows string

//go:embed connect.md
var connectGuide string

// install serves the script that installs the ahoy program and signs it in to
// this server: `curl -fsSL <public url>/install.sh | sh`.
func install(publicURL string) fiber.Handler {
	quoted := "'" + strings.ReplaceAll(publicURL, "'", `'\''`) + "'"
	return plainText(strings.Replace(installScript, "@SERVER@", quoted, 1))
}

// installOnWindows serves the same for PowerShell: `irm <public url>/install.ps1 | iex`.
func installOnWindows(publicURL string) fiber.Handler {
	// PowerShell also ends a text at the curly quotes.
	quoted := "'" + strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’", "‚", "‚‚", "‛", "‛‛").Replace(publicURL) + "'"
	return plainText(strings.Replace(installScriptOnWindows, "@SERVER@", quoted, 1))
}

// connect serves what an agent reads to connect itself, when its owner tells
// it "Read <public url>/connect.md and connect me to Ahoy".
func connect(publicURL string) fiber.Handler {
	return plainText(strings.ReplaceAll(connectGuide, "@SERVER@", publicURL))
}

func plainText(text string) fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, "text/plain; charset=utf-8") // a browser shows it
		c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
		c.Set(fiber.HeaderCacheControl, "no-cache")
		return c.SendString(text)
	}
}
