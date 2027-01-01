package pb

import (
	"context"
	"fmt"
	"strings"

	"github.com/Miconen/tectonic-bot/internal/approval"
	"github.com/Miconen/tectonic-bot/internal/award"
	"github.com/Miconen/tectonic-bot/internal/deps"
	"github.com/Miconen/tectonic-bot/internal/logging"
	"github.com/Miconen/tectonic-bot/internal/str"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

// kind renders PB requests from what the API holds (strategies/pb.ts). The
// API creates the record on approval, and gives the clan PB points fixed
// when the request was made if it takes #1.
type kind struct {
	d      deps.Deps
	bosses Bosses
}

// boss is the request's boss, or a bare one named after it if the boss list
// doesn't have it.
func (k kind) boss(r tectonic.MemberRequest) tectonic.Boss {
	if b, ok := k.bosses[r.BossName]; ok {
		return b
	}
	return tectonic.Boss{Name: r.BossName, DisplayName: r.BossName}
}

func title(b tectonic.Boss) string { return b.Category + ": " + b.DisplayName }

func (k kind) sourceName(ctx context.Context, r tectonic.MemberRequest) string {
	return k.d.Sources.Name(ctx, r.GuildID, clanPBSource)
}

func (k kind) Label(_ context.Context, r tectonic.MemberRequest, _ approval.Names) string {
	b := k.boss(r)
	return fmt.Sprintf("PB: %s %s — %d players", b.DisplayName, display(b, r.Value), len(r.UserIDs))
}

func (k kind) Denied(ctx context.Context, r tectonic.MemberRequest, _ approval.Names) string {
	return str.PBDenied(title(k.boss(r)), k.sourceName(ctx, r), r.Points)
}

func (k kind) Approved(ctx context.Context, r tectonic.MemberRequest, names approval.Names) string {
	if r.Outcome == nil || r.Outcome.Record == nil || r.Outcome.Record.Position == nil {
		return str.PBNotNewRecord
	}
	b, rec := k.boss(r), r.Outcome.Record
	lines := []string{str.PBNew(*rec.Position, title(b), valueLabel(b), displayWithTicks(b, rec.Value), k.sourceName(ctx, r), r.Points)}
	if len(r.Outcome.PointsGiven) > 0 {
		lines = append(lines, award.Summary(k.d.Ranks.Get(ctx, r.GuildID), r.Outcome.PointsGiven, names.Of))
	}
	return strings.Join(lines, "\n")
}

// AfterApprove redraws the board at once for a new #1, rather than waiting
// for the change feed.
func (k kind) AfterApprove(ctx context.Context, env approval.Env, r tectonic.MemberRequest) []string {
	if r.Outcome == nil || r.Outcome.Record == nil || r.Outcome.Record.Position == nil || *r.Outcome.Record.Position != 1 {
		return nil
	}
	logging.Logger(ctx).Info("New clan record", "boss", r.BossName, "value", r.Outcome.Record.Value)
	if err := updateEmbed(ctx, k.d.API, env.Rest, env.GuildID, r.BossName); err != nil {
		logging.Logger(ctx).Warn("Failed to update leaderboard embed", "err", err)
		return []string{str.PBFailedUpdatingEmbed}
	}
	return nil
}
