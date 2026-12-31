package events

import (
	"testing"

	"github.com/disgoorg/disgo/gateway"
)

// Discord adds channel types over time. disgo v0.19.6 rejected the whole
// GUILD_CREATE when the server had a channel type it didn't know (type 20 in
// production), so the bot reconnected in a loop and never handled commands.
func TestGuildCreateWithUnknownChannelType(t *testing.T) {
	payload := `{"op":0,"t":"GUILD_CREATE","s":3,"d":{"id":"1","name":"Test","unavailable":false,
		"channels":[{"id":"2","type":20,"name":"new kind","guild_id":"1"},{"id":"3","type":0,"name":"general","guild_id":"1"}],
		"roles":[],"emojis":[],"members":[],"threads":[]}}`

	var m gateway.Message
	if err := m.UnmarshalJSON([]byte(payload)); err != nil {
		t.Fatalf("GUILD_CREATE with an unknown channel type must still parse: %v", err)
	}
	gc, ok := m.D.(gateway.EventGuildCreate)
	if !ok || len(gc.Channels) != 2 {
		t.Fatalf("got %T with %d channels, want EventGuildCreate with 2", m.D, len(gc.Channels))
	}
}
