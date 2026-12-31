package audit

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Miconen/tectonic-bot/internal/str"
)

func TestFitLeavesShortContent(t *testing.T) {
	if got := fit("short"); got != "short" {
		t.Fatalf("fit changed short content: %q", got)
	}
}

func TestFitCutsAtLineBreak(t *testing.T) {
	line := "- `#123` Theatre of Blood | 4-man - 14:18.00 🗑️"
	content := "removed all PB records:\n" + strings.Repeat(line+"\n", 80)
	got := fit(content)
	if len(got) > maxContent {
		t.Fatalf("fit gave %d bytes, limit %d", len(got), maxContent)
	}
	if !utf8.ValidString(got) {
		t.Fatal("fit split a character")
	}
	if !strings.HasSuffix(got, "\n"+str.AuditCut) {
		t.Fatalf("cut content doesn't end with the notice: %q", got[len(got)-60:])
	}
	if !strings.HasSuffix(strings.TrimSuffix(got, "\n"+str.AuditCut), line) {
		t.Fatal("fit cut in the middle of a line")
	}
}
