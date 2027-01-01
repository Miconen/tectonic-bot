package submissions

import (
	"context"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"

	"github.com/Miconen/tectonic-bot/internal/approval"
	"github.com/Miconen/tectonic-bot/internal/catalog"
	"github.com/Miconen/tectonic-bot/internal/opt"
	"github.com/Miconen/tectonic-bot/internal/reply"
	"github.com/Miconen/tectonic-bot/internal/str"
	"github.com/Miconen/tectonic-bot/internal/team"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

var achievementCommand = discord.SlashCommandCreate{
	Name:        "achievement",
	Description: "Submit an achievement request for admin approval",
	Options: []discord.ApplicationCommandOption{
		opt.Autocomplete("achievement", "Achievement to request"),
		screenshotOption("Screenshot proof of the achievement"),
	},
}

func (s *service) achievement(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	ctx := e.Ctx
	me := invoker(e)
	name := data.String("achievement")

	// The TS bot accepted any text here; only real achievements can be granted.
	if !s.knownAchievement(name) {
		return reply.UserError(str.AchievementUnknown(name))
	}

	guild, err := s.begin(ctx, e, []team.Player{me})
	if err != nil {
		return err
	}
	u, err := s.d.Catalog.User(ctx, guild.GuildID, me.ID)
	if err != nil {
		return reply.WithOverrides(err, str.AccountErrors(str.AccountArgs{Username: me.Name}))
	}
	if catalog.HasAchievement(u, name) {
		return reply.UserError(str.AchievementAlreadyHas(me.Name, name))
	}

	return s.approvals.Post(ctx, e, guild, approval.Submission{
		Screenshot: data.Attachment("screenshot"),
		Request:    tectonic.NewMemberRequest{Kind: tectonic.RequestKindAchievement, UserIDs: []string{me.ID}, AchievementName: name},
		Errors:     str.AchievementErrors(me.Name, name),
		Content:    func(tectonic.MemberRequest) string { return str.AchievementRequestSubmitted(name, me.Name) },
	})
}

func (s *service) knownAchievement(name string) bool {
	for _, a := range s.d.Catalog.Achievements {
		if a.Name == name {
			return true
		}
	}
	return false
}

// achievementAutocomplete lists achievements the invoker doesn't have yet.
func (s *service) achievementAutocomplete(e *handler.AutocompleteEvent) error {
	u, err := s.d.Catalog.User(e.Ctx, e.GuildID().String(), e.User().ID.String())
	if err != nil {
		return err
	}
	var missing []tectonic.Achievement
	for _, a := range s.d.Catalog.Achievements {
		if !catalog.HasAchievement(u, a.Name) {
			missing = append(missing, a)
		}
	}
	name := func(a tectonic.Achievement) string { return a.Name }
	return e.AutocompleteResult(catalog.Choices(missing, e.Data.Focused().String(), name, name))
}

// achievementKind: the submitter gets the achievement.
type achievementKind struct{}

func (achievementKind) Label(_ context.Context, r tectonic.MemberRequest, names approval.Names) string {
	return "Achievement: " + r.AchievementName + " — " + names.Of(r.SubmitterID)
}

func (achievementKind) Denied(_ context.Context, r tectonic.MemberRequest, names approval.Names) string {
	return str.AchievementDenied(r.AchievementName, names.Of(r.SubmitterID))
}

func (achievementKind) Approved(_ context.Context, r tectonic.MemberRequest, names approval.Names) string {
	return strings.Join([]string{str.AchievementApproved(r.AchievementName), str.AchievementGranted(r.AchievementName, names.Of(r.SubmitterID))}, "\n")
}
