package modelfamily

// Doc is a document with "id" instead of "_id" and JSON-friendly values.
type Doc = map[string]any

// ListParams describes a get_many query over the model collection.
type ListParams struct {
	Company     string
	AllowPublic bool
	// Params is the request data holding filters, paging, ordering and projection.
	Params map[string]any
	// IDs restricts the result to the given model ids when not empty.
	IDs []string
	// Join expands reference fields (project.name etc.) according to the projection.
	Join bool
	// FilterOnly applies Params to the query only, ignoring paging, ordering, projection and search.
	FilterOnly bool
	// DeniedProjects lists the projects whose models the caller must not see.
	DeniedProjects []string
	// IncludeHidden keeps the fields that are excluded by default (ui_cache etc.).
	IncludeHidden bool
}

// ListResult is a page of model documents.
type ListResult struct {
	Docs     []Doc
	ScrollID string
}

// UpdateFilter selects documents for Update and FindIDs. A nil Company applies no company constraint.
type UpdateFilter struct {
	Company *string
	IDs     []string
	Eq      map[string]any
}

// UpdateOps lists the mongo update operators applied by Update.
type UpdateOps struct {
	Set      map[string]any
	Unset    []string
	AddToSet map[string]any
	PullAll  map[string]any
	Pull     map[string]any
	Max      map[string]any
	// Now lists the fields the repository sets to the current time.
	Now []string
}

// TaskStatsUpdate mirrors TaskBLL.update_statistics for the fields models.* needs.
type TaskStatsUpdate struct {
	TaskID           string
	Company          string
	User             string
	LastIterationMax *int64
	OutputModel      Doc
}
