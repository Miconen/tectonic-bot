package tectonic

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// Member requests (tectonic-api#114): PB, split, CA and achievement
// submissions waiting for a moderator. The API holds them, so they survive
// restarts and can be resolved from the website too.

const (
	RequestKindPB          = "pb"
	RequestKindSplit       = "split"
	RequestKindCA          = "ca"
	RequestKindAchievement = "achievement"

	RequestPending   = "pending"
	RequestApproved  = "approved"
	RequestDenied    = "denied"
	RequestCancelled = "cancelled" // a member on it left the guild
)

// NewMemberRequest is a member's submission. The API works out its points.
type NewMemberRequest struct {
	Kind            string   `json:"kind"`
	UserIDs         []string `json:"user_ids"` // the submitter first
	BossName        string   `json:"boss_name,omitempty"`
	Value           int      `json:"value,omitempty"`
	PointSource     string   `json:"point_source,omitempty"`
	CAName          string   `json:"ca_name,omitempty"`
	AchievementName string   `json:"achievement_name,omitempty"`
}

// RequestMessage is where a request was posted on Discord. Only the fields
// set are sent.
type RequestMessage struct {
	ChannelID     string `json:"channel_id,omitempty"`
	MessageID     string `json:"message_id,omitempty"`
	ScreenshotURL string `json:"screenshot_url,omitempty"`
	ModChannelID  string `json:"mod_channel_id,omitempty"`
	ModMessageID  string `json:"mod_message_id,omitempty"`
}

type RequestMember struct {
	UserID  string `json:"user_id"`
	Points  *int   `json:"points"` // nil: no longer a member
	Awarded bool   `json:"awarded"`
}

// RequestOutcome is what approving did.
type RequestOutcome struct {
	Record      *RecordResponse  `json:"record"`
	PointsGiven []PointsResponse `json:"points_given"`
}

type MemberRequest struct {
	RequestID       int64    `json:"request_id"`
	GuildID         string   `json:"guild_id"`
	Kind            string   `json:"kind"`
	Status          string   `json:"status"`
	SubmitterID     string   `json:"submitter_id"`
	UserIDs         []string `json:"user_ids"`
	Points          int      `json:"points"`
	PointSource     string   `json:"point_source"`
	BossName        string   `json:"boss_name"`
	Value           int      `json:"value"`
	CAName          string   `json:"ca_name"`
	AchievementName string   `json:"achievement_name"`

	ChannelID     string `json:"channel_id"`
	MessageID     string `json:"message_id"`
	ScreenshotURL string `json:"screenshot_url"`
	ModChannelID  string `json:"mod_channel_id"`
	ModMessageID  string `json:"mod_message_id"`

	CreatedAt      time.Time       `json:"created_at"`
	ResolvedAt     *time.Time      `json:"resolved_at"`
	ResolvedByID   string          `json:"resolved_by_id"`
	ResolvedByName string          `json:"resolved_by_name"`
	DenyReason     string          `json:"deny_reason"`
	Outcome        *RequestOutcome `json:"outcome"`

	Members []RequestMember `json:"members"`
}

func (c *Client) CreateRequest(ctx context.Context, guildID string, r NewMemberRequest) (MemberRequest, error) {
	var out MemberRequest
	_, err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("guilds/%s/requests", guildID), r, &out)
	return out, err
}

// ListRequests lists a guild's requests with the given status (pending,
// approved, denied, cancelled or all): pending oldest first, others newest
// first.
func (c *Client) ListRequests(ctx context.Context, guildID, status string, limit int) ([]MemberRequest, error) {
	return call[[]MemberRequest](ctx, c, http.MethodGet, fmt.Sprintf("guilds/%s/requests?status=%s&limit=%d", guildID, status, limit))
}

func (c *Client) GetRequest(ctx context.Context, guildID string, id int64) (MemberRequest, error) {
	return call[MemberRequest](ctx, c, http.MethodGet, fmt.Sprintf("guilds/%s/requests/%d", guildID, id))
}

func (c *Client) SetRequestMessage(ctx context.Context, guildID string, id int64, m RequestMessage) (MemberRequest, error) {
	var out MemberRequest
	_, err := c.doJSON(ctx, http.MethodPatch, fmt.Sprintf("guilds/%s/requests/%d/message", guildID, id), m, &out)
	return out, err
}

// ApproveRequest does the request's write. A request already resolved is
// CodeRequestResolved.
func (c *Client) ApproveRequest(ctx context.Context, guildID string, id int64) (MemberRequest, error) {
	var out MemberRequest
	_, err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("guilds/%s/requests/%d/approve", guildID, id), struct{}{}, &out)
	return out, err
}

func (c *Client) DenyRequest(ctx context.Context, guildID string, id int64, reason string) (MemberRequest, error) {
	var out MemberRequest
	body := struct {
		Reason string `json:"reason,omitempty"`
	}{reason}
	_, err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("guilds/%s/requests/%d/deny", guildID, id), body, &out)
	return out, err
}
