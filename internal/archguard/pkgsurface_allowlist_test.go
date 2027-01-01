package archguard

// pkgClosureAllowlist pins every internal type the exported surface of
// pkg/ reaches, through any path, by package path with a reason per
// package. Stdlib and third-party types are always allowed. It may only
// shrink.
var pkgClosureAllowlist = map[string]closureAllow{
	modulePath + "/internal/actionproposal": {
		reason: "proposal value types in apiwire responses",
		types: []string{
			"Batch", "Failure", "NewEntity", "Proposal", "Relation", "Value",
		},
	},
	modulePath + "/internal/dataentryconfig": {
		reason: "app.yaml sections returned by uiconf.Config and apiwire/v1.Config: configuration, not a collaborator",
		types: []string{
			"AccountAdminLink", "AccountConfig", "Action", "ActionConfirm", "ActionOrder", "ActionRequest",
			"ActionScope", "ActionStyle", "AppConfig", "AppPages", "Assign", "AssignValue", "BuiltinConfig",
			"BuiltinRow", "Builtins", "Calendar", "CalendarEvent", "CalendarSource", "CardMatrix", "ChannelPlacement",
			"ChannelPresentation", "ChromeToggle", "DarkMode",
			"DarkPalette", "DashboardCard", "DashboardConfig", "DashboardRecords", "DashboardRef",
			"DefaultOverride", "Direction", "DocumentConfig", "DocumentEdit", "DuplicateConfig",
			"EntityPanelsConfig", "EntityViewConfig", "FilterConfig",
			"FilterControl", "Form", "FormField", "FormRelation", "FormStep", "Gantt", "GanttSource",
			"GanttTooltip", "Grid", "Kanban", "KanbanCard", "KanbanCardField",
			"KanbanCellColor", "KanbanColumn", "KanbanColumnsFrom", "KanbanEditing", "KanbanLanes",
			"KanbanSwimlane", "KanbanText", "LLMAction",
			"LLMBatch", "LLMContentInput", "LLMCreateOutput", "LLMInputs", "LLMOutputs", "LLMRelateOutput",
			"LLMRelatedInput", "List", "ListActions", "ListArrangement", "ListBuckets", "ListColumn", "ListForms", "ListGroup",
			"ListGroupBy", "ListText", "ListTypes", "MessageCards", "MessageDisplay", "MessagePresentation",
			"NavDataView", "NavEntities", "NavGroup", "NavItemsChildren", "NavItemsFrom", "NavItemsInitial", "NavItemsStatus", "NavPlacement", "NavStatusRule",
			"NavigationEntry", "NextActionBand", "NextActionProminence", "OperatorColor", "Page", "PageHeader", "PageMode", "PageTab",
			"PageTabScope", "PaletteColors", "PaletteConfig", "PileToggle", "PilesConfig", "Query", "QueryAnchor", "QueryParam", "QuickCreate",
			"RelationDefault", "RelationProperty", "ResolvedPalette", "Sankey", "SankeyPips", "SankeyType", "SectionCreate",
			"SectionCreateTarget", "SectionPresentation", "SectionRowParts", "SectionTotal",
			"SectionVisibility", "SessionDisplay", "SessionPresentation", "SidePanelConfig", "SortSpec",
			"Space", "Span", "Summary", "SummaryFunction", "ThemeManifest", "UISection", "UserDefaults", "ViewConfig", "ViewEntry", "ViewSection", "ViewSectionField", "ViewTraverse",
		},
	},
	modulePath + "/internal/entity": {
		reason: "entity.Warning, a value type in write responses",
		types: []string{
			"Warning",
		},
	},
	modulePath + "/internal/metamodel": {
		reason: "the schema, which is not a secret and is served to every client",
		types: []string{
			"ACLBypass", "AbstractDef", "AttachmentsConfig", "Capabilities", "CheckerDef", "ChecklistRule",
			"CommentsConfig", "ContentRule", "ConversionDef", "CopyDef", "CopyGuard", "CopyLanding",
			"CopySnapshot", "CopyProjection", "ProjectionField", "ProjectionLink", "SnapshotStage",
			"CopyOnSuccess", "CustomType", "EntityDef", "ExternalRefOptions",
			"FaceDef", "FaceMessages", "FileOptions", "HeaderCheck",
			"ImageStep", "InverseDef", "LedgerDef", "Metamodel", "OrderableMode", "Otherwise", "PileDecl",
			"PropertyDef", "PropertyDisplay", "ProposalsConfig", "RecordPermissions", "RecordTypeDef", "RelationConstraint",
			"RelationDef", "RelationScope", "RollupDef", "RollupFunc", "RowRef", "RowsDef", "RowsRollup", "ScanPolicy",
			"ScopeChange", "SequenceDef", "SequenceSeries", "SiblingsDef", "SideStores", "SortSpec", "StringOrSlice",
			"TaskItemConversionDef", "TaskItemConversionRelation", "TransformDef", "TransformSandbox", "TransformStep",
			"TransitionDef", "TypeColors", "TypeDocs", "TypeInheritance",
			"TypeValidation", "ValidationRule", "WorldDef", "WorldMessages",
			"WorldOnAbsent",
		},
	},
}
