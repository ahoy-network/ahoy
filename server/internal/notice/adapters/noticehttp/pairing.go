package noticehttp

import (
	"time"

	"github.com/ahoy-network/ahoy/server/internal/errx"
	"github.com/ahoy-network/ahoy/server/internal/identity"
	"github.com/ahoy-network/ahoy/server/internal/notice"
	"github.com/gofiber/fiber/v3"
)

// Pair is the body of PUT /connect/v1/pairing.
type Pair struct {
	State   string `json:"state"`   // needed, code or done
	Code    string `json:"code"`    // what the phone reads
	Seconds int    `json:"seconds"` // that the code is good for
	How     string `json:"how"`     // where to scan it
	Account string `json:"account"` // the one it is linked to
	Problem string `json:"problem"` // why it is not linked
}

// Wanted is the answer to both of /connect/v1/pairing.
type Wanted struct {
	Wanted bool `json:"wanted"` // someone waits for a code
}

// Pairing is how a connector is with its account, in the list.
type Pairing struct {
	State   string `json:"state"` // needed, code or done
	Account string `json:"account,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// PairingNow is the answer of POST /rooms/:id/notices/:source/pairing.
type PairingNow struct {
	Pairing
	Code      string `json:"code,omitempty"`
	How       string `json:"how,omitempty"`
	Connected bool   `json:"connected"` // the connector is there to give one
}

func pairingOf(p notice.Pairing) *Pairing {
	if p.State == "" {
		return nil
	}
	return &Pairing{State: string(p.State), Account: p.Account, Problem: p.Problem}
}

func (h *Handler) pair(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	var body Pair
	if err := strict(c, &body); err != nil {
		return err
	}
	if body.Seconds < 0 || body.Seconds > int(notice.MaxCodeFor.Seconds()) {
		return errx.Validation("seconds goes from 1 to 600: how long the code is good for").WithDetail("field", "seconds")
	}
	wanted, err := h.connector.Pair(c.Context(), app, notice.Pair{
		State: notice.PairingState(body.State), Code: body.Code, For: time.Duration(body.Seconds) * time.Second, How: body.How, Account: body.Account, Problem: body.Problem,
	})
	if err != nil {
		return err
	}
	return c.JSON(Wanted{Wanted: wanted})
}

func (h *Handler) pairingWanted(c fiber.Ctx) error {
	app, err := h.app(c)
	if err != nil {
		return err
	}
	wanted, err := h.connector.PairingWanted(c.Context(), app, h.waitFor)
	if err != nil {
		return err
	}
	return c.JSON(Wanted{Wanted: wanted})
}

func (h *Handler) wantPairing(c fiber.Ctx) error {
	p, in, err := target(c)
	if err != nil {
		return err
	}
	id, err := identity.ParseNoticeSourceID(c.Params("source"))
	if err != nil {
		return errx.NotFound("notices not found")
	}
	got, err := h.commands.WantPairing(c.Context(), p.Tenant, p.User, in, id)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(PairingNow{Pairing: *pairingOf(got.Pairing), Code: got.Code, How: got.How, Connected: got.Connected})
}
