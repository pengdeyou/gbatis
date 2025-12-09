package metadata

type Page[T any] struct {
	Current    int   `json:"current"`
	Size       int   `json:"size"`
	Total      int64 `json:"total"`
	Records    []*T  `json:"records"`
	RecordsMap []T   `json:"recordsMap"`
}
