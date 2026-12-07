package httpapi

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/Sourcehaven-BV/rela/internal/principal"
)

func testJob(id string) *commandJob {
	return &commandJob{id: id, owner: principal.Principal{User: "alice"}, cancel: func() {}}
}

// A read with after returns only the lines that came next, and Next names
// the after of the following read.
func TestCommandJob_ViewPagesOutput(t *testing.T) {
	j := testJob("a")
	for i := range 3 {
		j.add(CommandMessage{Type: "output", Text: strconv.Itoa(i)})
	}
	v := j.view(0)
	if len(v.Lines) != 3 || v.Next != 3 || v.Dropped != 0 {
		t.Fatalf("view(0) = %+v", v)
	}
	j.add(CommandMessage{Type: "output", Text: "3"})
	v = j.view(v.Next)
	if len(v.Lines) != 1 || v.Lines[0] != "3" || v.Dropped != 3 || v.Next != 4 {
		t.Fatalf("view(3) = %+v", v)
	}
	if v = j.view(99); len(v.Lines) != 0 || v.Next != 4 {
		t.Fatalf("view past the end = %+v", v)
	}
}

// Kept jobs are bounded per identity: the oldest finished job of the owner
// goes first, and a full set of running jobs refuses the next.
func TestCommandJobs_KeptJobsAreBounded(t *testing.T) {
	js := newCommandJobs(nil)
	t0 := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	js.now = func() time.Time { return t0 }
	for i := range jobMaxKeptPerOwner {
		j := testJob(fmt.Sprint("f", i))
		if err := js.add(j); err != nil {
			t.Fatal(err)
		}
		j.finish(true, t0.Add(time.Duration(i)*time.Second))
	}
	if err := js.add(testJob("new")); err != nil {
		t.Fatal(err)
	}
	if js.get("f0", principal.Principal{User: "alice"}) != nil {
		t.Fatal("the oldest finished job was kept")
	}
	if js.get("f1", principal.Principal{User: "alice"}) == nil || js.get("new", principal.Principal{User: "alice"}) == nil {
		t.Fatal("a newer job was dropped")
	}
	if js.get("new", principal.Principal{User: "bob"}) != nil {
		t.Fatal("another identity reads the job")
	}
	js.now = func() time.Time { return t0.Add(jobKeep + time.Hour) }
	if js.get("f1", principal.Principal{User: "alice"}) != nil {
		t.Fatal("a finished job past jobKeep is still kept")
	}
}

// Stopping the jobs cancels their context and refuses new jobs.
func TestCommandJobs_StopEndsJobs(t *testing.T) {
	js := newCommandJobs(nil)
	ctx, cancel := js.runContext()
	defer cancel()
	if dl, ok := ctx.Deadline(); !ok || time.Until(dl) > jobMaxDuration {
		t.Fatalf("job deadline = %v %v, want within jobMaxDuration", dl, ok)
	}
	js.stop()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("stop did not end the job context")
	}
	if err := js.add(testJob("x")); err == nil {
		t.Fatal("a job started after stop")
	}
}
