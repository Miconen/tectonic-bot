// Package award gives points and syncs rank roles (src/points/awardPoints.ts).
// Every command that hands out points goes through Give.
package award

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/Miconen/tectonic-bot/internal/deps"
	"github.com/Miconen/tectonic-bot/internal/members"
	"github.com/Miconen/tectonic-bot/internal/ranks"
	"github.com/Miconen/tectonic-bot/internal/str"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

// ChunkSize is how many user IDs go in one API call.
const ChunkSize = 50

// Give gives points to members, updates rank roles and returns the summary
// message (awardPoints in TS).
func Give(ctx context.Context, d deps.Deps, roles ranks.RoleEditor, guildID snowflake.ID, members []discord.Member, p tectonic.Points) (string, error) {
	ids := make([]string, 0, len(members))
	for _, m := range members {
		ids = append(ids, m.User.ID.String())
	}

	// IDs go in the URL, so large role awards are sent in chunks.
	var res []tectonic.PointsResponse
	for chunk := range slices.Chunk(ids, ChunkSize) {
		part, err := d.API.GivePoints(ctx, guildID.String(), chunk, p)
		if err != nil {
			return "", err
		}
		res = append(res, part...)
	}
	return Report(ctx, d, roles, guildID, members, res)
}

// Report updates rank roles for points the API has already given and
// returns the summary message. Give uses it, and so do writes that give
// points themselves (a PB record with award_points).
func Report(ctx context.Context, d deps.Deps, roles ranks.RoleEditor, guildID snowflake.ID, members []discord.Member, res []tectonic.PointsResponse) (string, error) {
	byID := make(map[string]discord.Member, len(members))
	for _, m := range members {
		byID[m.User.ID.String()] = m
	}

	rankList := d.Ranks.Get(ctx, guildID.String())

	lines := make([]string, 0, len(res))
	for _, entry := range res {
		m, ok := byID[entry.UserID]
		if !ok {
			lines = append(lines, str.CouldntGetUser(entry.UserID))
			continue
		}

		oldPoints := entry.Points - entry.GivenPoints
		t, err := ranks.ApplyTransition(ctx, roles, guildID, ranks.Member{ID: m.User.ID, RoleIDs: m.RoleIDs}, rankList, oldPoints, entry.Points)
		if err != nil {
			return "", fmt.Errorf("sync rank roles for %s: %w", m.User.ID, err)
		}
		lines = append(lines, Format(m.EffectiveName(), entry.GivenPoints, entry.Points, t))
	}
	return strings.Join(lines, "\n"), nil
}

// Format is formatPointsAward in TS.
func Format(displayName string, given, total int, t ranks.Transition) string {
	newIcon := ranks.Icon(t.New)
	if t.New == nil || t.New.Icon == nil {
		newIcon = ranks.Icon(t.Old)
	}

	out := str.PointsGranted(displayName, given, total-given, ranks.Icon(t.Old), total, newIcon)
	if t.Changed && t.New != nil {
		name := str.DisplayName(t.New.Name)
		if given >= 0 {
			out += "\n" + str.RankUp(ranks.Icon(t.New), name)
		} else {
			out += "\n" + str.RankDown(ranks.Icon(t.New), name)
		}
	}
	return out
}

// SyncRoles gives each member the rank role for their current points, where
// it's wrong. Members who were removed, or left Discord, are skipped. It reads
// points from the API, so it's right however the points changed.
func SyncRoles(ctx context.Context, api *tectonic.Client, rankCache *ranks.Cache, r rest.Rest, guildID snowflake.ID, userIDs []string) error {
	rankList := rankCache.Get(ctx, guildID.String())
	if !slices.ContainsFunc(rankList, func(r ranks.Rank) bool { return r.RoleID != nil }) {
		return nil
	}

	points := map[string]int{}
	for chunk := range slices.Chunk(userIDs, ChunkSize) {
		users, err := api.GetUsers(ctx, guildID.String(), tectonic.ByUserID(chunk...))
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

	found, err := members.Fetch(ctx, r, guildID, slices.Collect(maps.Keys(points)))
	if err != nil {
		return err
	}
	for id, m := range found {
		changed, err := ranks.Reconcile(ctx, r, guildID, ranks.Member{ID: m.User.ID, RoleIDs: m.RoleIDs}, rankList, points[id])
		if err != nil {
			return err
		}
		if changed {
			slog.Info("Synced rank role", "guild_id", guildID, "user_id", m.User.ID, "points", points[id])
		}
	}
	return nil
}

// Summary renders points the API already gave, one line per member with their
// rank change, without touching roles: for messages rendered from what the
// API holds, whose roles the change feed syncs.
func Summary(rankList []ranks.Rank, given []tectonic.PointsResponse, name func(userID string) string) string {
	lines := make([]string, 0, len(given))
	for _, g := range given {
		t := ranks.GetTransition(rankList, g.Points-g.GivenPoints, g.Points)
		lines = append(lines, Format(name(g.UserID), g.GivenPoints, g.Points, t))
	}
	return strings.Join(lines, "\n")
}
