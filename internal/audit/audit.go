// Package audit posts a short line to the guild's log channel when a moderator
// does something destructive, such as deleting a record or an event. Big
// removals (deactivation, leaving) post a full data dump instead, see
// internal/userdump.
package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/Miconen/tectonic-bot/internal/logging"
	"github.com/Miconen/tectonic-bot/internal/str"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

// Channel is the guild's log channel, or its mod channel if no log channel is
// set.
func Channel(ctx context.Context, api *tectonic.Client, guildID snowflake.ID) (snowflake.ID, error) {
	guild, err := api.GetGuild(ctx, guildID.String())
	if err != nil {
		return 0, fmt.Errorf("fetch guild config: %w", err)
	}
	channel := guild.LogChannelID
	if channel == nil {
		channel = guild.ModChannelID
	}
	if channel == nil {
		return 0, errors.New("no log or mod channel configured for guild")
	}
	id, err := snowflake.Parse(*channel)
	if err != nil {
		return 0, fmt.Errorf("parse channel id %q: %w", *channel, err)
	}
	return id, nil
}

// maxContent is Discord's message length limit.
const maxContent = 2000

// Log posts "<@actor> line" to the log channel without pinging anyone. It
// never fails the command: the action already happened, so a failure is only
// logged.
func Log(ctx context.Context, r rest.Channels, api *tectonic.Client, guildID, actor snowflake.ID, line string) {
	post(ctx, r, api, guildID, actor, line, nil)
}

// LogJSON is Log with data attached as an indented JSON file called name, so
// what was deleted can be restored by hand. The data matters more than the
// line, so a line too long for one message is cut short instead of failing.
func LogJSON(ctx context.Context, r rest.Channels, api *tectonic.Client, guildID, actor snowflake.ID, line, name string, data any) {
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		logging.Logger(ctx).Error("Audit data not encoded", "err", err)
		post(ctx, r, api, guildID, actor, line, nil)
		return
	}
	post(ctx, r, api, guildID, actor, line, discord.NewFile(name, "", bytes.NewReader(b)))
}

func post(ctx context.Context, r rest.Channels, api *tectonic.Client, guildID, actor snowflake.ID, line string, file *discord.File) {
	log := logging.Logger(ctx)
	log.Info("Audit", "line", line)

	channel, err := Channel(ctx, api, guildID)
	if err != nil {
		log.Warn("Audit line not posted", "err", err)
		return
	}
	msg := discord.MessageCreate{
		Content:         fit(str.Audit(actor.String(), line)),
		AllowedMentions: &discord.AllowedMentions{Parse: []discord.AllowedMentionType{}},
	}
	if file != nil {
		msg.Files = []*discord.File{file}
	}
	if _, err := r.CreateMessage(channel, msg, rest.WithCtx(ctx)); err != nil {
		log.Warn("Audit line not posted", "err", err)
	}
}

// fit cuts content to Discord's limit at a line break, saying it was cut.
func fit(content string) string {
	if len(content) <= maxContent {
		return content
	}
	cut := content[:maxContent-len(str.AuditCut)-1]
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i]
	}
	for !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut + "\n" + str.AuditCut
}
