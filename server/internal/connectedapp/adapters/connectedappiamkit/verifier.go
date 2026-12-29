// Package connectedappiamkit checks the tokens iamkit issues to apps, and tells
// apps where to ask for one.
package connectedappiamkit

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Abraxas-365/iamkit/sdk/authclient"
	"github.com/Abraxas-365/iamkit/sdk/resourceserver"
	"github.com/ahoy-network/ahoy/server/internal/connectedapp"
	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
)

// Options say which tokens count.
type Options struct {
	URL         string // where this server reaches iamkit
	Issuer      string
	Environment string
	Address     string // what people give to the app
	Permission  string // the one each token must carry
	HTTP        *http.Client
}

// Verifier implements connectedapp.Verifier.
type Verifier struct {
	server     *resourceserver.Server
	permission string
}

var _ connectedapp.Verifier = (*Verifier)(nil)

// New builds the verifier.
func New(o Options) (*Verifier, error) {
	server, err := resourceserver.New(resourceserver.Config{
		Issuer: o.Issuer, Resource: o.Address, EnvironmentID: o.Environment, ScopesSupported: []string{o.Permission}, ResourceName: "Ahoy",
		Keys: authclient.NewKeySet(strings.TrimRight(o.URL, "/")+"/.well-known/jwks.json", o.HTTP),
	})
	if err != nil {
		return nil, errx.Wrap(err, "apps cannot be let in", errx.TypeValidation)
	}
	return &Verifier{server: server, permission: o.Permission}, nil
}

// Metadata serves the document an app reads to know where to sign in.
func (v *Verifier) Metadata() http.Handler { return v.server.MetadataHandler() }

// MetadataURL is where it is, as the answer to a request without a token says.
func (v *Verifier) MetadataURL() string { return v.server.MetadataURL() }

// Verify implements connectedapp.Verifier.
func (v *Verifier) Verify(ctx context.Context, token string) (connectedapp.Grant, error) {
	c, err := v.server.Verify(ctx, token)
	if errors.Is(err, resourceserver.ErrInvalidToken) || errors.Is(err, resourceserver.ErrNoToken) {
		return connectedapp.Grant{}, connectedapp.ErrNotConnected()
	}
	if err != nil {
		return connectedapp.Grant{}, errx.Wrap(err, "the token of an app could not be checked", errx.TypeExternal)
	}
	if !c.HasScope(v.permission) {
		return connectedapp.Grant{}, connectedapp.ErrNotConnected()
	}
	user, err := identity.ParseUserID(c.Subject)
	if err != nil {
		return connectedapp.Grant{}, connectedapp.ErrNotConnected()
	}
	organization, err := identity.ParseOrganizationID(c.OrganizationID)
	if err != nil {
		return connectedapp.Grant{}, connectedapp.ErrNotConnected()
	}
	return connectedapp.Grant{User: user, Organization: organization, Client: c.ClientID, SignedInAt: c.AuthTime}, nil
}
