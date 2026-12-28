package iam

import "strings"

// Brand is how the identity provider's sign-in pages look. Images are empty
// when Ahoy is not served over https, which those pages require.
type Brand struct {
	Name          string
	LogoURL       string
	BackgroundURL string // drawn over the background colour of either palette
	Light, Dark   Palette
}

// Palette holds the "#rrggbb" colours of one scheme.
type Palette struct{ Primary, Background, Card, Text string }

// NewBrand is Ahoy's look, with the images its web app serves at publicURL.
// The colours are those of web/src/index.css.
func NewBrand(publicURL string) Brand {
	b := Brand{
		Name:  "Ahoy",
		Light: Palette{Primary: "#2068cb", Background: "#f4f6f8", Card: "#ffffff", Text: "#1a1f29"},
		Dark:  Palette{Primary: "#5a98f3", Background: "#15171d", Card: "#24282f", Text: "#e8ebf1"},
	}
	if strings.HasPrefix(publicURL, "https://") {
		b.LogoURL, b.BackgroundURL = publicURL+"/favicon.svg", publicURL+"/sea.svg"
	}
	return b
}
