package localproject

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Sourcehaven-BV/rela/internal/appbuild"
	"github.com/Sourcehaven-BV/rela/internal/desktopnotify"
	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/script"
)

// Notices are evaluated as the desktop principal under a real ACL: a row
// that principal may not read gives no notice and is not counted in the
// badge.
func TestRunNotifier_HiddenRowGivesNoNotice(t *testing.T) {
	cases := []struct {
		name      string
		reads     string
		wantBadge int
		wantSent  int
	}{
		{name: "readable", reads: "[taak]", wantBadge: 2, wantSent: 1},
		{name: "hidden", reads: "[]", wantBadge: 0, wantSent: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RELA_DATAENTRY_USER", "alice")
			root := t.TempDir()
			writeTestFile(t, root, "schema.yaml", notifySchema)
			writeTestFile(t, root, "desktop.yaml", notifyYAML)
			writeTestFile(t, root, "acl.yaml",
				"roles:\n  reader:\n    read: "+tc.reads+"\nassignments:\n  alice: reader\n")
			fsys, paths, err := discoverProject(root)
			require.NoError(t, err)
			svc, err := appbuild.New(appbuild.Config{FS: fsys, Paths: paths, Audit: desktopAudit, ScriptEngine: script.NewEngine()},
				appbuild.WithBackgroundAutomationJobs())
			require.NoError(t, err)
			t.Cleanup(func() { _ = svc.Close() })
			p := &Project{opened: root, fsys: fsys, paths: paths, svc: svc}
			ctx := context.Background()
			create := func(id string) {
				e := &entity.Entity{ID: id, Type: "taak", Properties: map[string]any{"title": id, "status": "open"}}
				require.NoError(t, svc.Store().CreateEntity(ctx, e))
			}
			create("TAAK-1")

			rec := &recorder{badgeSet: make(chan int, 16)}
			runCtx, cancel := context.WithCancel(ctx)
			done := make(chan error, 1)
			go func() {
				done <- p.RunNotifier(runCtx,
					func(m desktopnotify.Match) { rec.deliver("", m) },
					func(n int) { rec.setBadge("", n) })
			}()
			waitBadge(t, rec)
			create("TAAK-2")
			require.Equal(t, tc.wantBadge, waitBadge(t, rec))
			sent, _ := rec.snapshot()
			require.Len(t, sent, tc.wantSent)
			cancel()
			require.NoError(t, <-done)
		})
	}
}
