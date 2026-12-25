package source

import (
	"context"
	"encoding/json"
)

// UltrawideEditor lends the in-process index to the service without exposing HTTP or SQL to clients.
type UltrawideEditor interface {
	Restore(context.Context, UltrawideStore) error
	Status() UltrawideState
	Refresh(context.Context, bool) error
	Thumbnail(context.Context, string, string) (string, error)
	Check(context.Context, json.RawMessage, string, int, *string, func(Dimensions) bool) (UltrawideResults, error)
}

type UltrawideStore interface {
	LoadUltrawide(context.Context) ([]byte, error)
	SaveUltrawide(context.Context, []byte) error
}

type UltrawideState struct {
	Checked  int64  `json:"checked"`
	Changed  int64  `json:"changed"`
	Retry    int64  `json:"retry"`
	Revision string `json:"revision"`
}

type UltrawideEntry struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Author      string   `json:"author"`
	Description string   `json:"description"`
	Resolution  string   `json:"resolution"`
	Keywords    []string `json:"keywords"`
	AI          bool     `json:"ai"`
	Probable    bool     `json:"ai_probable"`
}

type UltrawideResults struct {
	Snapshot string           `json:"snapshot,omitempty"`
	Total    int              `json:"total"`
	Entries  []UltrawideEntry `json:"entries,omitempty"`
	Tags     []UltrawideTag   `json:"tags,omitempty"`
}

type UltrawideTag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}
