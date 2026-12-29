package server

import (
	_ "embed"
	"strings"

	"github.com/gofiber/fiber/v3"
)

//go:embed install.sh
var installScript string

// install serves the script that installs the ahoy program and signs it in to
// this server: `curl -fsSL <public url>/install.sh | sh`.
func install(publicURL string) fiber.Handler {
	quoted := "'" + strings.ReplaceAll(publicURL, "'", `'\''`) + "'"
	script := strings.Replace(installScript, "@SERVER@", quoted, 1)
	return func(c fiber.Ctx) error {
		c.Set(fiber.HeaderContentType, "text/plain; charset=utf-8") // a browser shows it
		c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
		c.Set(fiber.HeaderCacheControl, "no-cache")
		return c.SendString(script)
	}
}
