// Package audit posts a short line to the guild's log channel when a moderator
// does something destructive, such as deleting a record or an event. Big
// removals (deactivation, leaving) post a full data dump instead, see
// internal/userdump.
package audit

import (
	"context"
	"errors"
	"fmt"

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

// Log posts "<@actor> line" to the log channel without pinging anyone. It
// never fails the command: the action already happened, so a failure is only
// logged.
func Log(ctx context.Context, r rest.Channels, api *tectonic.Client, guildID, actor snowflake.ID, line string) {
	log := logging.Logger(ctx)
	log.Info("Audit", "line", line)

	channel, err := Channel(ctx, api, guildID)
	if err != nil {
		log.Warn("Audit line not posted", "err", err)
		return
	}
	_, err = r.CreateMessage(channel, discord.MessageCreate{
		Content:         str.Audit(actor.String(), line),
		AllowedMentions: &discord.AllowedMentions{Parse: []discord.AllowedMentionType{}},
	}, rest.WithCtx(ctx))
	if err != nil {
		log.Warn("Audit line not posted", "err", err)
	}
}
