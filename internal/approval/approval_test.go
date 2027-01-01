package approval

import (
	"context"
	"testing"
	"time"

	"github.com/Miconen/tectonic-bot/internal/deps"
	"github.com/Miconen/tectonic-bot/internal/str"
	"github.com/Miconen/tectonic-bot/internal/tectonic"
)

func TestTimeAgo(t *testing.T) {
	cases := map[time.Duration]string{
		10 * time.Second:           "just now",
		time.Minute:                "1 minute ago",
		5 * time.Minute:            "5 minutes ago",
		time.Hour:                  "1 hour ago",
		2*time.Hour + time.Minute:  "2 hours and 1 minute ago",
		time.Hour + 30*time.Minute: "1 hour and 30 minutes ago",
	}
	for d, want := range cases {
		if got := TimeAgo(d); got != want {
			t.Errorf("TimeAgo(%v) = %q, want %q", d, got, want)
		}
	}
}

// fakeKind renders a fixed text per outcome, naming the submitter.
type fakeKind struct{}

func (fakeKind) Label(_ context.Context, r tectonic.MemberRequest, n Names) string {
	return "label " + n.Of(r.SubmitterID)
}
func (fakeKind) Approved(_ context.Context, r tectonic.MemberRequest, n Names) string {
	return "approved " + n.Of(r.SubmitterID)
}
func (fakeKind) Denied(_ context.Context, r tectonic.MemberRequest, n Names) string {
	return "denied " + n.Of(r.SubmitterID)
}

func TestRender(t *testing.T) {
	s := New(deps.Deps{})
	s.Handle("fake", fakeKind{})
	names := Names{"1": "Alice"}
	ctx := context.Background()

	cases := []struct {
		req  tectonic.MemberRequest
		want string
	}{
		{tectonic.MemberRequest{Kind: "fake", Status: "approved", SubmitterID: "1"}, "approved Alice"},
		{tectonic.MemberRequest{Kind: "fake", Status: "denied", SubmitterID: "2"}, "denied <@2>"},
		{tectonic.MemberRequest{Kind: "fake", Status: "denied", SubmitterID: "1", DenyReason: "Cropped"}, "denied Alice\n**Reason:** Cropped"},
		{tectonic.MemberRequest{Kind: "fake", Status: "cancelled", SubmitterID: "1"}, str.RequestCancelled("label Alice")},
		{tectonic.MemberRequest{Kind: "unknown", Status: "approved"}, str.RequestResolvedUnknown("approved")},
	}
	for _, c := range cases {
		if got := s.renderWith(ctx, c.req, names); got != c.want {
			t.Errorf("%s/%s: got %q, want %q", c.req.Kind, c.req.Status, got, c.want)
		}
	}
}
