package ranks

import (
	"context"
	"slices"
	"testing"

	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"
)

type fakeRoles struct{ added, removed []snowflake.ID }

func (f *fakeRoles) AddMemberRole(_, _, roleID snowflake.ID, _ ...rest.RequestOpt) error {
	f.added = append(f.added, roleID)
	return nil
}

func (f *fakeRoles) RemoveMemberRole(_, _, roleID snowflake.ID, _ ...rest.RequestOpt) error {
	f.removed = append(f.removed, roleID)
	return nil
}

func TestReconcile(t *testing.T) {
	ranks := []Rank{
		{Name: "jade", MinPoints: 0, RoleID: ptr("100")},
		{Name: "red_topaz", MinPoints: 50, RoleID: ptr("200")},
		{Name: "sapphire", MinPoints: 100}, // no role
	}
	const other = 999 // not a rank role: never touched

	cases := []struct {
		name    string
		roles   []snowflake.ID
		points  int
		changed bool
		added   []snowflake.ID
		removed []snowflake.ID
	}{
		{"already right", []snowflake.ID{100, other}, 10, false, nil, nil},
		{"ranked up", []snowflake.ID{100, other}, 60, true, []snowflake.ID{200}, []snowflake.ID{100}},
		{"missing role", []snowflake.ID{other}, 60, true, []snowflake.ID{200}, nil},
		{"two rank roles", []snowflake.ID{100, 200}, 60, true, []snowflake.ID{200}, []snowflake.ID{100, 200}},
		{"tier without a role drops the old one", []snowflake.ID{200}, 150, true, nil, []snowflake.ID{200}},
		{"tier without a role, none held", []snowflake.ID{other}, 150, false, nil, nil},
		{"below every tier", nil, -5, false, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fakeRoles{}
			changed, err := Reconcile(context.Background(), f, 1, Member{ID: 2, RoleIDs: c.roles}, ranks, c.points)
			if err != nil || changed != c.changed || !slices.Equal(f.added, c.added) || !slices.Equal(f.removed, c.removed) {
				t.Fatalf("changed %v err %v added %v removed %v", changed, err, f.added, f.removed)
			}
		})
	}
}
