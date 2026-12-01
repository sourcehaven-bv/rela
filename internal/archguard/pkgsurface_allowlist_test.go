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
		reason: "data-entry.yaml behind uihost/uiconf.Config: configuration, not a collaborator",
		types: []string{
			"AccountAdminLink", "AccountConfig", "Action", "ActionConfirm", "ActionOrder", "ActionRequest",
			"ActionScope", "ActionStyle", "AppConfig", "AppPages", "Assign", "AssignValue", "BuiltinConfig",
			"BuiltinRow", "Builtins", "CalDAVCollection", "CalDAVCompletion", "CalDAVConfig",
			"CalDAVDynamicCollection", "CalDAVOnDelete", "CalDAVPriorityBucket", "CalDAVPriorityMap",
			"CalDAVUnlinkPolicy", "Calendar", "CalendarEvent", "CalendarSource", "ChannelPlacement",
			"ChannelPresentation", "ChromeToggle", "CommandConfig", "CommandScope", "Config", "DarkMode",
			"DarkPalette", "DashboardCard", "DashboardConfig", "DashboardRecords", "DashboardRef",
			"DefaultOverride", "Direction", "DocumentConfig", "DocumentEdit", "DuplicateConfig",
			"EntityPanelsConfig", "EntityViewConfig", "Feed", "FeedMeta", "FeedSource", "FilterConfig",
			"FilterControl", "Form", "FormField", "FormRelation", "FormStep", "Gantt", "GanttSource",
			"GanttTooltip", "Grid", "HeaderButtonsConfig", "Kanban", "KanbanCard", "KanbanCardField",
			"KanbanCellColor", "KanbanColumn", "KanbanColumnsFrom", "KanbanSwimlane", "LLMAction",
			"LLMBatch", "LLMContentInput", "LLMCreateOutput", "LLMInputs", "LLMOutputs", "LLMRelateOutput",
			"LLMRelatedInput", "List", "ListBuckets", "ListButtonsConfig", "ListColumn", "ListGroup",
			"ListGroupBy", "MessageCards", "MessageDisplay", "MessagePresentation", "NamedDashboard",
			"NavItemsChildren", "NavItemsFrom", "NavItemsInitial", "NavItemsStatus", "NavStatusRule",
			"NavigationEntry", "NextActionBand", "NextActionDeferScope", "NextActionOffer",
			"NextActionPick", "NextActionPickOne", "NextActionProminence", "NextActionSource",
			"NextActionSurface", "OperatorColor", "Page", "PageChrome", "PageHeader", "PageMode", "PageTab",
			"PageTabScope", "PaletteColors", "PaletteConfig", "PileToggle", "PilesConfig",
			"RelationProperty", "ResolvedPalette", "Sankey", "SankeyPips", "SankeyType", "SectionCreate",
			"SectionCreateTarget", "SectionPresentation", "SectionRowParts", "SectionTotal",
			"SectionVisibility", "SessionDisplay", "SessionPresentation", "SidePanelConfig", "SortSpec",
			"Space", "Span", "Summary", "SummaryFunction", "ThemeManifest", "UISection", "UIValidator",
			"UserDefaults", "ViewConfig", "ViewEntry", "ViewSection", "ViewSectionField", "ViewTraverse",
			"Webhook", "WebhookCreate", "WebhookFind", "WebhookRespond", "WebhookStep",
		},
	},
	modulePath + "/internal/entity": {
		reason: "entity.Warning, a value type in write responses",
		types: []string{
			"Warning",
		},
	},
	modulePath + "/internal/git": {
		reason: "the git: section of data-entry.yaml",
		types: []string{
			"Config",
		},
	},
	modulePath + "/internal/ingestspec": {
		reason: "ingest spec values in data-entry.yaml",
		types: []string{
			"AppendSection", "Create", "Find", "Mapping", "Step",
		},
	},
	modulePath + "/internal/metamodel": {
		reason: "the schema, which is not a secret and is served to every client",
		types: []string{
			"ACLBypass", "AbstractDef", "AttachmentsConfig", "Capabilities", "CheckerDef", "ChecklistRule",
			"CommentsConfig", "ContentRule", "ConversionDef", "CopyDef", "CopyGuard", "CopyLanding",
			"CopyOnSuccess", "CustomType", "EntityDef", "FaceDef", "FaceMessages", "HeaderCheck",
			"ImageStep", "InverseDef", "LedgerDef", "Metamodel", "OrderableMode", "Otherwise", "PileDecl",
			"PropertyDef", "PropertyDisplay", "RecordPermissions", "RecordTypeDef", "RelationConstraint",
			"RelationDef", "RelationScope", "RollupDef", "RollupFunc", "RowRef", "RowsDef", "RowsRollup", "ScanPolicy",
			"ScopeChange", "SiblingsDef", "SideStores", "SortSpec", "StringOrSlice",
			"TaskItemConversionDef", "TaskItemConversionRelation", "TransformDef", "TransformStep",
			"TransitionDef", "TypeValidation", "ValidationRule", "WorldDef", "WorldMessages",
			"WorldOnAbsent",
		},
	},
}
