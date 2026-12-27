package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/prusa3d/prusa-connect/sdk/accessapi"
	"github.com/prusa3d/prusa-connect/sdk/routesapi"
)

// The device actions this module asks the host about. Both are listed under
// checks: in module.yaml; the module takes neither itself.
const (
	actionObserve = "observe"
	actionOperate = "operate"
)

// errNoPerson is a request the host did not authorize a person for.
var errNoPerson = errors.New("the request names no person")

// Access asks the host whether a person may take an action on a printer.
type Access interface {
	Check(ctx context.Context, params accessapi.CheckParams) (accessapi.Decision, error)
}

// may answers whether the person the host authorized for r may take action on
// device. A request without a person is refused before the host is asked: an
// empty subject would ask about the module itself.
func may(access Access, r *http.Request, action, device string) (bool, error) {
	person := routesapi.PrincipalOf(r)
	if person == "" {
		return false, errNoPerson
	}

	decision, err := access.Check(r.Context(), accessapi.CheckParams{
		Subject: person, Action: action, ObjectType: "device", ObjectID: device,
	})
	if err != nil {
		return false, fmt.Errorf("ask whether %s may %s %s: %w", person, action, device, err)
	}

	return decision.Allowed, nil
}

// visibleChannels is the channels of the printers the person behind r may
// observe. A device id the host cannot read as one, kept from a release that
// stored any id, is left out like a printer the person cannot see.
func visibleChannels(access Access, r *http.Request, channels map[string]string) (map[string]string, error) {
	out := map[string]string{}

	for device, channel := range channels {
		allowed, err := may(access, r, actionObserve, device)

		switch {
		case errors.Is(err, errNoPerson):
			return out, nil
		case errors.Is(err, accessapi.ErrInvalidQuestion):
			continue
		case err != nil:
			return nil, err
		case allowed:
			out[device] = channel
		}
	}

	return out, nil
}
