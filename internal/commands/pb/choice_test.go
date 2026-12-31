package pb

import (
	"testing"

	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

func TestChoiceLabels(t *testing.T) {
	g := tectonic.DetailedGuild{
		Bosses:    []tectonic.Boss{{Name: "tob_4", DisplayName: "4-man", Category: "Theatre of Blood", ValueType: "time"}},
		Records:   []tectonic.GuildRecord{{RecordID: 530, BossName: "tob_4", Value: 1430, Position: 1}},
		Teammates: []tectonic.RecordTeammate{{RecordID: 530, UserID: "623720005875400715"}, {RecordID: 530, UserID: "155810255303868416"}},
	}
	got := recordChoice(g, g.Records[0])
	if want := "Theatre of Blood | 4-man #1 - 14:18.00 | 0715, 8416"; got != want {
		t.Errorf("recordChoice = %q, want %q", got, want)
	}
	got = bossChoice(g, g.Records[0])
	if want := "Theatre of Blood | 4-man - 14:18.00 (1430 ticks)"; got != want {
		t.Errorf("bossChoice = %q, want %q", got, want)
	}
}
