package str

import "fmt"

const (
	RequestNotFound  = "Couldn't find this request. Requests posted before the bot kept them in the API were lost: ask the member to submit it again, or handle points manually."
	ScreenshotFailed = "Couldn't read the screenshot. Please try uploading it again."
)

func RequestApproved(link string) string {
	return fmt.Sprintf("%s Request approved. [Jump to message](%s)", Check, link)
}

func RequestDenied(link string) string {
	return fmt.Sprintf("%s Request denied. [Jump to message](%s)", Cross, link)
}

func RequestApproveFailed(reason string) string {
	return fmt.Sprintf("%s Failed to approve request:\n%s", Cross, reason)
}

// RequestAlreadyResolved: another moderator, or the website, got there first.
func RequestAlreadyResolved(status, link string) string {
	out := Cross + " This request was already handled"
	if status != "" {
		out += " (" + status + ")"
	}
	out += "."
	if link != "" {
		out += fmt.Sprintf(" [Jump to message](%s)", link)
	}
	return out
}

func RequestRolesFailed(reason string) string {
	return fmt.Sprintf("Couldn't update rank roles: %s", reason)
}

func RequestDenyReason(reason string) string {
	return "**Reason:** " + reason
}

// RequestCancelled replaces the message of a request cancelled because a
// member on it left the server.
func RequestCancelled(label string) string {
	return fmt.Sprintf("# Request Cancelled\n-# %s\n\n%s A member on this request left the server.", label, Cross)
}

// RequestResolvedUnknown is shown for a kind of request this bot doesn't know.
func RequestResolvedUnknown(status string) string {
	return fmt.Sprintf("# Request %s", DisplayName(status))
}

// PreviewHeader starts the "If approved:" block of a request.
const PreviewHeader = "**If approved:**"

func PreviewUnknown(userID string) string { return "<@" + userID + ">" }

func PreviewLine(userID string, oldPoints int, oldIcon string, newPoints int, newIcon string) string {
	return fmt.Sprintf("<@%s> (%d %s → %d %s)", userID, oldPoints, oldIcon, newPoints, newIcon)
}

func PreviewRankChange(up bool, icon, rankName string) string {
	dir := "Ranks down"
	if up {
		dir = "Ranks up"
	}
	return fmt.Sprintf(" %s to %s %s", dir, icon, rankName)
}

func NotActivatedPlayers(names []string) string {
	out := "Command failed: "
	for _, n := range names {
		out += fmt.Sprintf("%s **%s** is not activated.\n", Cross, n)
	}
	return out
}
