package autocascade_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/Sourcehaven-BV/rela/internal/autocascade"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/flowcfg/triggers"
)

// fakeRecipients answers each hop path's first relation with a fixed list,
// and Rows with a fixed list per id.
type fakeRecipients struct {
	byRelation map[string][]string
	rows       map[string][]entity.Ref
}

func (f fakeRecipients) Recipients(
	_ context.Context, _ entity.Ref, hops []triggers.NotifyHop, _ string,
) ([]string, error) {
	return f.byRelation[hops[0].Relation], nil
}

func (f fakeRecipients) Rows(_ context.Context, id string) ([]entity.Ref, error) {
	return f.rows[id], nil
}

func notifyRunner(t *testing.T, rec autocascade.RecipientFinder) (*autocascade.Runner, *[]autocascade.PileRequest) {
	t.Helper()
	var got []autocascade.PileRequest
	pusher := autocascade.PilePushFunc(func(_ context.Context, req autocascade.PileRequest) error {
		got = append(got, req)
		return nil
	})
	r, err := autocascade.New(autocascade.Deps{Engine: triggers.NewEngine(nil), Piles: pusher, Recipients: rec})
	if err != nil {
		t.Fatal(err)
	}
	return r, &got
}

func TestRunner_NotifyUnionsSources(t *testing.T) {
	t.Parallel()
	r, got := notifyRunner(t, fakeRecipients{byRelation: map[string][]string{
		"responsible-for": {"P-1", "P-2"},
		"watched-by":      {"P-2", "P-3"},
	}})
	task := &entity.Entity{ID: "TASK-1", Type: "task"}
	r.Notify(context.Background(), task, &triggers.Result{Notifications: []triggers.NotificationToSend{{
		Pile: "notifications", Reason: "commented", AutomationName: "commented",
		Recipients: []triggers.RecipientSource{
			{Hops: []triggers.NotifyHop{{Relation: "responsible-for", Incoming: true}}},
			{Hops: []triggers.NotifyHop{{Relation: "watched-by"}}},
			{Owners: []string{"P-3", "P-4"}},
		},
	}}})
	var owners []string
	for _, req := range *got {
		owners = append(owners, req.Owner)
		if req.Ref != task.Ref() || req.Key != "notifications" || req.Reason != "commented" || !req.SkipSelf {
			t.Errorf("push = %+v, want the task on notifications with SkipSelf", req)
		}
	}
	if want := []string{"P-1", "P-2", "P-3", "P-4"}; !reflect.DeepEqual(owners, want) {
		t.Fatalf("owners = %v, want %v once each", owners, want)
	}
}

func TestRunner_NotifyCapsTheUnion(t *testing.T) {
	t.Parallel()
	var a, b []string
	for i := range 150 {
		a = append(a, fmt.Sprintf("A-%d", i))
		b = append(b, fmt.Sprintf("B-%d", i))
	}
	r, got := notifyRunner(t, nil)
	r.Notify(context.Background(), &entity.Entity{ID: "TASK-1", Type: "task"}, &triggers.Result{
		Notifications: []triggers.NotificationToSend{{Pile: "n", Recipients: []triggers.RecipientSource{
			{Owners: a}, {Owners: b},
		}}},
	})
	if len(*got) != 200 {
		t.Fatalf("pushes = %d, want the union cut at 200", len(*got))
	}
}

func TestRunner_NotifyAboutTarget(t *testing.T) {
	t.Parallel()
	rows := []entity.Ref{{ID: "PAGE-1", Face: "draft"}, {ID: "PAGE-1", Face: "published"}}
	r, got := notifyRunner(t, fakeRecipients{rows: map[string][]entity.Ref{"PAGE-1": rows}})
	person := &entity.Entity{ID: "P-1", Type: "person"}
	r.Notify(context.Background(), person, &triggers.Result{Notifications: []triggers.NotificationToSend{{
		Pile: "notifications", Reason: "assigned", AboutID: "PAGE-1",
		Recipients: []triggers.RecipientSource{{Owners: []string{"P-1"}}},
	}}})
	if len(*got) != 2 || (*got)[0].Ref != rows[0] || (*got)[1].Ref != rows[1] || (*got)[0].Owner != "P-1" {
		t.Fatalf("pushes = %+v, want every row of PAGE-1 on P-1's pile", *got)
	}

	r, got = notifyRunner(t, fakeRecipients{})
	r.Notify(context.Background(), person, &triggers.Result{Notifications: []triggers.NotificationToSend{{
		Pile: "n", AboutID: "GONE-1", Recipients: []triggers.RecipientSource{{Owners: []string{"P-1"}}},
	}}})
	if len(*got) != 0 {
		t.Fatalf("pushes = %+v, want none for an entity with no rows", *got)
	}

	r, got = notifyRunner(t, nil)
	r.Notify(context.Background(), person, &triggers.Result{Notifications: []triggers.NotificationToSend{{
		Pile: "n", AboutID: "PAGE-1", Recipients: []triggers.RecipientSource{{Owners: []string{"P-1"}}},
	}}})
	if len(*got) != 0 {
		t.Fatalf("pushes = %+v, want none without a recipient finder", *got)
	}
}
