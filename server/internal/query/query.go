// Package query holds the transport-agnostic pagination types used in ports.
package query

const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// Pagination holds limit/offset for paginated queries.
type Pagination struct {
	Limit  int
	Offset int
}

// Normalize applies the default and the maximum limit and clamps the offset.
func (p Pagination) Normalize() Pagination {
	if p.Limit <= 0 {
		p.Limit = DefaultLimit
	}
	if p.Limit > MaxLimit {
		p.Limit = MaxLimit
	}
	if p.Offset < 0 {
		p.Offset = 0
	}
	return p
}

// Page echoes the effective pagination and the total match count.
type Page struct {
	Total  int `json:"total"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

// Paginated is the standard list envelope: {"items": [...], "page": {...}}.
type Paginated[T any] struct {
	Items []T  `json:"items"`
	Page  Page `json:"page"`
}
