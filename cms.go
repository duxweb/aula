package aula

const (
	CMSEntryCreatedEvent   = "cms.entry.created"
	CMSEntryUpdatedEvent   = "cms.entry.updated"
	CMSEntryDeletedEvent   = "cms.entry.deleted"
	CMSFormSubmittedEvent  = "cms.form.submitted"
	CMSPagesEvent          = "aula.cms.pages"
	CMSValidateEventPrefix = "aula.cms.validate."
)

type CMSEntryEventPayload struct {
	CollectionID   uint64         `json:"collection_id"`
	CollectionSlug string         `json:"collection_slug"`
	Kind           string         `json:"kind"`
	EntryID        uint64         `json:"entry_id"`
	Status         string         `json:"status"`
	Title          string         `json:"title"`
	Data           map[string]any `json:"data"`
	OwnerID        uint64         `json:"owner_id,omitempty"`
	SubmittedIP    string         `json:"submitted_ip,omitempty"`
}

type CMSFieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// CMSValidation is sent before persisting an entry. Validators append field
// errors, which the caller returns to the form alongside built-in validation errors.
type CMSValidation struct {
	CMSEntryEventPayload
	Errors []CMSFieldError `json:"errors,omitempty"`
}

type CMSPublishedPage struct {
	// Unlisted exposes only the permanent record-management route.
	Unlisted   bool   `json:"unlisted,omitempty"`
	Slug       string `json:"slug"`
	Title      string `json:"title"`
	Icon       string `json:"icon,omitempty"`
	Kind       string `json:"kind"`
	Path       string `json:"path"`
	SpecURL    string `json:"spec_url,omitempty"`
	ModuleURL  string `json:"module_url,omitempty"`
	MenuParent string `json:"menu_parent,omitempty"`
	MenuSort   int    `json:"menu_sort,omitempty"`
	Permission string `json:"permission,omitempty"`
}

type CMSPublishedPages struct {
	Items []CMSPublishedPage `json:"items"`
}
