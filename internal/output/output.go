package output

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/fatih/color"
	"github.com/olekukonko/tablewriter"
	"github.com/olekukonko/tablewriter/renderer"
	"github.com/olekukonko/tablewriter/tw"

	"github.com/Sourcehaven-BV/rela/internal/entity"
	"github.com/Sourcehaven-BV/rela/internal/tracer"
)

// Format represents the output format
type Format string

const (
	FormatTable Format = "table"
	FormatJSON  Format = "json"

	// UI layout constants
	tableTitleMaxLen   = 50
	headerSeparatorLen = 60
	traceNodeMaxLen    = 40

	// Box drawing characters
	boxTopLeft     = "┌"
	boxTopRight    = "┐"
	boxBottomLeft  = "└"
	boxBottomRight = "┘"
	boxHorizontal  = "─"
	boxVertical    = "│"

	// Bar chart constants
	barMaxWidth = 8
)

// Writer handles formatted output
//
// 23 → 14 (TKT-NS3XPE): under the 20 exported-method load line, so the
// plimsoll directive is gone. WriteRelations was dead (no production
// callers), WriteSeparator/WriteFooterSummary were only called from inside
// the package, and the six schema-JSON methods never branched on Format —
// schema serialization, not output formatting — so they moved next to their
// one caller in internal/cli (schemaJSONWriter).
type Writer struct {
	Format  Format
	Out     io.Writer
	NoColor bool
	// Titles resolves an entity's display title, honoring the metamodel's
	// display_property (bare name or template). When nil, the writer falls
	// back to the entity's literal `title` property. Consumer-side interface
	// so output does not depend on the metamodel package. *metamodel.Metamodel
	// satisfies it.
	Titles TitleResolver
}

// TitleResolver resolves an entity's display title from its type and
// properties. Implemented by *metamodel.Metamodel; the CLI wires it onto the
// Writer once the project's metamodel is loaded.
type TitleResolver interface {
	DisplayTitle(id, entityType string, properties map[string]any) string
}

// entityTitle returns the entity's display title via the resolver when one is
// set, otherwise the literal `title` property. Centralizes the fallback for
// the entity table and detail (WriteEntity) paths.
func (w *Writer) entityTitle(e *entity.Entity) string {
	if w.Titles != nil {
		return w.Titles.DisplayTitle(e.ID, e.Type, e.Properties)
	}
	return e.Title()
}

// traceTitle resolves a trace node/step display title. The tracer is a pure
// reader with no metamodel, so it carries the entity's id/type/properties plus
// its literal `title`; here we resolve display_property via the resolver when
// set, falling back to the literal title otherwise. Keeps trace tree output
// consistent with the entity table.
func (w *Writer) traceTitle(id, entityType, literalTitle string, properties map[string]any) string {
	if w.Titles != nil {
		return w.Titles.DisplayTitle(id, entityType, properties)
	}
	return literalTitle
}

// New creates a new output writer
func New(format Format) *Writer {
	return &Writer{
		Format: format,
		Out:    os.Stdout,
	}
}

// NewWithWriter creates a new output writer with a custom writer
func NewWithWriter(w io.Writer, format Format) *Writer {
	return &Writer{
		Format:  format,
		Out:     w,
		NoColor: true, // Disable color for custom writers (typically used in tests)
	}
}

// WriteEntities outputs a list of entities
func (w *Writer) WriteEntities(entities []*entity.Entity) error {
	if w.Format == FormatJSON {
		return w.writeJSON(entities)
	}
	return w.writeEntitiesTable(entities, false)
}

// WriteEntitiesWithSummary outputs a list of entities with a footer summary
func (w *Writer) WriteEntitiesWithSummary(entities []*entity.Entity) error {
	if w.Format == FormatJSON {
		return w.writeJSON(entities)
	}
	return w.writeEntitiesTable(entities, true)
}

func (w *Writer) writeEntitiesTable(entities []*entity.Entity, showSummary bool) error {
	table := newBorderlessTable(w.Out)
	table.Header("ID", "Type", "Title", "Status")

	// Track status counts for summary
	statusCounts := make(map[string]int)

	for _, e := range entities {
		status := e.GetString("status")
		statusCounts[status]++
		statusDisplay := colorizeStatus(status, w.NoColor)
		// coverage-ignore-start: defensive: tablewriter batch Append of a []string never returns an error (only
		// convertCellsToStrings on non-
		// slice/struct inputs can fail)
		if err := table.Append([]string{
			e.ID,
			e.Type,
			truncate(w.entityTitle(e), tableTitleMaxLen),
			statusDisplay,
		}); err != nil {
			return err
		}
		// coverage-ignore-end
	}

	// coverage-ignore-start: defensive: with the borderless Blueprint renderer, Render never returns an error
	// (Start/Close return nil, renderer
	// writes swallow io.Writer errors)
	if err := table.Render(); err != nil {
		return err
	}
	// coverage-ignore-end

	// Write footer summary if requested
	if showSummary && len(entities) > 0 {
		summary := w.buildEntitySummary(len(entities), statusCounts)
		w.writeFooterSummary(summary)
	}

	return nil
}

func (w *Writer) buildEntitySummary(total int, statusCounts map[string]int) string {
	entityWord := "entities"
	if total == 1 {
		entityWord = "entity"
	}

	// Build status breakdown
	var parts []string
	statusOrder := []string{"accepted", "draft", "proposed", "deprecated", "rejected", "retired"}
	for _, status := range statusOrder {
		if count, ok := statusCounts[status]; ok && count > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count, status))
		}
	}
	// Add any other statuses not in our predefined order
	for status, count := range statusCounts {
		found := slices.Contains(statusOrder, status)
		if !found && status != "" && count > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", count, status))
		}
	}

	if len(parts) > 0 {
		return fmt.Sprintf("%d %s (%s)", total, entityWord, strings.Join(parts, ", "))
	}
	return fmt.Sprintf("%d %s", total, entityWord)
}

// MentionSource is one entity whose body mentions the shown one
// (TKT-Q6AKUN), at the face the read world serves.
type MentionSource struct {
	ID    string `json:"id"`
	Face  string `json:"face,omitempty"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

// MentionedBy is the first page of an entity's backlinks, and whether the
// page was cut short.
type MentionedBy struct {
	Items     []MentionSource
	Truncated bool
}

// WriteEntity outputs a single entity with details
func (w *Writer) WriteEntity(
	entity *entity.Entity, incoming, outgoing []*entity.Relation, mentionedBy MentionedBy,
) error {
	if w.Format == FormatJSON {
		items := mentionedBy.Items
		if items == nil {
			items = []MentionSource{}
		}
		data := map[string]any{
			"entity":                 entity,
			"incoming":               incoming,
			"outgoing":               outgoing,
			"mentioned_by":           items,
			"mentioned_by_truncated": mentionedBy.Truncated,
		}
		return w.writeJSON(data)
	}

	// Header
	fmt.Fprintf(w.Out, "%s %s\n", color.CyanString(entity.ID), color.HiBlackString("(%s)", entity.Type))
	fmt.Fprintln(w.Out, strings.Repeat("─", headerSeparatorLen))

	// Properties
	if title := w.entityTitle(entity); title != "" {
		fmt.Fprintf(w.Out, "Title:  %s\n", title)
	}
	if status := entity.GetString("status"); status != "" {
		fmt.Fprintf(w.Out, "Status: %s\n", colorizeStatus(status, w.NoColor))
	}
	if priority := entity.GetString("priority"); priority != "" {
		fmt.Fprintf(w.Out, "Priority: %s\n", priority)
	}
	if desc := entity.Description(); desc != "" {
		fmt.Fprintf(w.Out, "Description: %s\n", truncate(desc, 100))
	}

	// Other properties
	for key, value := range entity.Properties {
		if key != "title" && key != "status" && key != "priority" && key != "description" {
			fmt.Fprintf(w.Out, "%s: %s\n", key, propertyText(value))
		}
	}

	// Relations
	if len(incoming) > 0 || len(outgoing) > 0 {
		fmt.Fprintln(w.Out)
		fmt.Fprintln(w.Out, color.YellowString("Relations:"))
	}

	for _, rel := range incoming {
		fmt.Fprintf(w.Out, "  ← %s %s %s\n",
			color.GreenString(rel.From),
			color.HiBlackString(rel.Type),
			entity.ID)
	}

	for _, rel := range outgoing {
		fmt.Fprintf(w.Out, "  → %s %s %s\n",
			entity.ID,
			color.HiBlackString(rel.Type),
			color.GreenString(rel.To))
	}

	if len(mentionedBy.Items) > 0 {
		fmt.Fprintln(w.Out)
		fmt.Fprintln(w.Out, color.YellowString("Mentioned by:"))
		for _, m := range mentionedBy.Items {
			addr := m.ID
			if m.Face != "" {
				addr += "@" + m.Face
			}
			fmt.Fprintf(w.Out, "  ← %s %s\n", color.GreenString(addr), m.Title)
		}
		if mentionedBy.Truncated {
			fmt.Fprintf(w.Out, "  %s\n", color.HiBlackString("(more not shown)"))
		}
	}

	// Content
	if entity.Content != "" {
		fmt.Fprintln(w.Out)
		fmt.Fprintln(w.Out, color.YellowString("Content:"))
		fmt.Fprintln(w.Out, entity.Content)
	}

	return nil
}

// propertyText renders one property value for `rela show`. An external ref
// (TKT-SM20FG) prints as "<id> <url>"; output may not import metamodel, so
// it is recognized by shape: an object whose only keys are a string id and
// an optional string url.
func propertyText(v any) string {
	m, ok := v.(map[string]any)
	if !ok {
		return fmt.Sprintf("%v", v)
	}
	id, idOK := m["id"].(string)
	url, urlOK := m["url"].(string)
	_, hasURL := m["url"]
	if !idOK || id == "" || len(m) > 2 || (len(m) == 2 && !hasURL) || (hasURL && !urlOK) {
		return fmt.Sprintf("%v", v)
	}
	if url == "" {
		return id
	}
	return id + " " + url
}

func newBorderlessTable(w io.Writer) *tablewriter.Table {
	rendition := tw.Rendition{
		Borders: tw.BorderNone,
		Symbols: tw.NewSymbols(tw.StyleNone),
		Settings: tw.Settings{
			Separators: tw.Separators{
				ShowHeader:     tw.Off,
				ShowFooter:     tw.Off,
				BetweenRows:    tw.Off,
				BetweenColumns: tw.Off,
			},
			Lines: tw.Lines{
				ShowTop:        tw.Off,
				ShowBottom:     tw.Off,
				ShowHeaderLine: tw.Off,
				ShowFooterLine: tw.Off,
			},
		},
	}
	return tablewriter.NewTable(w,
		tablewriter.WithRenderer(renderer.NewBlueprint(rendition)),
		tablewriter.WithHeaderAlignment(tw.AlignLeft),
		tablewriter.WithRowAlignment(tw.AlignLeft),
	)
}

// WriteTrace outputs a trace result as a tree
func (w *Writer) WriteTrace(result *tracer.TraceResult) error {
	if w.Format == FormatJSON {
		return w.writeJSON(result)
	}

	w.writeTraceNode(result, "", true)
	return nil
}

func (w *Writer) writeTraceNode(node *tracer.TraceResult, prefix string, isLast bool) {
	if node == nil {
		return
	}

	// Determine the connector
	connector := "├── "
	if isLast {
		connector = "└── "
	}
	if prefix == "" {
		connector = ""
	}

	// Print this node
	relInfo := ""
	if node.Relation != "" {
		relInfo = color.HiBlackString(" [%s]", node.Relation)
	}

	fmt.Fprintf(w.Out, "%s%s%s %s%s%s\n",
		prefix,
		connector,
		color.CyanString(node.ID),
		truncate(w.traceTitle(node.ID, node.Type, node.Title, node.Properties), traceNodeMaxLen),
		facesInfo(node.Faces),
		relInfo)

	// Print children
	newPrefix := prefix
	// coverage-ignore-start: unreachable: every call originates from WriteTrace with prefix="" and children reuse
	// newPrefix, which only grows
	// inside this same guarded block, so prefix is never non-empty
	if prefix != "" {
		if isLast {
			newPrefix += "    "
		} else {
			newPrefix += "│   "
		}
	}
	// coverage-ignore-end

	for i, child := range node.Children {
		w.writeTraceNode(child, newPrefix, i == len(node.Children)-1)
	}
}

// facesInfo renders a family node's faces, or "" for a faceless entity. A
// faced node is a family (BUG-95W7MV), so its faces are shown beside its id.
func facesInfo(faces []entity.Face) string {
	if len(faces) == 0 {
		return ""
	}
	names := make([]string, len(faces))
	for i, f := range faces {
		names[i] = string(f)
	}
	return color.HiBlackString(" {faces: %s}", strings.Join(names, ", "))
}

// WritePath outputs a path between nodes
func (w *Writer) WritePath(path []tracer.PathStep) error {
	if w.Format == FormatJSON {
		return w.writeJSON(path)
	}

	if len(path) == 0 {
		fmt.Fprintln(w.Out, "No path found")
		return nil
	}

	// Header with hop count
	hops := len(path) - 1
	hopText := "hop"
	if hops != 1 {
		hopText = "hops"
	}
	if w.NoColor {
		fmt.Fprintf(w.Out, "Path: %s → %s (%d %s)\n\n",
			path[0].ID, path[len(path)-1].ID, hops, hopText)
	} else {
		fmt.Fprintf(w.Out, "%s %s → %s %s\n\n",
			color.HiBlackString("Path:"),
			color.CyanString(path[0].ID),
			color.CyanString(path[len(path)-1].ID),
			color.HiBlackString("(%d %s)", hops, hopText))
	}

	for i, step := range path {
		if i > 0 {
			fmt.Fprintf(w.Out, "  │ %s\n", color.HiBlackString(step.Relation))
			fmt.Fprintln(w.Out, "  ▼")
		}
		fmt.Fprintf(w.Out, "%s %s%s\n",
			color.CyanString(step.ID),
			color.HiBlackString("(%s)", step.Type),
			facesInfo(step.Faces))
	}

	return nil
}

// WriteMessage outputs a simple message
func (w *Writer) WriteMessage(format string, args ...any) {
	fmt.Fprintf(w.Out, format+"\n", args...)
}

// WriteSuccess outputs a success message
func (w *Writer) WriteSuccess(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintln(w.Out, color.GreenString("✓ ")+msg)
}

// WriteError outputs an error message
func (w *Writer) WriteError(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintln(w.Out, color.RedString("✗ ")+msg)
}

// WriteWarning outputs a warning message
func (w *Writer) WriteWarning(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintln(w.Out, color.YellowString("⚠ ")+msg)
}

// WriteInfo outputs an info message
func (w *Writer) WriteInfo(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	fmt.Fprintln(w.Out, color.CyanString("ℹ ")+msg)
}

func (w *Writer) writeJSON(data any) error {
	encoder := json.NewEncoder(w.Out)
	encoder.SetIndent("", "  ")
	return encoder.Encode(data)
}

func colorizeStatus(status string, noColor bool) string {
	if noColor {
		return status
	}
	switch status {
	case "accepted":
		return color.GreenString(status)
	case "draft":
		return color.YellowString(status)
	case "proposed":
		return color.BlueString(status)
	case "deprecated", "rejected", "retired":
		return color.RedString(status)
	default:
		return status
	}
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

// FormatSize formats a byte size as a human-readable string.
func FormatSize(size int64) string {
	const (
		KB = 1024
		MB = KB * 1024
		GB = MB * 1024
	)

	switch {
	case size >= GB:
		return fmt.Sprintf("%.1fGB", float64(size)/GB)
	case size >= MB:
		return fmt.Sprintf("%.1fMB", float64(size)/MB)
	case size >= KB:
		return fmt.Sprintf("%.1fKB", float64(size)/KB)
	default:
		return fmt.Sprintf("%dB", size)
	}
}

// WriteSectionHeader writes a styled section header with box drawing
func (w *Writer) WriteSectionHeader(title string) {
	if w.NoColor {
		fmt.Fprintf(w.Out, "─── %s ───\n", title)
		return
	}
	header := fmt.Sprintf("─── %s ───", title)
	fmt.Fprintln(w.Out, color.CyanString(header))
}

// WriteSummaryBox writes a boxed summary line
func (w *Writer) WriteSummaryBox(items []string) {
	content := strings.Join(items, "  │  ")
	width := len(content) + 4

	topBorder := boxTopLeft + strings.Repeat(boxHorizontal, width) + boxTopRight
	bottomBorder := boxBottomLeft + strings.Repeat(boxHorizontal, width) + boxBottomRight

	if w.NoColor {
		fmt.Fprintln(w.Out, topBorder)
		fmt.Fprintf(w.Out, "%s  %s  %s\n", boxVertical, content, boxVertical)
		fmt.Fprintln(w.Out, bottomBorder)
		return
	}
	fmt.Fprintln(w.Out, color.HiBlackString(topBorder))
	fmt.Fprintf(w.Out, "%s  %s  %s\n", color.HiBlackString(boxVertical), content, color.HiBlackString(boxVertical))
	fmt.Fprintln(w.Out, color.HiBlackString(bottomBorder))
}

// WriteBar writes a small inline bar visualization
func (w *Writer) WriteBar(value, maxValue int) string {
	if maxValue == 0 {
		return ""
	}
	barLen := (value * barMaxWidth) / maxValue
	if barLen == 0 && value > 0 {
		barLen = 1
	}
	bar := strings.Repeat("█", barLen)
	if w.NoColor {
		return bar
	}
	return color.CyanString(bar)
}

// writeSeparator writes a subtle horizontal separator
func (w *Writer) writeSeparator() {
	sep := strings.Repeat("─", headerSeparatorLen)
	if w.NoColor {
		fmt.Fprintln(w.Out, sep)
		return
	}
	fmt.Fprintln(w.Out, color.HiBlackString(sep))
}

// writeFooterSummary writes a subtle footer summary line
func (w *Writer) writeFooterSummary(text string) {
	w.writeSeparator()
	if w.NoColor {
		fmt.Fprintf(w.Out, "  %s\n", text)
		return
	}
	fmt.Fprintf(w.Out, "  %s\n", color.HiBlackString(text))
}

// Analysis output methods for JSON format

// PropertyValidationResult represents validation errors for JSON output
type PropertyValidationResult struct {
	EntityID   string      `json:"entity_id"`
	EntityType string      `json:"entity_type"`
	Face       entity.Face `json:"face,omitempty"`
	Errors     []string    `json:"errors"`
}

// RelationPropertyValidationResult represents validation errors for a relation
type RelationPropertyValidationResult struct {
	RelationKey  string   `json:"relation_key"` // from--type--to
	RelationType string   `json:"relation_type"`
	Errors       []string `json:"errors"`
}

// AnalysisResult represents the result of an analysis command for JSON output
type AnalysisResult struct {
	Status  string `json:"status"` // "success", "warning", "error"
	Message string `json:"message"`
	// Coverage states what one finding stands for on a faced type
	// (BUG-95W7MV), e.g. per face or per family.
	Coverage string `json:"coverage,omitempty"`
	Count    int    `json:"count,omitempty"`
	Details  any    `json:"details,omitempty"`
	// Errors lists the checks that did not run, separately from Details,
	// which holds only what the checks that ran found.
	Errors any `json:"errors,omitempty"`
}

// WriteAnalysisResult outputs an analysis result in the appropriate format
func (w *Writer) WriteAnalysisResult(result AnalysisResult) error {
	if w.Format == FormatJSON {
		return w.writeJSON(result)
	}

	// Text format based on status
	switch result.Status {
	case "success":
		w.WriteSuccess("%s", result.Message)
	case "warning":
		w.WriteWarning("%s", result.Message)
	case "error":
		w.WriteError("%s", result.Message)
	default:
		w.WriteMessage("%s", result.Message)
	}
	return nil
}
