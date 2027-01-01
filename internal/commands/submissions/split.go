package submissions

import (
	"context"
	"fmt"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"

	"github.com/Miconen/tectonic-bot/internal/approval"
	"github.com/Miconen/tectonic-bot/internal/award"
	"github.com/Miconen/tectonic-bot/internal/deps"
	"github.com/Miconen/tectonic-bot/internal/preview"
	"github.com/Miconen/tectonic-bot/internal/reply"
	"github.com/Miconen/tectonic-bot/internal/str"
	"github.com/Miconen/tectonic-bot/internal/team"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

const splitMaxPlayers = 8

var splitCommand = discord.SlashCommandCreate{
	Name:        "split",
	Description: "Receive points for splitting",
	Options: append([]discord.ApplicationCommandOption{
		discord.ApplicationCommandOptionString{
			Name: "value", Description: "Value of the split drop?", Required: true,
			Choices: []discord.ApplicationCommandOptionChoiceString{
				{Name: "2-100m", Value: "split_low"},
				{Name: "100-500m", Value: "split_medium"},
				{Name: "500m+", Value: "split_high"},
			},
		},
		screenshotOption("Screenshot proof of the drop"),
	}, team.PlayerOptions(splitMaxPlayers, 1)...),
}

// split: everyone tagged must be activated, but only the submitter gets the
// points.
func (s *service) split(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	ctx := e.Ctx
	players, err := team.FromInteraction(data, *e.Member(), splitMaxPlayers)
	if err != nil {
		return err
	}
	guild, err := s.begin(ctx, e, players)
	if err != nil {
		return err
	}

	source := data.String("value")
	pts, err := s.d.Sources.Resolve(ctx, guild.GuildID, source)
	if err != nil {
		return reply.WithOverrides(err, str.GuildErrors(str.GuildArgs{PointSource: source}))
	}

	submitter := players[0]
	partners := team.IDs(players[1:])
	return s.approvals.Post(ctx, e, guild, approval.Submission{
		Screenshot: data.Attachment("screenshot"),
		Request:    tectonic.NewMemberRequest{Kind: tectonic.RequestKindSplit, UserIDs: team.IDs(players), PointSource: source},
		Errors:     str.GuildErrors(str.GuildArgs{PointSource: source}),
		Content: func(r tectonic.MemberRequest) string {
			pv := preview.Build(ctx, s.d.API, s.d.Ranks, guild.GuildID, []string{submitter.ID}, r.Points)
			return str.SplitRequestSubmitted(pts.Name, r.Points, submitter.Name, partners, pv)
		},
	})
}

// splitKind: only the submitter gets the points; the others are tagged.
type splitKind struct{ d deps.Deps }

func (k splitKind) Label(ctx context.Context, r tectonic.MemberRequest, names approval.Names) string {
	return fmt.Sprintf("Split: %s | %dpts — %s", k.d.Sources.Name(ctx, r.GuildID, r.PointSource), r.Points, names.Of(r.SubmitterID))
}

func (k splitKind) Denied(ctx context.Context, r tectonic.MemberRequest, names approval.Names) string {
	return str.SplitDenied(k.d.Sources.Name(ctx, r.GuildID, r.PointSource), r.Points, names.Of(r.SubmitterID))
}

func (k splitKind) Approved(ctx context.Context, r tectonic.MemberRequest, names approval.Names) string {
	lines := []string{str.SplitApproved(k.d.Sources.Name(ctx, r.GuildID, r.PointSource), r.Points)}
	if r.Outcome != nil && len(r.Outcome.PointsGiven) > 0 {
		lines = append(lines, award.Summary(k.d.Ranks.Get(ctx, r.GuildID), r.Outcome.PointsGiven, names.Of))
	}
	return strings.Join(lines, "\n")
}
