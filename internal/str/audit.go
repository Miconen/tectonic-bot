package str

import (
	"fmt"
	"strings"
)

// Audit lines go to the log channel after a destructive moderator action.
// They read as "<@moderator> removed ...".

func Audit(actorID, line string) string {
	return fmt.Sprintf("%s <@%s> %s", Trash, actorID, line)
}

// AuditCut ends an audit line that was too long for one message.
const AuditCut = "… and more, see the attached file."

func AuditRecordRemoved(recordID int, label string) string {
	return fmt.Sprintf("removed record `#%d` (%s).", recordID, label)
}

func AuditTeammateRemoved(user string, recordID int, label string) string {
	return fmt.Sprintf("removed %s from record `#%d` (%s), which deleted the record.", user, recordID, label)
}

func AuditAllRecordsRemoved(user string, labels []string) string {
	return fmt.Sprintf("removed all PB records of %s (%d):\n%s", user, len(labels), bullets(labels))
}

func AuditRSNRemoved(rsn, user string) string {
	return fmt.Sprintf("unlinked RSN **%s** from %s.", rsn, user)
}

func AuditAchievementRemoved(name, user string) string {
	return fmt.Sprintf("removed achievement **%s** from %s.", name, user)
}

func AuditCARemoved(name, user string) string {
	return fmt.Sprintf("removed combat achievement **%s** from %s.", name, user)
}

func AuditEventRemoved(name string) string {
	return fmt.Sprintf("deleted event **%s**.", name)
}

func AuditRankDeleted(name string) string {
	return fmt.Sprintf("deleted rank tier **%s**.", name)
}

func AuditPointsTaken(amount int, who string) string {
	return fmt.Sprintf("took **%d** points from %s.", amount, who)
}

func bullets(lines []string) string {
	var b strings.Builder
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("- " + l)
	}
	return b.String()
}
