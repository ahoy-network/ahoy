package iamkitprov

import (
	"context"
	"maps"

	"github.com/Abraxas-365/iamkit/sdk/iamclient"
)

// wordings are what iamkit's pages say instead of "organization", which people
// know as a server.
var wordings = map[string]map[string]string{
	"en": {
		"hosted.title.organization":        "Choose a server",
		"hosted.subtitle.organization":     "You are in several. In Ahoy all of them will be open to you; an app only enters the one you choose.",
		"hosted.error.choose_organization": "Choose a server.",
		"hosted.error.organization_chosen": "You already chose a server. Sign in again to choose another.",
	},
	"es": {
		"hosted.title.organization":        "Elige un server",
		"hosted.subtitle.organization":     "Estás en varios. En Ahoy podrás entrar a todos; una app solo entra en el que elijas.",
		"hosted.error.choose_organization": "Elige un server.",
		"hosted.error.organization_chosen": "Ya elegiste un server. Vuelve a iniciar sesión para elegir otro.",
	},
}

// texts sets those wordings and leaves any other the operator wrote.
func texts(ctx context.Context, env iamclient.Environment) error {
	for locale, ours := range wordings {
		have, err := env.SignInTexts(ctx, iamclient.TextScope{}, locale)
		if err != nil {
			return step(err, "read sign-in texts")
		}
		want := maps.Clone(have.Texts)
		if want == nil {
			want = map[string]string{}
		}
		maps.Copy(want, ours)
		if maps.Equal(have.Texts, want) {
			continue
		}
		if _, err := env.SetSignInTexts(ctx, iamclient.TextScope{}, locale, want); err != nil {
			return step(err, "set sign-in texts")
		}
	}
	return nil
}
