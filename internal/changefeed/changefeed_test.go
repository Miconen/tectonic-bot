package changefeed

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/Miconen/tectonic-bot/internal/catalog"
	"github.com/Miconen/tectonic-bot/internal/ranks"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

const (
	guild   = "100000000000000001"
	alice   = "200000000000000002" // 60 points: should get red_topaz
	bob     = "300000000000000003" // 10 points, already has jade: untouched
	gone    = "400000000000000004" // not a member any more
	jade    = "500000000000000005"
	redRole = "600000000000000006"
)

// fakeRest is the part of Discord's REST API the feed uses; anything else
// panics through the nil embedded interface.
type fakeRest struct {
	rest.Rest
	mu      sync.Mutex
	roles   map[snowflake.ID][]snowflake.ID
	added   []string
	removed []string
}

func (f *fakeRest) GetMember(_, userID snowflake.ID, _ ...rest.RequestOpt) (*discord.Member, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	roles, ok := f.roles[userID]
	if !ok {
		return nil, &rest.Error{Response: &http.Response{StatusCode: http.StatusNotFound}}
	}
	return &discord.Member{User: discord.User{ID: userID}, RoleIDs: roles}, nil
}

func (f *fakeRest) AddMemberRole(_, userID, roleID snowflake.ID, _ ...rest.RequestOpt) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added = append(f.added, userID.String()+"+"+roleID.String())
	return nil
}

func (f *fakeRest) RemoveMemberRole(_, userID, roleID snowflake.ID, _ ...rest.RequestOpt) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, userID.String()+"-"+roleID.String())
	return nil
}

func TestFeedReconnectsResyncsAndSyncsRoles(t *testing.T) {
	var mu sync.Mutex
	connections, boardReads := 0, 0
	resynced := make(chan struct{}, 2) // one per board read

	mux := http.NewServeMux()
	writeJSON := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("GET /api/v1/achievements", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, []any{}) })
	mux.HandleFunc("GET /api/v1/guilds/{g}/ranks", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, []tectonic.GuildRank{
			{Name: "jade", MinPoints: 0, RoleID: ptr(jade)},
			{Name: "red_topaz", MinPoints: 50, RoleID: ptr(redRole)},
		})
	})
	mux.HandleFunc("GET /api/v1/guilds/{g}/records", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		boardReads++
		mu.Unlock()
		resynced <- struct{}{}
		writeJSON(w, tectonic.DetailedGuild{}) // no PB channel: nothing to edit
	})
	mux.HandleFunc("GET /api/v1/guilds/{g}/users/{ids}", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, []tectonic.DetailedUser{
			{UserID: alice, GuildID: guild, Points: 60},
			{UserID: bob, GuildID: guild, Points: 10},
			{UserID: gone, GuildID: guild, Points: 80},
		})
	})
	mux.HandleFunc("GET /api/v1/changes", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		connections++
		n := connections
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if n == 1 {
			// One notification, then the connection drops.
			w.Write([]byte("id: 9\nevent: points.changed\ndata: {\"guild_id\":\"" + guild + "\",\"user_ids\":[\"" + alice + "\",\"" + bob + "\",\"" + gone + "\"]}\n\n"))
			w.Write([]byte("id: 9\nevent: points.changed\ndata: {\"guild_id\":\"999999999999999999\",\"user_ids\":[\"" + alice + "\"]}\n\n"))
			return
		}
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush() // open the stream, then hold it
		<-r.Context().Done()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	api := tectonic.New(srv.URL, "key")
	cat, err := catalog.New(context.Background(), api)
	if err != nil {
		t.Fatal(err)
	}
	g := snowflake.MustParse(guild)
	fr := &fakeRest{roles: map[snowflake.ID][]snowflake.ID{
		snowflake.MustParse(alice): {snowflake.MustParse(jade)},
		snowflake.MustParse(bob):   {snowflake.MustParse(jade)},
	}}
	f := &Feed{
		API: api, Rest: fr, Ranks: ranks.NewCache(api), Catalog: cat,
		Guilds:  func() []snowflake.ID { return []snowflake.ID{g} },
		InGuild: func(id snowflake.ID) bool { return id == g },
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { f.Run(ctx); close(done) }()

	// A resync on the first connection and another after reconnecting.
	for range 2 {
		select {
		case <-resynced:
		case <-time.After(5 * time.Second):
			t.Fatal("feed didn't reconnect and resync")
		}
	}
	cancel()
	<-done

	fr.mu.Lock()
	defer fr.mu.Unlock()
	if want := []string{alice + "+" + redRole}; !slices.Equal(fr.added, want) {
		t.Errorf("added %v, want %v", fr.added, want)
	}
	if want := []string{alice + "-" + jade}; !slices.Equal(fr.removed, want) {
		t.Errorf("removed %v, want %v", fr.removed, want)
	}
	mu.Lock()
	defer mu.Unlock()
	if boardReads != 2 {
		t.Errorf("boards redrawn %d times, want once per connection (2)", boardReads)
	}
}

func ptr(s string) *string { return &s }
