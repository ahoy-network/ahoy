package iamkitprov

import (
	"context"
	"reflect"

	"github.com/Abraxas-365/iamkit/sdk/iamclient"
	"github.com/ahoy-network/ahoy/server/internal/iam"
)

// noDelivery is the source of an environment that sends no email.
const noDelivery = "none"

// How long someone stays signed in, in seconds: without opening Ahoy, and in
// all. iamkit allows no longer. AHOY_SESSION_TTL can only make it shorter.
const (
	sessionIdle = 30 * 24 * 60 * 60
	sessionMax  = 90 * 24 * 60 * 60
)

// signIn leaves email and password as the only way in, and keeps people signed
// in for sessionIdle and sessionMax. A forgotten password is
// reset with an emailed code, so it is offered only when iamkit sends email.
// The other rules, like second factors, stay as the operator set them.
func signIn(ctx context.Context, env iamclient.Environment) error {
	have, err := env.SignInPolicy(ctx)
	if err != nil {
		return step(err, "read sign-in policy")
	}
	delivery, err := env.DeliveryStatus(ctx)
	if err != nil {
		return step(err, "read email delivery")
	}
	passkey, idle, longest := false, int64(sessionIdle), int64(sessionMax)
	want := have
	want.AllowPassword, want.AllowPasswordReset = true, delivery.Source != noDelivery
	want.AllowEmailCode, want.AllowSocial, want.AllowPasskey = false, false, &passkey
	want.SessionIdleTTLSeconds, want.SessionMaxTTLSeconds = &idle, &longest
	if reflect.DeepEqual(have, want) {
		return nil
	}
	_, err = env.SetSignInPolicy(ctx, want)
	return step(err, "set sign-in policy")
}

// brand gives the hosted pages the look of b. What b does not say, like the
// language, the footer or the legal links, stays as the operator set it.
func brand(ctx context.Context, env iamclient.Environment, b iam.Brand) error {
	have, err := env.LoginSettings(ctx)
	if err != nil {
		return step(err, "read login settings")
	}
	radius := 8
	want := have
	want.DisplayName, want.LogoURL, want.AccentColor = b.Name, b.LogoURL, b.Light.Primary
	want.Theme.Mode, want.Theme.Spacing, want.Theme.Radius = "adaptive", "roomy", &radius
	want.Theme.Light, want.Theme.Dark = palette(b.Light), palette(b.Dark)
	want.Theme.LogoDarkURL, want.Theme.FaviconURL = "", b.LogoURL
	want.Theme.BackgroundImageURL, want.Theme.BackgroundOverlay = "", 0
	want.Theme.Font = iamclient.LoginFont{Family: "inter"}
	if reflect.DeepEqual(have, want) {
		return nil
	}
	_, err = env.SetLoginSettings(ctx, want)
	return step(err, "set login settings")
}

func palette(p iam.Palette) iamclient.LoginPalette {
	return iamclient.LoginPalette{Primary: p.Primary, Background: p.Background, Card: p.Card, Text: p.Text}
}
