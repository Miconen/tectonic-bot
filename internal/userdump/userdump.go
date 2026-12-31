// Package userdump posts a user's full API payload to the guild's log channel
// before their data is deleted (utils/dumpUserData.ts). Leaving the server and
// /moderation status deactivate both use it, and so does
// /moderation times removeall, before it deletes the member's records.
package userdump

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/Miconen/tectonic-bot/internal/audit"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

// Reasons shown in the dump message.
const (
	ReasonLeft        = "Leaving Server"
	ReasonDeactivated = "Deactivation"
	// ReasonRecordsRemoved is /moderation times removeall: the member stays,
	// their records go.
	ReasonRecordsRemoved = "All PB records removed"
)

// Post sends the dump as a JSON file, preferring the log channel over the mod
// channel.
func Post(ctx context.Context, r rest.Channels, api *tectonic.Client, guildID snowflake.ID, u *tectonic.DetailedUser, reason string) error {
	channelID, err := audit.Channel(ctx, api, guildID)
	if err != nil {
		return err
	}

	var pretty bytes.Buffer
	if err := json.Indent(&pretty, u.Raw, "", "  "); err != nil {
		return fmt.Errorf("format user dump: %w", err)
	}

	_, err = r.CreateMessage(channelID, discord.MessageCreate{
		Content: fmt.Sprintf("Dumping data of member before removal.  <@%s> (`%s`) Reason: %s", u.UserID, u.UserID, reason),
		Files:   []*discord.File{discord.NewFile(fmt.Sprintf("user-%s-%d.json", u.UserID, time.Now().UnixMilli()), "", &pretty)},
	}, rest.WithCtx(ctx))
	return err
}
