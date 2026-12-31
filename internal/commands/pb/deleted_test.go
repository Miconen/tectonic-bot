package pb

import (
	"reflect"
	"testing"

	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

func TestRestorableOfCollectsTeam(t *testing.T) {
	g := tectonic.DetailedGuild{
		Records: []tectonic.GuildRecord{{RecordID: 7, BossName: "tob_3", Value: 1430, Position: 1, Date: "2024-01-18T14:38:25.153"}},
		Teammates: []tectonic.RecordTeammate{
			{RecordID: 7, UserID: "3"}, {RecordID: 8, UserID: "9"}, {RecordID: 7, UserID: "1"}, {RecordID: 7, UserID: "2"},
		},
	}
	got := restorableOf(g, g.Records[0])
	want := restorable{RecordID: 7, BossName: "tob_3", Value: 1430, Date: "2024-01-18T14:38:25.153", UserIDs: []string{"1", "2", "3"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
