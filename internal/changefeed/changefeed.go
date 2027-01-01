// Package changefeed keeps Discord in step with changes made in any app
// (tectonic-api#97). It listens to the API's change feed: a records change
// redraws those bosses' boards, a points change syncs those members' rank
// roles, and resolved requests get their Discord messages updated. The feed
// has no backlog, so on every (re)connect each board is redrawn and recently
// resolved requests still showing buttons are updated; a rank role missed
// while disconnected is fixed by hand.
//
// The bot's own commands still redraw and sync themselves, so their
// notifications repeat that work; both are safe to run twice.
package changefeed

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/Miconen/tectonic-bot/internal/award"
	"github.com/Miconen/tectonic-bot/internal/catalog"
	"github.com/Miconen/tectonic-bot/internal/commands/pb"
	"github.com/Miconen/tectonic-bot/internal/ranks"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

// Requests is what the feed needs from the approval flow.
type Requests interface {
	Sync(ctx context.Context, r rest.Rest, guildID snowflake.ID, ids []int64)
	Resync(ctx context.Context, r rest.Rest, guildID snowflake.ID) error
}

// Feed is what handling notifications needs.
type Feed struct {
	API     *tectonic.Client
	Rest    rest.Rest
	Ranks   *ranks.Cache
	Catalog *catalog.Catalog
	// Requests updates the messages of resolved member requests.
	Requests Requests
	// Guilds lists the guilds the bot is in, for the resync on connect.
	Guilds func() []snowflake.ID
	// InGuild says whether the bot is in a guild; other guilds' changes are
	// skipped.
	InGuild func(snowflake.ID) bool
}

const (
	minBackoff = time.Second
	maxBackoff = time.Minute
	// handleTimeout bounds the Discord and API work for one notification.
	handleTimeout = 30 * time.Second
	// resyncTimeout bounds redrawing every board of one guild. Discord
	// rate-limits message edits, so a full redraw takes longer than one
	// notification's work.
	resyncTimeout = 5 * time.Minute
)

// Run follows the change feed until ctx ends, reconnecting with backoff.
func (f *Feed) Run(ctx context.Context) {
	backoff := minBackoff
	for {
		err := f.API.StreamChanges(ctx, func() {
			backoff = minBackoff
			slog.Info("Change feed connected; redrawing every board")
			f.resync(ctx)
		}, func(ch tectonic.Change) { f.handle(ctx, ch) })
		if ctx.Err() != nil {
			return
		}
		slog.Warn("Change feed disconnected", "err", err, "retry_in", backoff.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// resync redraws every board, since notifications may have been missed while
// disconnected.
func (f *Feed) resync(ctx context.Context) {
	for _, g := range f.Guilds() {
		ctx, cancel := context.WithTimeout(ctx, resyncTimeout)
		var apiErr *tectonic.APIError
		switch err := pb.RedrawAll(ctx, f.API, f.Rest, g); {
		case errors.As(err, &apiErr) && apiErr.Code == tectonic.CodeGuildNotFound:
			// A server the bot is in but the API doesn't track has no boards.
			slog.Debug("Resync: guild not set up in the API", "guild_id", g)
			cancel()
			continue
		case err != nil:
			slog.Warn("Resync: redrawing boards failed", "guild_id", g, "err", err)
		}
		if f.Requests != nil {
			if err := f.Requests.Resync(ctx, f.Rest, g); err != nil {
				slog.Warn("Resync: updating resolved requests failed", "guild_id", g, "err", err)
			}
		}
		cancel()
	}
}

func (f *Feed) handle(ctx context.Context, ch tectonic.Change) {
	ctx, cancel := context.WithTimeout(ctx, handleTimeout)
	defer cancel()

	switch {
	case ch.Records != nil:
		g, ok := f.guild(ch.Records.GuildID)
		if !ok {
			return
		}
		if err := pb.RedrawBosses(ctx, f.API, f.Rest, g, ch.Records.Bosses); err != nil {
			slog.Warn("Change feed: redrawing boards failed", "guild_id", g, "bosses", ch.Records.Bosses, "action_id", ch.ActionID, "err", err)
		}
	case ch.Points != nil:
		g, ok := f.guild(ch.Points.GuildID)
		if !ok {
			return
		}
		for _, u := range ch.Points.UserIDs {
			f.Catalog.UserChanged(ch.Points.GuildID, u)
		}
		if err := award.SyncRoles(ctx, f.API, f.Ranks, f.Rest, g, ch.Points.UserIDs); err != nil {
			slog.Warn("Change feed: syncing rank roles failed", "guild_id", g, "users", len(ch.Points.UserIDs), "action_id", ch.ActionID, "err", err)
		}
	case ch.Requests != nil:
		g, ok := f.guild(ch.Requests.GuildID)
		if !ok || f.Requests == nil {
			return
		}
		f.Requests.Sync(ctx, f.Rest, g, ch.Requests.RequestIDs)
	}
}

func (f *Feed) guild(id string) (snowflake.ID, bool) {
	g, err := snowflake.Parse(id)
	if err != nil || !f.InGuild(g) {
		return 0, false
	}
	return g, true
}
