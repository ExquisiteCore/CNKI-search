package cli

import (
	"testing"

	"github.com/ExquisiteCore/cnki-search/internal/model"
)

func TestValidateSearchRejectsInvalidEnumValues(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		field string
		sort  string
		types []string
		src   []string
	}{
		{name: "field", field: "bad", sort: "date"},
		{name: "sort", field: "topic", sort: "oldest"},
		{name: "type", field: "topic", sort: "date", types: []string{"book"}},
		{name: "source", field: "topic", sort: "date", src: []string{"scopus"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			q := model.Query{Q: "test", Field: test.field, Sort: test.sort, Size: 1, Types: test.types, Sources: test.src}
			if err := validateSearch(&q); err == nil {
				t.Fatal("validateSearch accepted an invalid enum")
			}
		})
	}
}

func TestValidateSearchAcceptsSupportedSourceFilters(t *testing.T) {
	t.Parallel()
	q := model.Query{Q: "test", Field: "topic", Sort: "relevance", Size: 20, Sources: []string{"core", "sci", "ei", "cssci", "cscd", "wjci", "ami"}}
	if err := validateSearch(&q); err != nil {
		t.Fatalf("validateSearch returned error: %v", err)
	}
}
