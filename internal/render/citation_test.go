package render

import (
	"testing"

	"github.com/ExquisiteCore/cnki-search/internal/model"
)

func TestSearchCitationFormatIsPreserved(t *testing.T) {
	t.Parallel()

	got, err := Search(&model.SearchResult{
		Results: []model.Paper{
			{
				Seq:     1,
				Title:   "基于知识图谱的参考文献检索研究",
				Authors: []string{"张三", "李四", "王五", "赵六"},
				Source:  "情报学报",
				Year:    2024,
				Issue:   "2024年第3期",
			},
		},
	}, "citation")
	if err != nil {
		t.Fatal(err)
	}

	want := "[1] 张三, 李四, 王五, 等. 基于知识图谱的参考文献检索研究[J]. 情报学报, 2024, 2024年第3期."
	if got != want {
		t.Fatalf("citation output changed:\nwant: %s\n got: %s", want, got)
	}
}

func TestSearchCitationPrefersWebCitation(t *testing.T) {
	t.Parallel()

	citation := "[1]吴忠民.中国为什么如此重视现代化[J].东岳论丛,2025,46(08):5-14+191.DOI:10.15981/j.cnki.dongyueluncong.2025.08.020."
	got, err := Search(&model.SearchResult{
		Results: []model.Paper{
			{
				Seq:      1,
				Title:    "中国为什么如此重视现代化",
				Citation: citation,
			},
		},
	}, "citation")
	if err != nil {
		t.Fatal(err)
	}

	if got != citation {
		t.Fatalf("citation output should prefer web citation:\nwant: %s\n got: %s", citation, got)
	}
}

func TestDetailCitationFormatIsPreserved(t *testing.T) {
	t.Parallel()

	got, err := Detail(&model.Detail{
		Title:   "大语言模型文献综述",
		Authors: []string{"作者甲"},
		Source:  "计算机科学",
		Year:    2025,
	}, "citation")
	if err != nil {
		t.Fatal(err)
	}

	want := "[1] 作者甲. 大语言模型文献综述[J]. 计算机科学, 2025."
	if got != want {
		t.Fatalf("detail citation output changed:\nwant: %s\n got: %s", want, got)
	}
}

func TestDetailCitationBuildsFullJournalCitation(t *testing.T) {
	t.Parallel()

	got, err := Detail(&model.Detail{
		Title:   "中国为什么如此重视现代化",
		Authors: []string{"吴忠民"},
		Source:  "东岳论丛",
		Year:    2025,
		Volume:  "46",
		Issue:   "08",
		Pages:   "5-14+191",
		DOI:     "10.15981/j.cnki.dongyueluncong.2025.08.020",
	}, "citation")
	if err != nil {
		t.Fatal(err)
	}

	want := "[1]吴忠民.中国为什么如此重视现代化[J].东岳论丛,2025,46(08):5-14+191.DOI:10.15981/j.cnki.dongyueluncong.2025.08.020."
	if got != want {
		t.Fatalf("detail citation should include volume, issue, pages and DOI:\nwant: %s\n got: %s", want, got)
	}
}

func TestSearchCitationHandlesMissingAuthorsAndDocumentTypes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		paper model.Paper
		want  string
	}{
		{
			name:  "journal without author",
			paper: model.Paper{Seq: 1, Title: "无作者论文", Volume: "12", Pages: "1-3"},
			want:  "[1]无作者论文[J].12:1-3.",
		},
		{
			name:  "thesis",
			paper: model.Paper{Seq: 2, DocType: "博士论文", Title: "学位研究", Source: "某大学", Year: 2024},
			want:  "[2] 学位研究[D]. 某大学, 2024.",
		},
		{
			name:  "conference",
			paper: model.Paper{Seq: 3, DocType: "会议论文", Authors: []string{"作者甲"}, Title: "会议研究"},
			want:  "[3] 作者甲. 会议研究[C].",
		},
		{
			name:  "newspaper",
			paper: model.Paper{Seq: 4, DocType: "报纸", Title: "新闻标题"},
			want:  "[4] 新闻标题[N].",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := formatCitation(test.paper); got != test.want {
				t.Fatalf("citation = %q, want %q", got, test.want)
			}
		})
	}
}
