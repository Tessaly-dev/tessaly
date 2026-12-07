// SPDX-License-Identifier: Apache-2.0

package store

import "context"

const (
	// linearOn is "on" when the Linear extension is turned on. No row
	// means off.
	linearOn = "linear_enabled"
	// linearTeam is the Linear team key issues come from, or no row for
	// every team.
	linearTeam = "linear_team"
)

// LinearSettings are the Linear extension's settings. The API key is kept
// apart from them.
type LinearSettings struct {
	Enabled bool   `json:"enabled"`
	Team    string `json:"team"`
}

// Linear returns the Linear extension's settings.
func (s *Store) Linear(ctx context.Context) (LinearSettings, error) {
	on, err := s.setting(ctx, linearOn)
	if err != nil {
		return LinearSettings{}, err
	}
	team, err := s.setting(ctx, linearTeam)
	return LinearSettings{Enabled: on == "on", Team: team}, err
}

// SetLinear saves the Linear extension's settings.
func (s *Store) SetLinear(ctx context.Context, v LinearSettings) error {
	on := ""
	if v.Enabled {
		on = "on"
	}
	if err := s.setSetting(ctx, linearOn, on); err != nil {
		return err
	}
	return s.setSetting(ctx, linearTeam, v.Team)
}
