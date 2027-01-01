package handlers

import (
	"testing"

	"jiqiren/bot/database/model"
)

func TestCountsInSquad(t *testing.T) {
	squad := &model.Team{Id: 7, FractionId: 1}
	squadId, otherSquadId := uint(7), uint(8)

	cases := []struct {
		name string
		profile model.Profile
		override *uint
		want bool
	}{
		{"by profile", model.Profile{FractionId: 1, TeamId: &squadId}, nil, true},
		{"by override", model.Profile{FractionId: 1, TeamId: &otherSquadId}, &squadId, true},
		{"another squad", model.Profile{FractionId: 1, TeamId: &otherSquadId}, nil, false},
		{"no squad", model.Profile{FractionId: 1}, nil, false},
		// Another fraction's player is never this squad's — not by a tag
		// matching its id, not by an override left over from before a move.
		{"another fraction, same squad id", model.Profile{FractionId: 2, TeamId: &squadId}, nil, false},
		{"another fraction, old override", model.Profile{FractionId: 2, TeamId: &otherSquadId}, &squadId, false},
	}
	for _, c := range cases {
		if got := countsInSquad(c.profile, c.override, squad); (got != c.want) {
			t.Errorf("%s: countsInSquad = %v, want %v", c.name, got, c.want)
		}
	}
}
