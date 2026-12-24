package dataentryconfig

import "maps"

// The methods in this file are what pkg/uihost/uiconf reads through its
// Source interface, so a web UI outside rela sees these parts of the file
// and not the whole Config.

// AppSection is the `app:` block.
func (c *Config) AppSection() AppConfig { return c.App }

// AccountSection is the `account:` block. Nil: when the file has none.
func (p *PersonalConfig) AccountSection() *AccountConfig { return p.Account }

// PaletteSection is the `palette:` block. Nil: when the file has none.
func (b *Branding) PaletteSection() *PaletteConfig { return b.Palette }

// UISection is the raw `ui.<name>:` block when name is the UI this build
// links, whose validator checked it; zero otherwise.
func (c *Config) UISection(name string) UISection { return uiSectionFor(linkedUI.Load(), c, name) }

// FormEntityType is the entity type the named form creates, and whether the
// form exists.
func (c *Config) FormEntityType(name string) (entityType string, ok bool) {
	f, ok := c.Forms[name]
	return f.EntityType, ok
}

// ListAssign is the entity type of the named list, whether it has an
// `assign:` block, and whether the list exists.
func (c *Config) ListAssign(name string) (entityType string, hasAssign, ok bool) {
	l, ok := c.Lists[name]
	return l.EntityType, l.Assign != nil, ok
}

// ViewEntityType is the entity type of configured view id of kind ("list",
// "kanban", "dashboard" or "gantt"), and whether it exists. A dashboard
// and a gantt have no single entity type: theirs is "".
func (c *Config) ViewEntityType(kind, id string) (string, bool) {
	switch kind {
	case "list":
		l, ok := c.Lists[id]
		return l.EntityType, ok
	case "kanban":
		k, ok := c.Kanbans[id]
		return k.EntityType, ok
	case "dashboard":
		_, ok := c.Dashboards[id]
		return "", ok
	case "gantt":
		_, ok := c.Gantts[id]
		return "", ok
	}
	return "", false
}

// ActionKeys maps each action id to its keyboard key; an action without a
// key maps to "".
func (o *Operations) ActionKeys() map[string]string {
	out := make(map[string]string, len(o.Actions))
	for id, a := range maps.All(o.Actions) {
		out[id] = a.Key
	}
	return out
}
