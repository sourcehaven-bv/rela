package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Sourcehaven-BV/rela/pkg/localbackend"
	"github.com/Sourcehaven-BV/rela/pkg/relaapp/document"
)

// documentExt is the extension of a rela document.
const documentExt = ".rela"

// addDocumentMenu adds File > New from Template, on a build that has
// documents.
func (m *menuBar) addDocumentMenu(file *application.Menu) {
	if !document.Supported() {
		return
	}
	file.Add("New from Template…").SetAccelerator("CmdOrCtrl+shift+n").OnClick(func(*application.Context) {
		go m.newFromTemplate()
	})
}

// newFromTemplate asks for a template folder and where to save, creates the
// document and opens it.
// coverage-ignore-func: requires Wails dialogs
func (m *menuBar) newFromTemplate() {
	d := m.d
	if d.wails == nil {
		return
	}
	dir, err := d.pickDirectory("Choose a template: a folder with schema.yaml and the other config files", "")
	if err != nil || dir == "" {
		return
	}
	dest, err := d.wails.Dialog.SaveFileWithOptions(&application.SaveFileDialogOptions{
		Title:                "New Rela Document",
		Filename:             filepath.Base(dir) + documentExt,
		CanCreateDirectories: true,
		Filters:              []application.FileFilter{{DisplayName: "Rela document", Pattern: "*" + documentExt}},
	}).PromptForSingleSelection()
	if err != nil || dest == "" {
		return
	}
	if !strings.EqualFold(filepath.Ext(dest), documentExt) {
		dest += documentExt
	}
	if err := localbackend.NewDocument(context.Background(), dir, dest); err != nil {
		d.errorDialog("Could not create the document", err.Error())
		return
	}
	if errMsg := d.LoadProject(dest); errMsg != "" {
		d.errorDialog("Failed to open the document", errMsg)
		return
	}
	d.reloadWindow()
}

// databaseAction is one import or export against a project's database, named
// by the path it was opened from.
type databaseAction func(ctx context.Context, opened, dir string) (summary string, err error)

// withProjectReleased runs op on dir with the active project closed, then
// opens it again. The database admits one handle at a time, so the
// project must let go of it first; reopening also picks up what op changed.
func (m *menuBar) withProjectReleased(op databaseAction, dir string) (string, error) {
	d := m.d
	d.mu.RLock()
	active := d.active
	d.mu.RUnlock()
	if active == nil {
		return "", errors.New("no project is open")
	}
	opened := active.Opened()
	d.releaseLoadedProject()
	summary, opErr := op(context.Background(), opened, dir)
	if errMsg := d.loadProject(opened, false); errMsg != "" {
		opErr = errors.Join(opErr, fmt.Errorf("reopening the project failed: %s", errMsg))
	}
	return summary, opErr
}

// addDatabaseMenu adds the import and export items for the project
// database, on a build that has one.
func (m *menuBar) addDatabaseMenu(fileMenu *application.Menu) {
	if !document.Supported() {
		return
	}
	sub := fileMenu.AddSubmenu("Project Database")
	sub.Add("Import Config from Folder...").OnClick(m.databaseMenuAction(
		"Import Config", "Choose the folder holding schema.yaml and the other config files", localbackend.ImportConfig))
	sub.Add("Export Config to Folder...").OnClick(m.databaseMenuAction(
		"Export Config", "Choose an empty folder for the config files", localbackend.ExportConfig))
	sub.AddSeparator()
	sub.Add("Import Markdown Data from Folder...").OnClick(m.databaseMenuAction(
		"Import Data", "Choose the markdown project to import entities, relations and attachments from",
		localbackend.ImportData))
	sub.Add("Export Data as Markdown to Folder...").OnClick(m.databaseMenuAction(
		"Export Data", "Choose a folder without entities/, relations/ or attachments/", localbackend.ExportData))
	fileMenu.AddSeparator()
}

// databaseMenuAction confirms which project the action applies to, asks for
// a folder, runs op on it and reports the outcome in a dialog.
//
// The menu is application-wide and acts on the most recently opened project,
// which need not be the focused window's; the confirmation names it so the
// user cannot replace another project's config by accident.
// coverage-ignore-func: menu callback - requires Wails runtime
func (m *menuBar) databaseMenuAction(title, prompt string, op databaseAction) func(*application.Context) {
	d := m.d
	return func(*application.Context) {
		d.mu.RLock()
		active := d.active
		d.mu.RUnlock()
		if d.wails == nil {
			return
		}
		if active == nil {
			d.errorDialog(title, "Open a project first.")
			return
		}
		confirm := d.wails.Dialog.Question().SetTitle(title).
			SetMessage(fmt.Sprintf("This applies to %s (%s).", active.Name(), active.Opened()))
		confirm.AddButton("Continue").SetAsDefault().OnClick(func() {
			go m.runDatabaseAction(title, prompt, op)
		})
		confirm.AddButton("Cancel").SetAsCancel()
		confirm.Show()
	}
}

// runDatabaseAction is the part of a database menu action after the user
// confirmed the project.
// coverage-ignore-func: menu callback - requires Wails runtime
func (m *menuBar) runDatabaseAction(title, prompt string, op databaseAction) {
	d := m.d
	dir, err := d.wails.Dialog.OpenFileWithOptions(&application.OpenFileDialogOptions{
		Title:                prompt,
		CanChooseDirectories: true,
		CanCreateDirectories: true,
	}).PromptForSingleSelection()
	if err != nil || dir == "" {
		return
	}
	summary, err := m.withProjectReleased(op, dir)
	d.reloadWindow()
	if err != nil {
		d.errorDialog(title+" failed", strings.TrimSpace(err.Error()))
		return
	}
	d.wails.Dialog.Info().SetTitle(title).SetMessage(summary).Show()
}
