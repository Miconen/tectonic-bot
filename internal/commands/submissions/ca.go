package submissions

import (
	"context"
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"

	"github.com/Miconen/tectonic-bot/internal/approval"
	"github.com/Miconen/tectonic-bot/internal/award"
	"github.com/Miconen/tectonic-bot/internal/catalog"
	"github.com/Miconen/tectonic-bot/internal/deps"
	"github.com/Miconen/tectonic-bot/internal/opt"
	"github.com/Miconen/tectonic-bot/internal/preview"
	"github.com/Miconen/tectonic-bot/internal/reply"
	"github.com/Miconen/tectonic-bot/internal/str"
	"github.com/Miconen/tectonic-bot/internal/team"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

const caMaxPlayers = 7

var caCommand = discord.SlashCommandCreate{
	Name:        "ca",
	Description: "Request points for completing a combat achievement together",
	Options: append([]discord.ApplicationCommandOption{
		opt.Autocomplete("achievement", "The combat achievement completed"),
		screenshotOption("Screenshot proof of the combat achievement"),
	}, team.PlayerOptions(caMaxPlayers, 1)...),
}

func (s *service) ca(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	ctx := e.Ctx
	players, err := team.FromInteraction(data, *e.Member(), caMaxPlayers)
	if err != nil {
		return err
	}
	guild, err := s.begin(ctx, e, players)
	if err != nil {
		return err
	}

	name := data.String("achievement")
	entry, ok, err := s.d.Catalog.CombatAchievement(ctx, guild.GuildID, name)
	if err != nil {
		return reply.WithOverrides(err, str.CombatAchievementErrors(name))
	}
	if !ok {
		return reply.UserError(str.CANameNotFound(name))
	}

	users, err := s.d.API.GetUsers(ctx, guild.GuildID, tectonic.ByUserID(team.IDs(players)...))
	if err != nil {
		return reply.WithOverrides(err, str.AccountErrors(str.AccountArgs{}))
	}
	done := map[string]bool{}
	for i := range users {
		if catalog.HasCombatAchievement(&users[i], name) {
			done[users[i].UserID] = true
		}
	}
	var already, fresh []string
	for _, p := range players {
		if done[p.ID] {
			already = append(already, p.ID)
		} else {
			fresh = append(fresh, p.ID)
		}
	}
	if len(fresh) == 0 {
		return reply.UserError(str.CAAllAlreadyCompleted)
	}

	sourceName := entry.PointSourceDisplayName
	if sourceName == "" {
		sourceName = entry.PointSource
	}
	// Everyone on it gets the points, also those who already had the CA:
	// helping others counts.
	ids := team.IDs(players)
	return s.approvals.Post(ctx, e, guild, approval.Submission{
		Screenshot: data.Attachment("screenshot"),
		Request:    tectonic.NewMemberRequest{Kind: tectonic.RequestKindCA, UserIDs: ids, CAName: name},
		Errors:     str.CombatAchievementErrors(name),
		Content: func(r tectonic.MemberRequest) string {
			pv := preview.Render(ids, users, s.d.Ranks.Get(ctx, guild.GuildID), r.Points)
			return str.CARequestSubmitted(name, players[0].Name, sourceName, r.Points, already, fresh, pv)
		},
	})
}

// caAutocomplete lists the guild's CAs the invoker hasn't completed.
func (s *service) caAutocomplete(e *handler.AutocompleteEvent) error {
	guildID := e.GuildID().String()
	cas, err := s.d.Catalog.CombatAchievements(e.Ctx, guildID)
	if err != nil {
		return err
	}
	u, err := s.d.Catalog.User(e.Ctx, guildID, e.User().ID.String())
	if err != nil {
		return err
	}
	var open []tectonic.CombatAchievement
	for _, ca := range cas {
		if !catalog.HasCombatAchievement(u, ca.Name) {
			open = append(open, ca)
		}
	}
	return e.AutocompleteResult(catalog.Choices(open, e.Data.Focused().String(),
		func(ca tectonic.CombatAchievement) string { return fmt.Sprintf("%s | %d points", ca.Name, ca.Points) },
		func(ca tectonic.CombatAchievement) string { return ca.Name }))
}

// caKind: every member completes the CA and gets its points.
type caKind struct{ d deps.Deps }

func (k caKind) sourceName(ctx context.Context, r tectonic.MemberRequest) string {
	return k.d.Sources.Name(ctx, r.GuildID, r.PointSource)
}

func (k caKind) Label(_ context.Context, r tectonic.MemberRequest, _ approval.Names) string {
	return fmt.Sprintf("CA: %s | %dpts — %d players", r.CAName, r.Points, len(r.UserIDs))
}

func (k caKind) Denied(ctx context.Context, r tectonic.MemberRequest, _ approval.Names) string {
	return str.CADenied(k.sourceName(ctx, r), r.Points, r.CAName)
}

func (k caKind) Approved(ctx context.Context, r tectonic.MemberRequest, names approval.Names) string {
	lines := []string{str.CAApproved(k.sourceName(ctx, r), r.Points)}
	if r.Outcome != nil && len(r.Outcome.PointsGiven) > 0 {
		lines = append(lines, award.Summary(k.d.Ranks.Get(ctx, r.GuildID), r.Outcome.PointsGiven, names.Of))
	}
	return strings.Join(lines, "\n")
}
