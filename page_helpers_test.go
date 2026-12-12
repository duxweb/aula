package aula

import (
	"encoding/json"
	"math"
	"net/url"
	"strconv"
	"testing"
)

func TestPageFromValuesAndSlice(t *testing.T) {
	values, err := url.ParseQuery("page=2&pageSize=2&keyword=a&sort=-id&created_at[gte]=start&created_at[lte]=end")
	if err != nil {
		t.Fatal(err)
	}
	query := PageFromValues(values)
	if query.Keyword != "a" || query.Sort != "-id" || query.CreatedAfter != "start" || query.CreatedBefore != "end" {
		t.Fatal(query)
	}
	items := []int{1, 2, 3, 4, 5}
	page, err := PaginateSlice(items, query)
	if err != nil {
		t.Fatal(err)
	}
	mapped := MapPage(page, strconv.Itoa)
	if mapped.Meta != (PageMeta{Total: 5, Page: 2, PageSize: 2, HasMore: true}) || mapped.Meta != page.Meta || len(mapped.Data) != 2 || mapped.Data[0] != "3" || mapped.Data[1] != "4" {
		t.Fatal(mapped)
	}
	if cap(page.Data) != len(page.Data) {
		t.Fatal("page exposes subsequent items")
	}
	for _, raw := range []string{strconv.Itoa(math.MaxInt), "999999999999999999999999999999"} {
		if _, err := PaginateSlice(items, PageFromValues(url.Values{"page": {raw}})); err == nil {
			t.Fatalf("accepted overflowing page %s", raw)
		}
	}
}

func TestEmptyPageAndDefaults(t *testing.T) {
	page, err := PaginateSlice([]int(nil), PageFromValues(nil))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(MapPage(page, strconv.Itoa))
	if err != nil || string(data) != `{"data":[],"meta":{"total":0,"page":1,"pageSize":20}}` {
		t.Fatalf("%s: %v", data, err)
	}
	page, err = PaginateSlice([]int{1}, PageQuery{Page: 2, PageSize: 101})
	if err != nil || page.Data == nil || len(page.Data) != 0 || page.Meta.PageSize != 100 || page.Meta.HasMore {
		t.Fatalf("%+v: %v", page, err)
	}
}
