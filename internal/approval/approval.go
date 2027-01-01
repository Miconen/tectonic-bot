// Package approval is the moderator approval flow for PB, split, CA and
// achievement requests.
//
// The API holds the requests (tectonic-api#114), so they survive restarts and
// can be resolved from the website too. This package keeps no state: a
// command posts a request through Post, moderators approve or deny it with the
// buttons or /accept and /deny, and Sync updates the Discord messages of
// requests resolved anywhere, from the change feed.
package approval

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/handler"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"github.com/Miconen/tectonic-bot/internal/award"
	"github.com/Miconen/tectonic-bot/internal/deps"
	"github.com/Miconen/tectonic-bot/internal/logging"
	"github.com/Miconen/tectonic-bot/internal/members"
	"github.com/Miconen/tectonic-bot/internal/mw"
	"github.com/Miconen/tectonic-bot/internal/opt"
	"github.com/Miconen/tectonic-bot/internal/reply"
	"github.com/Miconen/tectonic-bot/internal/str"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

// Kind renders one kind of request from what the API holds. It must not
// depend on anything kept in memory: the request may have been made before a
// restart, or resolved on the website.
type Kind interface {
	// Label describes the request in /accept and /deny autocomplete.
	Label(ctx context.Context, r tectonic.MemberRequest, names Names) string
	// Approved replaces the member's message once approved. It only renders:
	// rank roles are synced separately.
	Approved(ctx context.Context, r tectonic.MemberRequest, names Names) string
	// Denied replaces the member's message once denied.
	Denied(ctx context.Context, r tectonic.MemberRequest, names Names) string
}

// AfterApprover is a Kind with Discord work to do when a moderator approves
// from Discord, such as redrawing a board at once rather than waiting for the
// change feed. It returns warnings for the moderator.
type AfterApprover interface {
	AfterApprove(ctx context.Context, env Env, r tectonic.MemberRequest) []string
}

// Env is the Discord side a Kind works with.
type Env struct {
	Rest    rest.Rest
	GuildID snowflake.ID
}

// Names maps user IDs to display names. Anyone missing (they left, or the
// lookup failed) is shown as a mention.
type Names map[string]string

func (n Names) Of(id string) string {
	if name, ok := n[id]; ok {
		return name
	}
	return "<@" + id + ">"
}

// Service posts and resolves requests.
type Service struct {
	d     deps.Deps
	kinds map[string]Kind
	http  *http.Client
}

func New(d deps.Deps) *Service {
	return &Service{d: d, kinds: map[string]Kind{}, http: &http.Client{Timeout: 30 * time.Second}}
}

// Handle registers how one kind of request is rendered.
func (s *Service) Handle(kind string, k Kind) { s.kinds[kind] = k }

// Submission is what a command posts for approval.
type Submission struct {
	Screenshot discord.Attachment
	Request    tectonic.NewMemberRequest
	// Content renders the request message from what the API saved, whose
	// points the API worked out.
	Content func(r tectonic.MemberRequest) string
	// Errors overrides the messages for API errors creating the request.
	Errors str.Overrides
}

// Post creates the request in the API, replaces the deferred reply with it and
// adds Approve/Deny buttons, in the guild's mod channel when one is set. The
// member's message keeps the screenshot for good: the API stores where it is.
// The caller must have fetched guild successfully: a failed config lookup
// never falls back to public buttons (#157).
func (s *Service) Post(ctx context.Context, e *handler.CommandEvent, guild tectonic.Guild, sub Submission) error {
	log := logging.Logger(ctx)
	shot, err := s.download(ctx, sub.Screenshot.URL)
	if err != nil {
		log.Warn("download screenshot", "err", err)
		return reply.UserError(str.ScreenshotFailed)
	}
	file := func() *discord.File {
		return discord.NewFile(sub.Screenshot.Filename, "", strings.NewReader(string(shot)))
	}

	guildID := e.GuildID().String()
	r, err := s.d.API.CreateRequest(ctx, guildID, sub.Request)
	if err != nil {
		return reply.WithOverrides(err, sub.Errors)
	}
	log = log.With("request", r.RequestID, "kind", r.Kind)
	content := sub.Content(r)

	id := strconv.FormatInt(r.RequestID, 10)
	buttons := discord.NewActionRow(
		discord.NewSuccessButton("Accept", "/request/accept/"+id),
		discord.NewDangerButton("Deny", "/request/deny/"+id),
	)
	rst := e.Client().Rest
	var refs tectonic.RequestMessage

	if guild.ModChannelID != nil {
		if modChannel, _ := snowflake.Parse(*guild.ModChannelID); modChannel != 0 {
			modMsg, err := rst.CreateMessage(modChannel, discord.MessageCreate{
				Content:    content,
				Components: []discord.LayoutComponent{buttons},
				Files:      []*discord.File{file()},
			}, rest.WithCtx(ctx))
			if err == nil {
				refs.ModChannelID, refs.ModMessageID = modChannel.String(), modMsg.ID.String()
			} else {
				log.Warn("Failed to send to mod channel, buttons on user message", "err", err)
			}
		}
	}

	update := discord.NewMessageUpdate().WithContent(content).WithFiles(file())
	if refs.ModMessageID == "" {
		update = update.WithComponents(buttons)
	}
	msg, err := rst.UpdateInteractionResponse(e.ApplicationID(), e.Token(), update, rest.WithCtx(ctx))
	if err != nil {
		if refs.ModMessageID != "" {
			modChannel, _ := snowflake.Parse(refs.ModChannelID)
			modMsg, _ := snowflake.Parse(refs.ModMessageID)
			_ = rst.DeleteMessage(modChannel, modMsg)
		}
		// Nobody can see it, so it mustn't wait in the review queue.
		if _, derr := s.d.API.DenyRequest(ctx, guildID, r.RequestID, "Couldn't be posted on Discord"); derr != nil {
			log.Error("Failed to deny a request that couldn't be posted", "err", derr)
		}
		return err
	}
	refs.ChannelID, refs.MessageID = msg.ChannelID.String(), msg.ID.String()
	if len(msg.Attachments) > 0 {
		refs.ScreenshotURL = msg.Attachments[0].URL
	}
	// The buttons work without the refs; the website needs them for the
	// screenshot, and Sync to edit the messages.
	if _, err := s.d.API.SetRequestMessage(ctx, guildID, r.RequestID, refs); err != nil {
		log.Error("Failed to save the request's message", "err", err)
	}
	log.Info("Request posted")
	return nil
}

func (s *Service) download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, 25<<20))
}

// Register adds the buttons and /accept, /deny.
func (s *Service) Register(r handler.Router) {
	r.Group(func(r handler.Router) {
		r.Use(mw.RequireAdmin)

		r.ButtonComponent("/request/accept/{id}", func(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
			return s.accept(e.Ctx, e, e.Vars["id"])
		})
		r.ButtonComponent("/request/deny/{id}", func(_ discord.ButtonInteractionData, e *handler.ComponentEvent) error {
			return s.deny(e.Ctx, e, e.Vars["id"])
		})
		r.SlashCommand("/accept", func(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
			return s.accept(e.Ctx, e, data.String("id"))
		})
		r.SlashCommand("/deny", func(data discord.SlashCommandInteractionData, e *handler.CommandEvent) error {
			return s.deny(e.Ctx, e, data.String("id"))
		})
		r.Autocomplete("/accept", s.autocomplete)
		r.Autocomplete("/deny", s.autocomplete)
	})
}

// Commands are the slash command definitions to sync.
var Commands = []discord.ApplicationCommandCreate{
	idCommand("accept", "Accept a pending request by id"),
	idCommand("deny", "Deny a pending request by id"),
}

func idCommand(name, desc string) discord.SlashCommandCreate {
	return discord.SlashCommandCreate{
		Name:        name,
		Description: desc,
		Options: []discord.ApplicationCommandOption{
			opt.Autocomplete("id", "Id of the pending request"),
		},
	}
}

type event interface {
	reply.Event
	GuildID() *snowflake.ID
	Client() *bot.Client
}

func (s *Service) accept(ctx context.Context, e event, raw string) error {
	return s.resolve(ctx, e, raw, true)
}

func (s *Service) deny(ctx context.Context, e event, raw string) error {
	return s.resolve(ctx, e, raw, false)
}

// resolve approves or denies through the API, which refuses a request already
// resolved (by another moderator, or on the website), then updates Discord.
func (s *Service) resolve(ctx context.Context, e event, raw string, approve bool) error {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return reply.UserError(str.RequestNotFound)
	}
	guildID := *e.GuildID()
	log := logging.Logger(ctx).With("request", id, "approve", approve)
	log.Info("Resolving request")

	if err := reply.Defer(ctx, e, true); err != nil {
		return err
	}

	var r tectonic.MemberRequest
	if approve {
		r, err = s.d.API.ApproveRequest(ctx, guildID.String(), id)
	} else {
		r, err = s.d.API.DenyRequest(ctx, guildID.String(), id, "")
	}
	var apiErr *tectonic.APIError
	switch {
	case errors.As(err, &apiErr) && apiErr.Code == tectonic.CodeRequestNotFound:
		return reply.Ephemeral(ctx, e, str.RequestNotFound)
	case errors.As(err, &apiErr) && apiErr.Code == tectonic.CodeRequestResolved:
		// Someone got there first; make sure the message shows it.
		if r, err := s.d.API.GetRequest(ctx, guildID.String(), id); err == nil {
			s.finish(ctx, e.Client().Rest, r)
			return reply.Ephemeral(ctx, e, str.RequestAlreadyResolved(r.Status, link(r)))
		}
		return reply.Ephemeral(ctx, e, str.RequestAlreadyResolved("", ""))
	case err != nil && approve:
		// Still pending, so it can be retried (#153).
		log.Error("Request approval failed", "err", err)
		return reply.Ephemeral(ctx, e, str.RequestApproveFailed(reply.MessageFor(ctx, err)))
	case err != nil:
		return err
	}

	var warnings []string
	if approve {
		env := Env{Rest: e.Client().Rest, GuildID: guildID}
		if r.Outcome != nil && len(r.Outcome.PointsGiven) > 0 {
			ids := make([]string, len(r.Outcome.PointsGiven))
			for i, g := range r.Outcome.PointsGiven {
				ids[i] = g.UserID
			}
			if err := award.SyncRoles(ctx, s.d.API, s.d.Ranks, env.Rest, guildID, ids); err != nil {
				log.Warn("Failed to sync rank roles", "err", err)
				warnings = append(warnings, str.RequestRolesFailed(reply.MessageFor(ctx, err)))
			}
		}
		if k, ok := s.kinds[r.Kind].(AfterApprover); ok {
			warnings = append(warnings, k.AfterApprove(ctx, env, r)...)
		}
	}
	s.finish(ctx, e.Client().Rest, r)
	log.Info("Request resolved", "status", r.Status)

	msg := str.RequestDenied(link(r))
	if approve {
		msg = str.RequestApproved(link(r))
	}
	for _, w := range warnings {
		msg += "\n" + w
	}
	return reply.Ephemeral(ctx, e, msg)
}

// Sync updates the Discord messages of resolved requests, whichever app
// resolved them. The change feed calls it; doing it twice is harmless.
func (s *Service) Sync(ctx context.Context, r rest.Rest, guildID snowflake.ID, ids []int64) {
	for _, id := range ids {
		req, err := s.d.API.GetRequest(ctx, guildID.String(), id)
		if err != nil {
			slog.Warn("Sync request: fetching it failed", "guild_id", guildID, "request", id, "err", err)
			continue
		}
		if req.Status != tectonic.RequestPending {
			s.finish(ctx, r, req)
		}
	}
}

// resyncWindow is how far back Resync looks for requests resolved while the
// bot wasn't listening.
const resyncWindow = 24 * time.Hour

// Resync finishes requests resolved while the bot wasn't following the change
// feed: recently resolved ones whose buttons are still up.
func (s *Service) Resync(ctx context.Context, r rest.Rest, guildID snowflake.ID) error {
	list, err := s.d.API.ListRequests(ctx, guildID.String(), "all", 50)
	if err != nil {
		return err
	}
	for _, req := range list {
		if req.Status == tectonic.RequestPending || req.ResolvedAt == nil || time.Since(*req.ResolvedAt) > resyncWindow {
			continue
		}
		if buttonsUp(ctx, r, req) {
			s.finish(ctx, r, req)
		}
	}
	return nil
}

// buttonsUp reports whether the request's buttons are still on Discord: the
// mod channel copy still exists, or the member's message still has them.
func buttonsUp(ctx context.Context, r rest.Rest, req tectonic.MemberRequest) bool {
	if channel, msg, ok := parseRefs(req.ModChannelID, req.ModMessageID); ok {
		_, err := r.GetMessage(channel, msg, rest.WithCtx(ctx))
		return err == nil
	}
	if channel, msg, ok := parseRefs(req.ChannelID, req.MessageID); ok {
		m, err := r.GetMessage(channel, msg, rest.WithCtx(ctx))
		return err == nil && len(m.Components) > 0
	}
	return false
}

func parseRefs(channel, message string) (snowflake.ID, snowflake.ID, bool) {
	c, err1 := snowflake.Parse(channel)
	m, err2 := snowflake.Parse(message)
	return c, m, err1 == nil && err2 == nil && c != 0 && m != 0
}

// finish replaces the member's message (keeping the screenshot, which must
// never be deleted) and removes the mod channel copy. Failures are logged, not
// fatal: the request itself is already resolved.
func (s *Service) finish(ctx context.Context, r rest.Rest, req tectonic.MemberRequest) {
	log := logging.Logger(ctx).With("request", req.RequestID)
	guildID, _ := snowflake.Parse(req.GuildID)

	if req.Status == tectonic.RequestApproved {
		for _, id := range req.UserIDs {
			s.d.Catalog.UserChanged(req.GuildID, id)
		}
	}

	if channel, msg, ok := parseRefs(req.ChannelID, req.MessageID); ok {
		content := s.render(ctx, r, guildID, req)
		_, err := r.UpdateMessage(channel, msg, discord.NewMessageUpdate().WithContent(content).ClearComponents(), rest.WithCtx(ctx))
		if err != nil {
			log.Warn("Failed to edit request message", "err", err)
		}
	} else {
		log.Warn("Request has no Discord message to update")
	}
	if channel, msg, ok := parseRefs(req.ModChannelID, req.ModMessageID); ok {
		if err := r.DeleteMessage(channel, msg, rest.WithCtx(ctx)); err != nil && !notFound(err) {
			log.Warn("Failed to delete mod message", "err", err)
		}
	}
}

func notFound(err error) bool {
	var restErr *rest.Error
	return errors.As(err, &restErr) && restErr.Response != nil && restErr.Response.StatusCode == http.StatusNotFound
}

// render is the member's message for a resolved request.
func (s *Service) render(ctx context.Context, r rest.Rest, guildID snowflake.ID, req tectonic.MemberRequest) string {
	return s.renderWith(ctx, req, s.names(ctx, r, guildID, req.UserIDs))
}

func (s *Service) renderWith(ctx context.Context, req tectonic.MemberRequest, names Names) string {
	k, ok := s.kinds[req.Kind]
	if !ok {
		return str.RequestResolvedUnknown(req.Status)
	}
	switch req.Status {
	case tectonic.RequestApproved:
		return k.Approved(ctx, req, names)
	case tectonic.RequestDenied:
		out := k.Denied(ctx, req, names)
		if req.DenyReason != "" {
			out += "\n" + str.RequestDenyReason(req.DenyReason)
		}
		return out
	default:
		return str.RequestCancelled(k.Label(ctx, req, names))
	}
}

func (s *Service) names(ctx context.Context, r rest.Rest, guildID snowflake.ID, ids []string) Names {
	found, err := members.Fetch(ctx, r, guildID, ids)
	if err != nil {
		logging.Logger(ctx).Warn("Fetching request members failed", "err", err)
	}
	out := Names{}
	for id, m := range found {
		out[id] = m.EffectiveName()
	}
	return out
}

func link(r tectonic.MemberRequest) string {
	if r.MessageID == "" {
		return ""
	}
	return fmt.Sprintf("https://discord.com/channels/%s/%s/%s", r.GuildID, r.ChannelID, r.MessageID)
}

func (s *Service) autocomplete(e *handler.AutocompleteEvent) error {
	ctx := e.Ctx
	guildID := *e.GuildID()
	list, err := s.d.API.ListRequests(ctx, guildID.String(), tectonic.RequestPending, 25)
	if err != nil {
		return err
	}

	var submitters []string
	for _, r := range list {
		submitters = append(submitters, r.SubmitterID)
	}
	names := s.names(ctx, e.Client().Rest, guildID, submitters)

	typed := strings.ToLower(e.Data.Focused().String())
	choices := make([]discord.AutocompleteChoice, 0, 25)
	for _, r := range list {
		label := strconv.FormatInt(r.RequestID, 10)
		if k, ok := s.kinds[r.Kind]; ok {
			label = k.Label(ctx, r, names)
		}
		name := fmt.Sprintf("%s (%s)", label, TimeAgo(time.Since(r.CreatedAt)))
		if typed != "" && !strings.Contains(strings.ToLower(name), typed) {
			continue
		}
		choices = append(choices, discord.AutocompleteChoiceString{Name: truncate(name, 100), Value: strconv.FormatInt(r.RequestID, 10)})
	}
	return e.AutocompleteResult(choices)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// TimeAgo formats a duration like formatTimeAgo in TS.
func TimeAgo(d time.Duration) string {
	mins := int(d.Minutes())
	h, m := mins/60, mins%60
	unit := func(n int, word string) string {
		if n == 1 {
			return "1 " + word
		}
		return fmt.Sprintf("%d %ss", n, word)
	}
	switch {
	case h == 0 && m == 0:
		return "just now"
	case h == 0:
		return unit(m, "minute") + " ago"
	case m == 0:
		return unit(h, "hour") + " ago"
	default:
		return unit(h, "hour") + " and " + unit(m, "minute") + " ago"
	}
}
