package aula

import (
	"net/url"
	"strconv"
)

// PageFromValues reads the same query keys as PageQuery. Checked and Paginate
// apply defaults and limits. Out-of-range integers remain saturated for checks.
func PageFromValues(values url.Values) PageQuery {
	page, _ := strconv.Atoi(values.Get("page"))
	size, _ := strconv.Atoi(values.Get("pageSize"))
	return PageQuery{
		Page: page, PageSize: size, Keyword: values.Get("keyword"), Sort: values.Get("sort"),
		CreatedAfter: values.Get("created_at[gte]"), CreatedBefore: values.Get("created_at[lte]"),
	}
}

// MapPage transforms a page without changing its pagination metadata or order.
func MapPage[T, U any](page *PageResult[T], transform func(T) U) *PageResult[U] {
	if page == nil {
		return nil
	}
	out := make([]U, len(page.Data))
	for i, item := range page.Data {
		out[i] = transform(item)
	}
	return pageResult(out, page.Meta)
}

// PaginateSlice pages a finite in-memory list. Prefer QueryOf for SQL results.
func PaginateSlice[T any](items []T, query PageQuery) (*PageResult[T], error) {
	page, size, start, err := query.Checked()
	if err != nil {
		return nil, err
	}
	total := len(items)
	start = min(start, total)
	end := min(start+size, total)
	return pageResult(items[start:end:end], PageMeta{
		Page: page, PageSize: size, Total: int64(total), HasMore: end < total,
	}), nil
}
