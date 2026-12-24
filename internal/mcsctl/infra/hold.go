package infra

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/andycondon/mc-managed/internal/mcsctl/hold"
	"github.com/andycondon/mc-managed/internal/wire"
)

// Hold commits and pushes the game's compose file with the game held, and each
// setting in ask set on the job's service, in one commit that holds nothing else.
// An error is as change's.
func (r Repo) Hold(ctx context.Context, message string, job wire.RunKind, ask map[string]string) error {
	return r.change(ctx, message, func(compose []byte) ([]byte, error) { return holding(compose, string(job), ask) })
}

// holding returns the compose file with the game at 0 replicas, and each setting in
// ask set on that service. Each other setting in asks is cleared, so that a hold
// asks one thing of one job. Everything else in the file stays as it is, as in
// lifted. The settings in ask have to be there, so that lifted can clear them.
func holding(compose []byte, service string, ask map[string]string) ([]byte, error) {
	replicas, err := find(compose, "services", game, "deploy", "replicas")
	if err != nil {
		return nil, err
	}
	if replicas == nil {
		return nil, errors.New("mcsctl can't hold the game: write `replicas: 1` in the game's own deploy section, in its compose file in the infra repo")
	}
	if replicas.Value != "0" {
		if compose, err = put(compose, replicas, "0"); err != nil {
			return nil, err
		}
	}
	// Another job's are left over when the owner let go of its hold by hand.
	if compose, err = cleared(compose, ask); err != nil {
		return nil, err
	}
	for _, setting := range slices.Sorted(maps.Keys(ask)) {
		value, err := find(compose, "services", service, "environment", setting)
		if err != nil {
			return nil, err
		}
		if value == nil {
			return nil, fmt.Errorf("the %s service in the game's compose file in the infra repo has no %s of its own: write `%s: \"\"` in its environment section", service, setting, setting)
		}
		if compose, err = put(compose, value, `"`+ask[setting]+`"`); err != nil {
			return nil, err
		}
	}
	return compose, nil
}

// Unfinished returns the release or undo that has the game held, as last committed
// in the clone. If the file asks for both, as after an edit by hand, it is the undo,
// since that may have changed the world.
func (r Repo) Unfinished(ctx context.Context) (hold.Unfinished, error) {
	asked, err := r.asked(ctx)
	switch {
	case err != nil:
		return hold.Unfinished{}, err
	case asked[undoID] != "":
		return hold.Unfinished{Command: hold.Command{Job: wire.RunUndo, To: asked[undoTo]}, UndoID: asked[undoID]}, nil
	case asked[nextVersion] != "":
		return hold.Unfinished{Command: hold.Command{Job: wire.RunProtect, To: asked[nextVersion], AcceptCutStop: asked[acceptCut] != ""}}, nil
	}
	return hold.Unfinished{}, nil
}

// asked returns each of asks that is set in the compose file, as last committed in
// the clone. It is empty when the game isn't held: what is there then is only left
// over, as when the owner lifted the hold by hand.
func (r Repo) asked(ctx context.Context) (map[string]string, error) {
	compose, err := r.committed(ctx)
	if err != nil {
		return nil, err
	}
	if is, err := held(compose); err != nil || !is {
		return nil, err
	}
	asked := map[string]string{}
	for _, ask := range asks {
		value, err := find(compose, "services", ask.service, "environment", ask.setting)
		if err != nil {
			return nil, err
		}
		if value != nil {
			asked[ask.setting] = value.Value
		}
	}
	return asked, nil
}
