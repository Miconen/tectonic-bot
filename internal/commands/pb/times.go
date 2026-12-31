package pb

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/Miconen/tectonic-bot/internal/audit"
	"github.com/Miconen/tectonic-bot/internal/catalog"
	"github.com/Miconen/tectonic-bot/internal/deps"
	"github.com/Miconen/tectonic-bot/internal/logging"
	. "github.com/Miconen/tectonic-bot/internal/opt"
	"github.com/Miconen/tectonic-bot/internal/reply"
	"github.com/Miconen/tectonic-bot/internal/str"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
	"github.com/Miconen/tectonic-bot/internal/userdump"
)

// TimesGroup is /moderation times. It lives here because it edits the same
// records and leaderboard embeds as /pb.
var TimesGroup = Group("times", "Manage clan PB records",
	Sub("remove", "Remove a specific record",
		Autocomplete("record", "Record to remove")),
	Sub("adduser", "Add a user to the team of a boss's clan PB",
		User("username", "@User tag to add to a time"),
		Autocomplete("boss", "Boss to add the user to")),
	Sub("removeuser", "Remove a user from a boss's clan PB (deletes the record)",
		User("username", "@User tag to remove from a time"),
		Autocomplete("boss", "Boss to remove the user from")),
	Sub("removeall", "Delete every PB record a user is on (teammates lose them too)",
		User("username", "@User tag whose records to delete")),
	Sub("initialize-pb-channel", "Post the leaderboard embeds in this channel"),
)

// RegisterTimes adds the /times routes to an already prefixed router.
func RegisterTimes(r handler.Router, d deps.Deps) {
	t := &times{d: d}
	r.Route("/times", func(r handler.Router) {
		r.SlashCommand("/remove", t.remove)
		r.Autocomplete("/remove", t.recordAutocomplete)
		r.SlashCommand("/adduser", t.teammate(d.API.AddTeammate, str.TeammateAdded))
		r.SlashCommand("/removeuser", t.removeTeammate)
		r.SlashCommand("/removeall", t.removeAll)
		r.Autocomplete("/adduser", t.bossAutocomplete)
		r.Autocomplete("/removeuser", t.bossAutocomplete)
		r.SlashCommand("/initialize-pb-channel", t.initialize)
	})
}

type times struct{ d deps.Deps }

// remove deletes a record and, unlike the TS bot, redraws the leaderboard so
// a removed #1 doesn't linger in the embed.
func (t *times) remove(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	ctx := e.Ctx
	raw := data.String("record")
	id, err := strconv.Atoi(raw)
	if err != nil {
		return reply.UserError(str.RecordNotFound(raw))
	}
	if err := reply.Defer(ctx, e, true); err != nil {
		return err
	}

	guildID := e.GuildID().String()
	g, err := t.d.API.GetDetailedGuild(ctx, guildID)
	if err != nil {
		return reply.WithOverrides(err, str.RecordErrors())
	}
	rec, ok := findRecord(g, id)
	if !ok {
		return reply.UserError(str.RecordNotFound(raw))
	}
	if err := t.d.API.RemoveRecord(ctx, guildID, id); err != nil {
		return reply.WithOverrides(err, str.RecordErrors())
	}

	label := recordLabel(g, rec)
	t.auditRecords(e, str.AuditRecordRemoved(id, label), []restorable{restorableOf(g, rec)})
	msg := str.RecordRemoved(id, label)
	if rec.Position == 1 {
		msg += t.redraw(ctx, e, rec.BossName)
	}
	return reply.Ephemeral(ctx, e, msg)
}

type teamCall func(ctx context.Context, guildID, boss, userID string) error

func (t *times) teammate(call teamCall, done func(user, boss string) string) handler.SlashCommandHandler {
	return func(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
		ctx := e.Ctx
		user, name := picked(data)
		boss := data.String("boss")
		if err := reply.Defer(ctx, e, true); err != nil {
			return err
		}
		if err := call(ctx, e.GuildID().String(), boss, user.ID.String()); err != nil {
			return reply.WithOverrides(err, str.RecordErrors())
		}
		return reply.Ephemeral(ctx, e, done(name, boss)+t.redraw(ctx, e, boss))
	}
}

// removeTeammate takes a user off a boss's #1 record. A record needs its full
// team, so the API deletes the whole record and the next one moves up.
func (t *times) removeTeammate(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	ctx := e.Ctx
	user, name := picked(data)
	boss := data.String("boss")
	if err := reply.Defer(ctx, e, true); err != nil {
		return err
	}
	guildID := e.GuildID().String()
	// Read the record first: the reply and audit line describe it, and it's
	// gone afterwards.
	g, err := t.d.API.GetDetailedGuild(ctx, guildID)
	if err != nil {
		return reply.WithOverrides(err, str.RecordErrors())
	}
	if err := t.d.API.RemoveTeammate(ctx, guildID, boss, user.ID.String()); err != nil {
		return reply.WithOverrides(err, str.RecordErrors())
	}

	label, recordID := boss, 0
	var deleted []restorable
	if rec, ok := topRecordOf(g, boss); ok {
		label, recordID = recordLabel(g, rec), rec.RecordID
		deleted = append(deleted, restorableOf(g, rec))
	}
	t.auditRecords(e, str.AuditTeammateRemoved("<@"+user.ID.String()+">", recordID, label), deleted)
	return reply.Ephemeral(ctx, e, str.TeammateRemoved(name, label)+t.redraw(ctx, e, boss))
}

// removeAll deletes every record the user is on and redraws each board that
// showed one of them.
func (t *times) removeAll(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	ctx := e.Ctx
	user, name := picked(data)
	if err := reply.Defer(ctx, e, true); err != nil {
		return err
	}
	guildID := e.GuildID().String()
	// Snapshot the member first, like deactivation does: the dump lists every
	// record they're on with its date and whole team, so the records (their
	// teammates' included) can be restored by hand.
	u, err := t.d.API.GetUser(ctx, guildID, tectonic.ByUserID(user.ID.String()))
	if err != nil {
		return reply.WithOverrides(err, str.AccountErrors(str.AccountArgs{Username: name}))
	}
	if u == nil {
		return reply.UserError(str.NotActivated(name))
	}
	if len(u.Records) == 0 {
		return reply.Ephemeral(ctx, e, str.NoRecordsToRemove(name))
	}
	if err := userdump.Post(ctx, e.Client().Rest, t.d.API, *e.GuildID(), u, userdump.ReasonRecordsRemoved); err != nil {
		logging.Logger(ctx).Warn("Failed to dump member's data before removing their records", "err", err)
	}

	recs, err := t.d.API.RemoveUserRecords(ctx, guildID, user.ID.String())
	if err != nil {
		return reply.WithOverrides(err, str.AccountErrors(str.AccountArgs{Username: name}))
	}
	if len(recs) == 0 {
		return reply.Ephemeral(ctx, e, str.NoRecordsToRemove(name))
	}

	// The bosses are still there after the delete, so one fetch gives both
	// the labels and the boards to redraw.
	g, err := t.d.API.GetDetailedGuild(ctx, guildID)
	if err != nil {
		logging.Logger(ctx).Warn("Records deleted but guild fetch failed", "err", err)
	}
	sort.SliceStable(recs, func(i, j int) bool { return deletedKey(g, recs[i]) < deletedKey(g, recs[j]) })
	labels := make([]string, len(recs))
	for i, r := range recs {
		labels[i] = deletedLabel(g, r)
	}
	t.audit(e, str.AuditAllRecordsRemoved("<@"+user.ID.String()+">", labels))

	msg := str.AllRecordsRemoved(name, labels)
	if err != nil || !t.redrawAll(ctx, e, g, recs) {
		msg += "\n-# " + str.PBFailedUpdatingEmbed
	}
	return reply.Ephemeral(ctx, e, msg)
}

// redrawAll redraws each category that held one of recs. It reports whether
// every redraw worked.
func (t *times) redrawAll(ctx context.Context, e *handler.CommandEvent, g tectonic.DetailedGuild, recs []tectonic.DeletedRecord) bool {
	ok, done := true, map[string]bool{}
	for _, r := range recs {
		c, found := categoryFor(g, r.BossName)
		if !found || done[c.Name] {
			continue
		}
		done[c.Name] = true
		if err := redrawCategory(ctx, e.Client().Rest, *e.GuildID(), g, c); err != nil {
			logging.Logger(ctx).Warn("Failed to update leaderboard embed", "category", c.Name, "err", err)
			ok = false
		}
	}
	return ok
}

func (t *times) audit(e *handler.CommandEvent, line string) {
	audit.Log(e.Ctx, e.Client().Rest, t.d.API, *e.GuildID(), e.User().ID, line)
}

// restorable is a deleted record as attached to its audit line: boss_name,
// value and user_ids are what creating a record takes, so it can be put back
// by hand. removeall attaches the member's full dump instead.
type restorable struct {
	RecordID int      `json:"record_id"`
	BossName string   `json:"boss_name"`
	Value    int      `json:"value"`
	Date     string   `json:"date"`
	UserIDs  []string `json:"user_ids"`
}

// auditRecords posts line with the deleted records attached as JSON.
func (t *times) auditRecords(e *handler.CommandEvent, line string, recs []restorable) {
	if len(recs) == 0 {
		t.audit(e, line)
		return
	}
	name := fmt.Sprintf("records-%d.json", time.Now().UnixMilli())
	audit.LogJSON(e.Ctx, e.Client().Rest, t.d.API, *e.GuildID(), e.User().ID, line, name, recs)
}

// restorableOf is a board record with its team.
func restorableOf(g tectonic.DetailedGuild, r tectonic.GuildRecord) restorable {
	d := restorable{RecordID: r.RecordID, BossName: r.BossName, Value: r.Value, Date: r.Date, UserIDs: []string{}}
	for _, tm := range g.Teammates {
		if tm.RecordID == r.RecordID {
			d.UserIDs = append(d.UserIDs, tm.UserID)
		}
	}
	sort.Strings(d.UserIDs)
	return d
}

// picked is the "username" user and the name to show for them.
func picked(data discord.SlashCommandInteractionData) (discord.User, string) {
	user := data.User("username")
	name := user.EffectiveName()
	if m, ok := data.OptMember("username"); ok && m.Nick != nil {
		name = *m.Nick
	}
	return user, name
}

// redraw updates the boss's embed and returns a warning line if that failed.
func (t *times) redraw(ctx context.Context, e *handler.CommandEvent, boss string) string {
	if err := updateEmbed(ctx, t.d.API, e.Client().Rest, *e.GuildID(), boss); err != nil {
		logging.Logger(ctx).Warn("Failed to update leaderboard embed", "err", err)
		return "\n-# " + str.PBFailedUpdatingEmbed
	}
	return ""
}

// initialize replaces the leaderboard embeds with fresh ones in this channel
// and stores their message IDs so new PBs can edit them.
func (t *times) initialize(_ discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
	ctx := e.Ctx
	if err := reply.Defer(ctx, e, true); err != nil {
		return err
	}
	guildID := e.GuildID().String()
	g, err := t.d.API.GetDetailedGuild(ctx, guildID)
	if err != nil {
		return reply.WithOverrides(err, str.GuildErrors(str.GuildArgs{}))
	}
	cats := boards(g)
	if len(cats) == 0 {
		return reply.UserError(str.TimesNoBoards)
	}

	r := e.Client().Rest
	deleteOldBoards(ctx, r, g, cats)

	names, err := teamNames(ctx, r, *e.GuildID(), cats...)
	if err != nil {
		return err
	}
	channelID := e.Channel().ID()
	update := tectonic.PBUpdate{ChannelID: channelID.String()}
	for _, c := range cats {
		msg, err := r.CreateMessage(channelID, discord.MessageCreate{Embeds: []discord.Embed{renderEmbed(c, names)}}, rest.WithCtx(ctx))
		if err != nil {
			return fmt.Errorf("post %s embed: %w", c.Name, err)
		}
		update.CategoryMessages = append(update.CategoryMessages, tectonic.CategoryMessage{MessageID: msg.ID.String(), Category: c.Name})
	}

	if err := t.d.API.UpdateGuild(ctx, guildID, tectonic.GuildUpdate{PBUpdate: &update}); err != nil {
		logging.Logger(ctx).Error("Failed to store embed message IDs", "err", err)
		return reply.SystemError(str.TimesEmbedsNotSaved)
	}
	return reply.Ephemeral(ctx, e, str.TimesBoardsCreated)
}

// deleteOldBoards removes the previous embeds one by one. The TS bot used a
// bulk delete, which Discord refuses for messages older than two weeks, so old
// boards were left behind.
func deleteOldBoards(ctx context.Context, r rest.Rest, g tectonic.DetailedGuild, cats []boardCategory) {
	if g.PBChannelID == nil {
		return
	}
	channelID, err := snowflake.Parse(*g.PBChannelID)
	if err != nil {
		return
	}
	for _, c := range cats {
		id, err := snowflake.Parse(c.messageID)
		if err != nil {
			continue
		}
		if err := r.DeleteMessage(channelID, id, rest.WithCtx(ctx)); err != nil {
			logging.Logger(ctx).Debug("Old leaderboard embed already gone", "category", c.Name, "err", err)
		}
	}
}

func findRecord(g tectonic.DetailedGuild, id int) (tectonic.GuildRecord, bool) {
	for _, r := range g.Records {
		if r.RecordID == id {
			return r, true
		}
	}
	return tectonic.GuildRecord{}, false
}

func bossOf(g tectonic.DetailedGuild, name string) (tectonic.Boss, bool) {
	for _, b := range g.Bosses {
		if b.Name == name {
			return b, true
		}
	}
	return tectonic.Boss{}, false
}

// recordChoice is recordLabel plus the last 4 digits of each player's ID, so
// records with close values can be told apart (as in the TS record picker).
func recordChoice(g tectonic.DetailedGuild, r tectonic.GuildRecord) string {
	var ids []string
	for _, t := range g.Teammates {
		if t.RecordID == r.RecordID {
			ids = append(ids, t.UserID[max(len(t.UserID)-4, 0):])
		}
	}
	label := recordLabel(g, r)
	if len(ids) > 0 {
		label += " | " + strings.Join(ids, ", ")
	}
	return label
}

// bossChoice is "Category | Boss - 01:23.40 (139 ticks)" for a #1 record, as
// in the TS boss picker.
func bossChoice(g tectonic.DetailedGuild, r tectonic.GuildRecord) string {
	b, ok := bossOf(g, r.BossName)
	if !ok {
		return r.BossName
	}
	return fmt.Sprintf("%s | %s - %s", b.Category, b.DisplayName, displayWithTicks(b, r.Value))
}

// topRecordOf is the boss's #1 record.
func topRecordOf(g tectonic.DetailedGuild, boss string) (tectonic.GuildRecord, bool) {
	for _, r := range g.Records {
		if r.BossName == boss && r.Position == 1 {
			return r, true
		}
	}
	return tectonic.GuildRecord{}, false
}

// deletedKey sorts deleted records by category, then boss.
func deletedKey(g tectonic.DetailedGuild, r tectonic.DeletedRecord) string {
	if b, ok := bossOf(g, r.BossName); ok {
		return b.Category + "|" + b.DisplayName
	}
	return "~" + r.BossName
}

// deletedLabel describes a record the API already deleted.
func deletedLabel(g tectonic.DetailedGuild, r tectonic.DeletedRecord) string {
	b, ok := bossOf(g, r.BossName)
	if !ok {
		return fmt.Sprintf("`#%d` %s", r.RecordID, r.BossName)
	}
	return fmt.Sprintf("`#%d` %s | %s - %s", r.RecordID, b.Category, b.DisplayName, display(b, r.Value))
}

// recordLabel is "Category | Boss #1 - 01:23.40".
func recordLabel(g tectonic.DetailedGuild, r tectonic.GuildRecord) string {
	b, ok := bossOf(g, r.BossName)
	if !ok {
		return fmt.Sprintf("%s #%d", r.BossName, r.Position)
	}
	return fmt.Sprintf("%s | %s #%d - %s", b.Category, b.DisplayName, r.Position, display(b, r.Value))
}

// recordAutocomplete lists every record, by boss then position.
func (t *times) recordAutocomplete(e *handler.AutocompleteEvent) error {
	g, err := t.d.API.GetDetailedGuild(e.Ctx, e.GuildID().String())
	if err != nil {
		return err
	}
	recs := append([]tectonic.GuildRecord(nil), g.Records...)
	sort.Slice(recs, func(i, j int) bool {
		if recs[i].BossName != recs[j].BossName {
			return recs[i].BossName < recs[j].BossName
		}
		return recs[i].Position < recs[j].Position
	})
	return e.AutocompleteResult(catalog.Choices(recs, e.Data.Focused().String(),
		func(r tectonic.GuildRecord) string { return truncate(recordChoice(g, r), 100) },
		func(r tectonic.GuildRecord) string { return strconv.Itoa(r.RecordID) }))
}

// bossAutocomplete lists bosses that have a #1 record (the only ones with a
// team to edit).
func (t *times) bossAutocomplete(e *handler.AutocompleteEvent) error {
	g, err := t.d.API.GetDetailedGuild(e.Ctx, e.GuildID().String())
	if err != nil {
		return err
	}
	var tops []tectonic.GuildRecord
	for _, r := range g.Records {
		if r.Position == 1 {
			tops = append(tops, r)
		}
	}
	return e.AutocompleteResult(catalog.Choices(tops, e.Data.Focused().String(),
		func(r tectonic.GuildRecord) string { return truncate(bossChoice(g, r), 100) },
		func(r tectonic.GuildRecord) string { return r.BossName }))
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-3]) + "..."
	}
	return s
}
