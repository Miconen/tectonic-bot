package pb

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

func TestDeletedFromCollectsTeam(t *testing.T) {
	g := tectonic.DetailedGuild{
		Records: []tectonic.GuildRecord{{RecordID: 7, BossName: "tob_3", Value: 1430, Position: 1, Date: "2024-01-18T14:38:25.153"}},
		Teammates: []tectonic.RecordTeammate{
			{RecordID: 7, UserID: "3"}, {RecordID: 8, UserID: "9"}, {RecordID: 7, UserID: "1"}, {RecordID: 7, UserID: "2"},
		},
	}
	got := deletedFrom(g, g.Records[0])
	want := tectonic.DeletedRecord{RecordID: 7, BossName: "tob_3", Value: 1430, Date: "2024-01-18T14:38:25.153", UserIDs: []string{"1", "2", "3"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// The API's response to removing a user's records, as the changed API sends
// it, decodes with the team and date intact.
func TestDeletedRecordDecodesAPIResponse(t *testing.T) {
	body := `{"records":[{"record_id":171,"boss_name":"hmt_3","value":2227,"date":"2024-01-18T14:38:25.153Z","user_ids":["155810255303868416","483845262704377856","623720005875400715"]}]}`
	var out struct {
		Records []tectonic.DeletedRecord `json:"records"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	r := out.Records[0]
	if r.Date != "2024-01-18T14:38:25.153Z" || len(r.UserIDs) != 3 || r.UserIDs[2] != "623720005875400715" {
		t.Fatalf("decoded %+v", r)
	}
	// What gets attached carries what CreateRecord needs.
	b, _ := json.Marshal(r)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"boss_name", "value", "user_ids", "date", "record_id"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("attached JSON lacks %q: %s", k, b)
		}
	}
}
