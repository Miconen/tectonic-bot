// Package changefeed keeps Discord in step with changes made in any app
// (tectonic-api#97). It listens to the API's change feed: a records change
// redraws those bosses' boards, and a points change syncs those members'
// rank roles. The feed has no backlog, so every board is redrawn whenever it
// (re)connects; a rank role missed while disconnected is fixed by hand.
//
// The bot's own commands still redraw and sync themselves, so their
// notifications repeat that work; both are safe to run twice.
package changefeed

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/Miconen/tectonic-bot/internal/award"
	"github.com/Miconen/tectonic-bot/internal/catalog"
	"github.com/Miconen/tectonic-bot/internal/commands/pb"
	"github.com/Miconen/tectonic-bot/internal/members"
	"github.com/Miconen/tectonic-bot/internal/ranks"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

// Feed is what handling notifications needs.
type Feed struct {
	API     *tectonic.Client
	Rest    rest.Rest
	Ranks   *ranks.Cache
	Catalog *catalog.Catalog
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
		case err != nil:
			slog.Warn("Resync: redrawing boards failed", "guild_id", g, "err", err)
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
		if err := f.syncRoles(ctx, g, ch.Points.UserIDs); err != nil {
			slog.Warn("Change feed: syncing rank roles failed", "guild_id", g, "users", len(ch.Points.UserIDs), "action_id", ch.ActionID, "err", err)
		}
	}
}

func (f *Feed) guild(id string) (snowflake.ID, bool) {
	g, err := snowflake.Parse(id)
	if err != nil || !f.InGuild(g) {
		return 0, false
	}
	return g, true
}

// syncRoles gives each member the rank role for their current points, where
// it's wrong. Members who were removed, or left Discord, are skipped.
func (f *Feed) syncRoles(ctx context.Context, guildID snowflake.ID, userIDs []string) error {
	rankList := f.Ranks.Get(ctx, guildID.String())
	if !slices.ContainsFunc(rankList, func(r ranks.Rank) bool { return r.RoleID != nil }) {
		return nil
	}

	points := map[string]int{}
	for chunk := range slices.Chunk(userIDs, award.ChunkSize) {
		users, err := f.API.GetUsers(ctx, guildID.String(), tectonic.ByUserID(chunk...))
		if errors.Is(err, tectonic.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		for _, u := range users {
			points[u.UserID] = u.Points
		}
	}

	found, err := members.Fetch(ctx, f.Rest, guildID, slices.Collect(maps.Keys(points)))
	if err != nil {
		return err
	}
	for id, m := range found {
		if err := reconcile(ctx, f.Rest, guildID, m, rankList, points[id]); err != nil {
			return err
		}
	}
	return nil
}

func reconcile(ctx context.Context, r ranks.RoleEditor, guildID snowflake.ID, m discord.Member, rankList []ranks.Rank, points int) error {
	changed, err := ranks.Reconcile(ctx, r, guildID, ranks.Member{ID: m.User.ID, RoleIDs: m.RoleIDs}, rankList, points)
	if changed && err == nil {
		slog.Info("Change feed: synced rank role", "guild_id", guildID, "user_id", m.User.ID, "points", points)
	}
	return err
}
