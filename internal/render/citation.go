package render

import (
	"fmt"
	"strings"

	"github.com/ExquisiteCore/cnki-search/internal/model"
)

// searchAsCitation formats each paper per GB/T 7714-2015.
// Format for a journal article: [seq] 作者. 题名[J]. 刊名, 年, 卷(期): 页码.
// We cannot always recover volume/pages from the search row, so we include
// whatever is available.
func searchAsCitation(r *model.SearchResult) string {
	var sb strings.Builder
	for _, p := range r.Results {
		sb.WriteString(formatCitation(p))
		sb.WriteString("\n")
	}
	return strings.TrimRight(sb.String(), "\n")
}

func formatCitation(p model.Paper) string {
	if p.Citation != "" {
		return p.Citation
	}
	authors := joinAuthors(p.Authors)
	title := p.Title
	source := p.Source
	year := ""
	if p.Year > 0 {
		year = fmt.Sprintf("%d", p.Year)
	}

	var parts []string
	if authors != "" {
		parts = append(parts, authors+".")
	}
	marker := documentMarker(p.DocType)
	if title != "" {
		parts = append(parts, title+"["+marker+"].")
	}
	if source != "" || year != "" || (marker == "J" && hasFullJournalFields(p)) {
		if marker == "J" && hasFullJournalFields(p) {
			authorPrefix := ""
			if authors != "" {
				authorPrefix = authors + "."
			}
			return fmt.Sprintf("[%d]%s%s[J].%s", p.Seq, authorPrefix, title, fullJournalTail(source, year, p.Volume, p.Issue, p.Pages, p.DOI))
		}
		parts = append(parts, fallbackJournalTail(source, year, p.Issue))
	}
	return fmt.Sprintf("[%d] %s", p.Seq, strings.Join(parts, " "))
}

func documentMarker(docType string) string {
	lower := strings.ToLower(docType)
	switch {
	case strings.Contains(docType, "博士"), strings.Contains(docType, "硕士"), strings.Contains(docType, "学位"), strings.Contains(lower, "dissertation"), strings.Contains(lower, "thesis"):
		return "D"
	case strings.Contains(docType, "会议"), strings.Contains(lower, "conference"):
		return "C"
	case strings.Contains(docType, "报纸"), strings.Contains(lower, "newspaper"):
		return "N"
	default:
		return "J"
	}
}

func hasFullJournalFields(p model.Paper) bool {
	return p.Volume != "" || p.Pages != "" || p.DOI != ""
}

func fallbackJournalTail(source, year, issue string) string {
	tail := []string{}
	if source != "" {
		tail = append(tail, source)
	}
	if year != "" {
		tail = append(tail, year)
	}
	if issue != "" && issue != year {
		tail = append(tail, issue)
	}
	if len(tail) == 0 {
		return ""
	}
	return strings.Join(tail, ", ") + "."
}

func fullJournalTail(source, year, volume, issue, pages, doi string) string {
	var b strings.Builder
	b.WriteString(source)
	if year != "" {
		if b.Len() > 0 {
			b.WriteString(",")
		}
		b.WriteString(year)
	}
	if volume != "" || issue != "" {
		if b.Len() > 0 {
			b.WriteString(",")
		}
		b.WriteString(volume)
		if issue != "" {
			b.WriteString("(")
			b.WriteString(issue)
			b.WriteString(")")
		}
	}
	if pages != "" {
		b.WriteString(":")
		b.WriteString(pages)
	}
	if doi != "" {
		if b.Len() > 0 {
			b.WriteString(".")
		}
		b.WriteString("DOI:")
		b.WriteString(doi)
	}
	if b.Len() > 0 {
		b.WriteString(".")
	}
	return b.String()
}

// joinAuthors renders up to 3 authors joined by ", "; if more, appends "等".
func joinAuthors(as []string) string {
	switch {
	case len(as) == 0:
		return ""
	case len(as) <= 3:
		return strings.Join(as, ", ")
	default:
		return strings.Join(as[:3], ", ") + ", 等"
	}
}

// detailAsCitation formats a single Detail the same way as a row.
func detailAsCitation(d *model.Detail) string {
	p := model.Paper{
		Seq:      1,
		Title:    d.Title,
		Authors:  d.Authors,
		Source:   d.Source,
		Year:     d.Year,
		Issue:    d.Issue,
		Volume:   d.Volume,
		Pages:    d.Pages,
		DOI:      d.DOI,
		Citation: d.Citation,
	}
	return formatCitation(p)
}
