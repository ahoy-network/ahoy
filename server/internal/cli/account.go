package cli

import (
	"context"
	"errors"
	"flag"
	"net/http"
	"net/url"
	"time"
)

const (
	// maxNameLen is the longest machine name the server takes.
	maxNameLen = 80
	// pollEvery is how often to ask when the server does not say.
	pollEvery = 5 * time.Second
	// slowDown is what each slow_down adds to the wait (RFC 8628).
	slowDown = 5 * time.Second
	// maxFailures is how many attempts in a row may fail to reach a result.
	maxFailures = 5
)

var errSignedOut = errors.New("this machine is not signed in; run `ahoy login`")

// login signs the person in from a page they open in any browser, and keeps
// the credential the server gives this machine.
func (c *CLI) login(ctx context.Context, args []string) error {
	var server, name string
	err := c.parse("login", args, func(fs *flag.FlagSet) {
		fs.StringVar(&server, "server", "", "")
		fs.StringVar(&name, "name", c.machineName(), "")
	})
	if err != nil {
		return err
	}
	before, err := c.load()
	if err != nil && !errors.Is(err, errSignedOut) {
		return err
	}
	if server == "" {
		server = before.Server
	}
	if server == "" {
		return errors.New("say which Ahoy to sign in to: ahoy login --server https://ahoy.example.com")
	}
	if server, err = serverURL(server); err != nil {
		return err
	}
	return c.signIn(ctx, server, name, before)
}

// signIn takes the place of the sign-in of before, if there was one.
func (c *CLI) signIn(ctx context.Context, server, name string, before credential) error {
	api := c.api(server, "")
	var d device
	if err := api.call(ctx, http.MethodPost, "/auth/device", nil, &d); err != nil {
		return err
	}
	page := d.VerificationURIComplete
	if page == "" {
		page = d.VerificationURI
	}
	c.say("To sign in, open this page:\n\n  %s\n\nand check that it shows the code %s\n\n", page, d.UserCode)
	if u, err := url.Parse(page); err == nil && (u.Scheme == "https" || u.Scheme == "http") {
		_ = c.Open(page) // the address is on screen already
	}
	c.say("Waiting for you…\n")

	got, err := c.await(ctx, api, d, name)
	if err != nil {
		return err
	}
	if err := c.save(credential{Server: server, Secret: got.Secret}); err != nil {
		// Nobody will ever hold this secret, so it must not stay valid.
		_ = c.api(server, got.Secret).call(ctx, http.MethodPost, "/auth/device/logout", nil, nil)
		return err
	}
	if before.Secret != "" {
		if err := c.api(before.Server, before.Secret).call(ctx, http.MethodPost, "/auth/device/logout", nil, nil); err != nil && !isStatus(err, http.StatusUnauthorized) {
			c.warn("ahoy: the earlier sign-in of this machine at %s is still valid (%s); revoke it from the web\n", before.Server, err)
		}
	}
	c.say("Signed in as %s on %s, as the machine %q.\n", got.User.label(), server, got.Machine.Name)
	return nil
}

// await asks for the credential until the person decides or the code expires.
func (c *CLI) await(ctx context.Context, api *api, d device, name string) (issued, error) {
	every := time.Duration(d.Interval) * time.Second
	if every <= 0 {
		every = pollEvery
	}
	var waited time.Duration
	failures := 0
	for {
		if waited += every; d.ExpiresIn > 0 && waited > time.Duration(d.ExpiresIn)*time.Second {
			return issued{}, errors.New("the sign-in expired; run `ahoy login` again")
		}
		if err := c.Wait(ctx, every); err != nil {
			return issued{}, err
		}
		var got issued
		err := api.call(ctx, http.MethodPost, "/auth/device/token", tokenRequest{DeviceCode: d.DeviceCode, Name: name}, &got)
		if err == nil {
			return got, nil
		}
		var refused *apiError
		switch {
		case !errors.As(err, &refused), refused.Status >= http.StatusInternalServerError:
			if failures++; failures >= maxFailures {
				return issued{}, err
			}
		case refused.Code == "authorization_pending":
			failures = 0
		case refused.Code == "slow_down":
			failures = 0
			every += slowDown
		default:
			return issued{}, err
		}
	}
}

// logout ends the sign-in at the server first: a credential that is only
// deleted here would still work for whoever copied it.
func (c *CLI) logout(ctx context.Context, args []string) error {
	if err := c.parse("logout", args, noFlags); err != nil {
		return err
	}
	have, err := c.load()
	if err != nil {
		return err
	}
	err = c.api(have.Server, have.Secret).call(ctx, http.MethodPost, "/auth/device/logout", nil, nil)
	if err != nil && !isStatus(err, http.StatusUnauthorized) {
		return err
	}
	if err := c.forget(); err != nil {
		return err
	}
	c.say("Signed out of %s.\n", have.Server)
	return nil
}

func (c *CLI) whoami(ctx context.Context, args []string) error {
	if err := c.parse("whoami", args, noFlags); err != nil {
		return err
	}
	have, err := c.load()
	if err != nil {
		return err
	}
	var got whoami
	if err := c.api(have.Server, have.Secret).call(ctx, http.MethodGet, "/auth/device", nil, &got); err != nil {
		if isStatus(err, http.StatusUnauthorized) {
			return errSignedOut
		}
		return err
	}
	if who := got.User.label(); who != "" {
		c.say("%s on %s, as the machine %q.\n", who, have.Server, got.Machine)
	} else {
		c.say("Signed in on %s, as the machine %q.\n", have.Server, got.Machine)
	}
	if got.Limited {
		in := "a server you are not in"
		if len(got.Servers) == 1 {
			in = got.Servers[0].Name
		}
		c.say("You limited it to %s. To change it, open Settings → Connections in the web.\n", in)
	}
	if len(got.Servers) > 1 {
		c.say("It serves every server you are in:\n")
		for _, s := range got.Servers {
			c.say("  %s (%s), as %s\n", s.Slug, s.Name, s.Handle)
		}
	}
	return nil
}
