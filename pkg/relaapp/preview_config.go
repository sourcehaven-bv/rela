package relaapp

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"gopkg.in/yaml.v3"
)

// PreviewYAML keeps the declarative parts of a project. Decode first so
// aliases, comments and merged keys cannot carry discarded configuration.
func PreviewYAML(name string, data []byte) ([]byte, error) {
	var root map[string]any
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, err
	}
	if root == nil {
		return nil, errors.New("empty preview configuration")
	}
	if name == "app.yaml" {
		for key := range root {
			switch key {
			case "version", "app", "ui", "queries", "palette", "styles", "forms", "entity_views", "views", "lists", "calendars", "kanbans", "dashboard", "dashboards", "gantts", "pages", "piles", "spaces", "next_action_surfaces", "next_action_bands", "next_actions", "channels", "relation_toggles", "navigation", "menu", "charts", "reports", "filters", "search":
			default:
				delete(root, key)
			}
		}
	}
	delete(root, "transforms")
	delete(root, "webhooks")
	delete(root, "commands")
	delete(root, "actions")
	delete(root, "schedules")
	delete(root, "flows")
	delete(root, "realtime")
	clean, err := strip(root)
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(clean)
}

func strip(v any) (any, error) {
	switch m := v.(type) {
	case map[any]any:
		return nil, errors.New("preview mapping keys must be strings")
	case map[string]any:
		for k, x := range m {
			switch strings.ToLower(k) {
			case "attachments", "scan_cmd", "export_render", "lua_file", "script", "command", "webhook", "password", "secret", "api_key", "access_token", "client_secret", "authorization", "token", "lua", "transform":
				delete(m, k)
			default:
				clean, err := strip(x)
				if err != nil {
					return nil, err
				}
				m[k] = clean
			}
		}
	case []any:
		out := m[:0]
		for _, x := range m {
			if entry, ok := x.(map[string]any); ok && (entry["lua_file"] != nil || entry["action"] != nil || entry["document"] != nil || entry["command"] != nil) {
				continue
			}
			clean, err := strip(x)
			if err != nil {
				return nil, err
			}
			out = append(out, clean)
		}
		return out, nil
	}
	return v, nil
}

// PreviewIncludes lists explicitly named schema fragments. Preview projects carry
// only these YAML files, app.yaml and synthetic Markdown data.
func PreviewIncludes(data []byte) ([]string, error) {
	var s struct {
		Includes []string `yaml:"includes"`
	}
	if err := yaml.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	for _, name := range s.Includes {
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || !strings.HasSuffix(name, ".yaml") || !strings.Contains(name, "/") || strings.HasPrefix(name, ".") {
			return nil, fmt.Errorf("unsafe preview include %q", name)
		}
	}
	return s.Includes, nil
}
