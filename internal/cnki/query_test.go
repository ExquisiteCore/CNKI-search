package cnki

import (
	"encoding/json"
	"testing"

	"github.com/ExquisiteCore/cnki-search/internal/model"
)

func TestBuildQueryJSONIncludesKeywordYearTypeAndSearchFrom(t *testing.T) {
	t.Parallel()

	raw, err := buildQueryJSON(model.Query{
		Q:     "大语言模型",
		From:  2020,
		To:    2025,
		Types: []string{"journal", "conference"},
	}, "SU", "YSTT4HG0,JUP3MUPD", 4)
	if err != nil {
		t.Fatal(err)
	}

	var got struct {
		Resource   string `json:"Resource"`
		Classid    string `json:"Classid"`
		KuaKuCode  string `json:"KuaKuCode"`
		SearchType int    `json:"SearchType"`
		SearchFrom int    `json:"SearchFrom"`
		QNode      struct {
			QGroup []struct {
				Items []struct {
					Field  string `json:"Field"`
					Value  string `json:"Value"`
					Value2 string `json:"Value2"`
				} `json:"Items"`
			} `json:"QGroup"`
		} `json:"QNode"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}

	if got.Resource != "CROSSDB" || got.Classid != "WD0FTY92" {
		t.Fatalf("scope = %q/%q", got.Resource, got.Classid)
	}
	if got.KuaKuCode != "YSTT4HG0,JUP3MUPD" || got.SearchFrom != 4 || got.SearchType != 2 {
		t.Fatalf("crossids/searchFrom/searchType = %q/%d/%d", got.KuaKuCode, got.SearchFrom, got.SearchType)
	}
	item := got.QNode.QGroup[0].Items[0]
	if item.Field != "SU" || item.Value != "大语言模型" {
		t.Fatalf("keyword item = %#v", item)
	}
	year := got.QNode.QGroup[1].Items[0]
	if year.Field != "PT" || year.Value != "2020-01-01" || year.Value2 != "2025-12-31" {
		t.Fatalf("year item = %#v", year)
	}
}

func TestBuildQueryJSONAddsSourceFilters(t *testing.T) {
	t.Parallel()

	raw, err := buildQueryJSON(model.Query{Q: "人工智能", Sources: []string{"core", "sci"}}, "SU", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		SearchFrom int `json:"SearchFrom"`
		QNode      struct {
			QGroup []struct {
				Key        string `json:"Key"`
				ChildItems []struct {
					Key   string `json:"Key"`
					Items []struct {
						Key   string `json:"Key"`
						Title string `json:"Title"`
						Field string `json:"Field"`
						Value string `json:"Value"`
						Logic int    `json:"Logic"`
					} `json:"Items"`
				} `json:"ChildItems"`
			} `json:"QGroup"`
		} `json:"QNode"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	if got.SearchFrom != 2 {
		t.Fatalf("first SearchFrom = %d, want 2", got.SearchFrom)
	}
	var sourceGroup *struct {
		Key        string `json:"Key"`
		ChildItems []struct {
			Key   string `json:"Key"`
			Items []struct {
				Key   string `json:"Key"`
				Title string `json:"Title"`
				Field string `json:"Field"`
				Value string `json:"Value"`
				Logic int    `json:"Logic"`
			} `json:"Items"`
		} `json:"ChildItems"`
	}
	for i := range got.QNode.QGroup {
		if got.QNode.QGroup[i].Key == "SCDBGroup" {
			sourceGroup = &got.QNode.QGroup[i]
			break
		}
	}
	if sourceGroup == nil || len(sourceGroup.ChildItems) != 1 || sourceGroup.ChildItems[0].Key != "LYBSM" {
		t.Fatalf("source filter group = %#v", sourceGroup)
	}
	items := sourceGroup.ChildItems[0].Items
	if len(items) != 2 || items[0].Key != "P01" || items[0].Title != "北大核心" || items[0].Field != "LYBSM" || items[0].Value != "P01" || items[0].Logic != 1 || items[1].Key != "P0201" || items[1].Title != "SCI" || items[1].Value != "P0201" {
		t.Fatalf("source items = %#v", items)
	}
}

func TestBuildQueryJSONUsesPreciseSingleDissertationType(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		typeName string
		classID  string
	}{
		{typeName: "phd", classID: "RMJLXHZ3"},
		{typeName: "master", classID: "JQIRZIYA"},
	} {
		t.Run(test.typeName, func(t *testing.T) {
			t.Parallel()
			raw, err := buildQueryJSON(model.Query{Q: "检索", Types: []string{test.typeName}}, "SU", "", 1)
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Resource   string `json:"Resource"`
				ClassID    string `json:"Classid"`
				KuaKuCode  string `json:"KuaKuCode"`
				SearchFrom int    `json:"SearchFrom"`
			}
			if err := json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatal(err)
			}
			if got.Resource != "DISSERTATION" || got.ClassID != test.classID || got.KuaKuCode != "" || got.SearchFrom != 11 {
				t.Fatalf("dissertation query = %#v", got)
			}
		})
	}
}

func TestPageSizeForCNKIGrid(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ requested, want int }{{1, 10}, {10, 10}, {11, 20}, {20, 20}, {21, 50}, {500, 50}} {
		if got := pageSizeFor(test.requested); got != test.want {
			t.Errorf("pageSizeFor(%d) = %d, want %d", test.requested, got, test.want)
		}
	}
}
