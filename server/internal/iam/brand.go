package iam

import "strings"

// Brand is how the identity provider's sign-in pages look. The logo is empty
// when Ahoy is not served over https, which those pages require.
type Brand struct {
	Name        string
	LogoURL     string
	Light, Dark Palette
}

// Palette holds the "#rrggbb" colours of one scheme.
type Palette struct{ Primary, Background, Card, Text string }

// NewBrand is Ahoy's look, with the logo its web app serves at publicURL.
// The colours are those of web/src/index.css.
func NewBrand(publicURL string) Brand {
	b := Brand{
		Name:  "Ahoy",
		Light: Palette{Primary: "#1d1f23", Background: "#f6f6f8", Card: "#ffffff", Text: "#191b1e"},
		Dark:  Palette{Primary: "#e7e8ea", Background: "#0e0f11", Card: "#1d1e21", Text: "#e7e8ea"},
	}
	if strings.HasPrefix(publicURL, "https://") {
		b.LogoURL = publicURL + "/favicon.svg"
	}
	return b
}
