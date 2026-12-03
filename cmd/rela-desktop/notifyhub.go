package main

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/dock"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/Sourcehaven-BV/rela/pkg/relaapp"
)

// Native notifications and the Dock badge. Rela evaluates each project's
// desktop.yaml ([relaapp.LocalProject.Notices]); the hub delivers what it
// reports. The Dock has one badge for the whole app, so it shows the sum
// over open projects.

// notifyHub is the app-wide side: the OS services, and the badge counts of
// every open project.
type notifyHub struct {
	notes *notifications.NotificationService
	dock  *dock.DockService

	authOnce sync.Once
	allowed  bool

	mu     sync.Mutex
	counts map[string]int
	shown  int
}

func newNotifyHub() *notifyHub {
	return &notifyHub{
		notes:  notifications.New(),
		dock:   dock.New(),
		counts: map[string]int{},
	}
}

// services are registered with the application at startup.
func (h *notifyHub) services() []application.Service {
	return []application.Service{application.NewService(h.notes), application.NewService(h.dock)}
}

// deliver shows one notification. The first one asks the user for
// permission; a refusal or an unbundled binary turns delivery off quietly.
// coverage-ignore-func: requires the OS notification center
func (h *notifyHub) deliver(projectID string, m relaapp.Notice) {
	h.authOnce.Do(func() {
		ok, err := h.notes.RequestNotificationAuthorization()
		if err != nil {
			slog.Info("desktop notifications unavailable", "error", err)
		}
		h.allowed = ok && err == nil
	})
	if !h.allowed {
		return
	}
	err := h.notes.SendNotification(notifications.NotificationOptions{
		ID:    projectID + "/" + m.Rule + "/" + m.EntityID,
		Title: m.Title,
		Body:  m.Body,
		Data:  map[string]any{"project": projectID, "type": m.EntityType, "id": m.EntityID},
	})
	if err != nil {
		slog.Warn("could not send notification", "error", err)
	}
}

// setBadge records one project's count and shows the total on the Dock.
// coverage-ignore-func: requires the Dock
func (h *notifyHub) setBadge(projectID string, count int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if count > 0 {
		h.counts[projectID] = count
	} else {
		delete(h.counts, projectID)
	}
	total := 0
	for _, c := range h.counts {
		total += c
	}
	if total == h.shown {
		return
	}
	h.shown = total
	var err error
	if total == 0 {
		err = h.dock.RemoveBadge()
	} else {
		err = h.dock.SetBadge(strconv.Itoa(total))
	}
	if err != nil {
		slog.Debug("could not update the Dock badge", "error", err)
	}
}

// notificationTarget is the project and entity page a clicked notification
// opens.
func notificationTarget(data map[string]any) (projectID, path string, ok bool) {
	projectID, _ = data["project"].(string)
	typ, _ := data["type"].(string)
	id, _ := data["id"].(string)
	if projectID == "" || typ == "" || id == "" {
		return "", "", false
	}
	return projectID, "/entity/" + url.PathEscape(typ) + "/" + url.PathEscape(id), true
}

// onNotificationClicked opens the entity a notification is about: in the
// main window when it shows that project and is open, else in a window of
// its own.
// coverage-ignore-func: requires the OS notification center
func (d *Desktop) onNotificationClicked(result notifications.NotificationResult) {
	if result.Error != nil {
		return
	}
	projectID, path, ok := notificationTarget(result.Response.UserInfo)
	if !ok {
		return
	}
	if active := d.registry.activeProject(); active != nil && active.id == projectID {
		if win := d.main.live(d.wails); win != nil {
			win.Show()
			win.Focus()
			win.ExecJS(shellCommandJS(shellCommand{Command: "navigate", Arg: path}))
			return
		}
	}
	if errMsg := d.OpenWindow(path, "", projectPrefix+projectID+"/"); errMsg != "" {
		slog.Warn("could not open notification target", "error", errMsg)
	}
}

// projectSink delivers one project's notices to the hub.
type projectSink struct {
	hub *notifyHub
	id  string
}

// Notify shows one notice.
func (s projectSink) Notify(n relaapp.Notice) { s.hub.deliver(s.id, n) }

// Badge records the project's count.
func (s projectSink) Badge(count int) { s.hub.setBadge(s.id, count) }

// noticeSource evaluates a project's notification rules until it closes.
type noticeSource interface {
	Notices(ctx context.Context, sink relaapp.NoticeSink) error
}

// startNotices runs the project's notification rules until it closes. A nil
// hub runs nothing.
func (h *notifyHub) startNotices(id string, src noticeSource) {
	if h == nil {
		return
	}
	sink := projectSink{hub: h, id: id}
	go func() {
		if err := src.Notices(context.Background(), sink); err != nil && !errors.Is(err, relaapp.ErrClosed) {
			slog.Warn("desktop notifications disabled", "project", id, "error", err)
		}
	}()
}
