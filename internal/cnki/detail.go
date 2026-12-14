package cnki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/ExquisiteCore/cnki-search/internal/model"
)

// Detail fetches a paper abstract page over HTTP and extracts metadata.
func (c *Client) Detail(ctx context.Context, rawURL string, withRefs bool) (*model.Detail, error) {
	if rawURL == "" {
		return nil, fmt.Errorf("url is empty")
	}
	if err := c.ensureClientID(ctx); err != nil {
		return nil, fmt.Errorf("prepare client id: %w", err)
	}
	body, err := c.fetchHTML(ctx, rawURL, URLKNSBase)
	if err != nil {
		return nil, fmt.Errorf("open detail: %w", err)
	}

	d := parseDetailHTML(body)
	d.URL = rawURL
	citation, exportErr := c.fetchDetailExportCitation(ctx, body, rawURL)
	if errors.Is(exportErr, ErrCaptcha) {
		return nil, exportErr
	}
	if citation != "" {
		d.Citation = citation
	} else if citation, err := c.fetchQuoteCitation(ctx, body, rawURL); err == nil && citation != "" {
		d.Citation = citation
	} else if err != nil && errors.Is(err, ErrCaptcha) {
		return nil, err
	}
	if withRefs {
		d.References = parseReferencesHTML(body)
		if len(d.References) == 0 {
			d.References, err = c.fetchReferencesAPI(ctx, body, rawURL)
			if err != nil {
				return nil, err
			}
		}
	}
	return &d, nil
}

func (c *Client) fetchHTML(ctx context.Context, rawURL, referer string) (string, error) {
	req, err := c.newRequest(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Referer", referer)
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	return c.doText(req)
}

func parseDetailHTML(body string) model.Detail {
	meta := citationMeta(body)
	topTipHTML := firstCapture(body, topTipRE)
	topTip := textOnly(topTipHTML)
	bodyText := textOnly(body)
	source := firstNonEmptyText(body, []string{
		`(?is)<a\b[^>]*class\s*=\s*["'][^"']*\bpublication-name\b[^"']*["'][^>]*>(.*?)</a>`,
		`(?is)<[^>]*class\s*=\s*["'][^"']*(?:top-tip|sourinfo|top-space)[^"']*["'][^>]*>.*?<a\b[^>]*>(.*?)</a>`,
		`(?is)<[^>]*class\s*=\s*["'][^"']*journal-name[^"']*["'][^>]*>(.*?)</[^>]+>`,
	})
	if source == "" {
		source = sourceFromTopTip(topTip)
	}
	source = cleanSourceName(source)
	legacyIssue := firstNonEmptyText(body, []string{
		`(?is)<[^>]*class\s*=\s*["'][^"']*(?:top-tip|sourinfo|top-space)[^"']*["'][^>]*>.*?<[^>]*class\s*=\s*["'][^"']*year[^"']*["'][^>]*>(.*?)</[^>]+>`,
		`(?is)<[^>]*class\s*=\s*["'][^"']*\bissue\b[^"']*["'][^>]*>(.*?)</[^>]+>`,
	})
	if source == "" {
		source = meta["citation_journal_title"]
	}
	modernYear, modernVolume, modernIssue, modernPages := topTipMetadata(topTipHTML)
	issue := meta["citation_issue"]
	if issue == "" {
		issue = modernIssue
	}
	if issue == "" {
		issue = legacyIssue
	}
	if issue == "" {
		issue = issueFromTopTip(topTip)
	}

	title := meta["citation_title"]
	if title == "" {
		title = textOnly(removeDetailTitleSpans(firstCapture(firstCapture(body, wxTitleRE), wxTitleH1RE)))
	}
	if title == "" {
		title = firstNonEmptyText(body, []string{`(?is)<h1\b[^>]*>(.*?)</h1>`, `(?is)<title\b[^>]*>(.*?)</title>`})
	}
	authors := detailAuthors(body)
	if len(authors) == 0 {
		authors = metaValues(body, "citation_author")
	}
	doi := meta["citation_doi"]
	if doi == "" {
		doi = matchAfter(bodyText, "DOI")
	}
	year := firstYear(issue)
	if year == 0 {
		year = modernYear
	}
	if year == 0 {
		year = firstYear(meta["citation_publication_date"])
	}
	volume := cleanVolume(meta["citation_volume"])
	if volume == "" {
		volume = modernVolume
	}
	if issue == "" {
		issue = modernIssue
	}
	pages := pagesFromMeta(meta)
	if pages == "" {
		pages = modernPages
	}
	institutions := detailInstitutions(body)
	if len(institutions) == 0 {
		institutions = anchorsFromClass(body, "orgn")
	}
	cited := statsItemValue(body, "quote")
	if cited == "" {
		cited = firstNonEmptyText(body, []string{`(?is)<[^>]*\bid\s*=\s*["']annotationcount["'][^>]*>(.*?)</[^>]+>`, `(?is)<[^>]*class\s*=\s*["'][^"']*\bcited\b[^"']*["'][^>]*>(.*?)</[^>]+>`})
	}
	downloads := statsItemValue(body, "download")
	if downloads == "" {
		downloads = firstNonEmptyText(body, []string{`(?is)<[^>]*\bid\s*=\s*["']downloadcount["'][^>]*>(.*?)</[^>]+>`, `(?is)<[^>]*class\s*=\s*["'][^"']*\bdownload\b[^"']*["'][^>]*>(.*?)</[^>]+>`})
	}

	return model.Detail{
		Title:        title,
		Authors:      authors,
		Institutions: institutions,
		Abstract:     firstNonEmptyText(body, []string{`(?is)<[^>]*\bid\s*=\s*["']ChDivSummary["'][^>]*>(.*?)</[^>]+>`, `(?is)<[^>]*class\s*=\s*["'][^"']*abstract-text[^"']*["'][^>]*>(.*?)</[^>]+>`}),
		Keywords:     cleanKeywords(anchorsFromClass(body, "keywords")),
		DOI:          doi,
		CLC:          matchAfter(bodyText, "分类号"),
		Source:       source,
		Issue:        issue,
		Year:         year,
		Volume:       volume,
		Pages:        pages,
		Fund:         firstNonEmptyText(body, []string{`(?is)<[^>]*class\s*=\s*["'][^"']*\bfunds?\b[^"']*["'][^>]*>(.*?)</[^>]+>`}),
		Cited:        intOrZero(cited),
		Downloads:    intOrZero(downloads),
	}
}

var (
	metaTagRE          = regexp.MustCompile(`(?is)<meta\b([^>]*)>`)
	detailYearRE       = regexp.MustCompile(`\b(19|20|21)\d{2}\b`)
	detailIssueYearRE  = regexp.MustCompile(`\b(19|20|21)\d{2}[^\s]*`)
	topTipRE           = regexp.MustCompile(`(?is)<div\b[^>]*class\s*=\s*["'][^"']*\btop-tip\b[^"']*["'][^>]*>(.*?)</div>`)
	wxTitleRE          = regexp.MustCompile(`(?is)<div\b[^>]*class\s*=\s*["'][^"']*\bwx-tit\b[^"']*["'][^>]*>(.*?)</div>`)
	wxTitleH1RE        = regexp.MustCompile(`(?is)<h1\b[^>]*>(.*?)</h1>`)
	detailTitleSpanRE  = regexp.MustCompile(`(?is)<span\b[^>]*>.*?</span>`)
	authorHeadingRE    = regexp.MustCompile(`(?is)<h3\b([^>]*)>(.*?)</h3>`)
	supTagRE           = regexp.MustCompile(`(?is)<sup\b[^>]*>.*?</sup>`)
	anyIDTagRE         = regexp.MustCompile(`(?is)<[^>]*\bid\s*=\s*["']([^"']+)["'][^>]*>`)
	tagNameRE          = regexp.MustCompile(`(?is)^<([a-z][a-z0-9]*)\b`)
	topTipAnchorRE     = regexp.MustCompile(`(?is)<a\b([^>]*)>(.*?)</a>`)
	topTipPagesRE      = regexp.MustCompile(`(?i)[:：]\s*([0-9]+(?:[-+][0-9]+)*)`)
	topTipYearVolumeRE = regexp.MustCompile(`(?i)\b((?:19|20|21)\d{2})\s*(?:,\s*(\d+))?\s*\(([^)]+)\)`)
	statsQuoteRE       = regexp.MustCompile(`(?is)<p\b[^>]*class\s*=\s*["'][^"']*\bstats-item\b[^"']*\bquote\b[^"']*["'][^>]*>(.*?)</p>`)
	statsDownloadRE    = regexp.MustCompile(`(?is)<p\b[^>]*class\s*=\s*["'][^"']*\bstats-item\b[^"']*\bdownload\b[^"']*["'][^>]*>(.*?)</p>`)
	statsNumberRE      = regexp.MustCompile(`(?is)<span\b([^>]*)>(.*?)</span>`)
	htmlCommentRE      = regexp.MustCompile(`(?s)<!--.*?-->`)
)

func removeDetailTitleSpans(title string) string {
	return detailTitleSpanRE.ReplaceAllString(title, "")
}

func firstCapture(body string, re *regexp.Regexp) string {
	match := re.FindStringSubmatch(body)
	if len(match) > 1 {
		return match[1]
	}
	return ""
}

func detailAuthors(body string) []string {
	part := ""
	for _, match := range authorHeadingRE.FindAllStringSubmatch(body, -1) {
		if len(match) == 3 && strings.EqualFold(attrValue("<h3 "+match[1]+">", "id"), "authorpart") {
			part = match[2]
			break
		}
	}
	if part != "" {
		part = supTagRE.ReplaceAllString(part, "")
		if authors := anchorTexts(part); len(authors) > 0 {
			return authors
		}
		return splitPeople(textOnly(part))
	}
	return anchorsFromClass(body, "author")
}

func (c *Client) fetchDetailExportCitation(ctx context.Context, body, referer string) (string, error) {
	exportID := elementAttributeByID(body, "export-id", "value", "data-value")
	if exportID == "" {
		return "", nil
	}
	exportURL := elementAttributeByID(body, "export-url", "value", "href", "data-url")
	if exportURL == "" {
		exportURL = "/dm8/API/GetExport"
	}
	if !strings.Contains(strings.ToLower(exportURL), "getexport") {
		exportURL = "/dm8/API/GetExport"
	}
	values := url.Values{}
	values.Set("filename", exportID)
	values.Set("displaymode", "GBTREFER")
	values.Set("uniplatform", "NZKPT")
	values.Set("language", "CHS")
	req, err := c.newRequest(ctx, http.MethodPost, c.resolve(exportURL), strings.NewReader(values.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("Referer", referer)
	respBody, err := c.doText(req)
	if err != nil {
		return "", err
	}
	citations := parseGetExportCitations(respBody)
	if len(citations) == 0 {
		return "", nil
	}
	return rewriteCitationSequence(citations[0], 1), nil
}

func elementAttributeByID(body, id string, attrs ...string) string {
	for _, match := range anyIDTagRE.FindAllString(body, -1) {
		if !strings.EqualFold(attrValue(match, "id"), id) {
			continue
		}
		for _, attr := range attrs {
			if value := attrValue(match, attr); value != "" {
				return html.UnescapeString(value)
			}
		}
		name := firstCapture(match, tagNameRE)
		if name == "" || name == "input" || name == "meta" || strings.HasSuffix(strings.TrimSpace(match), "/>") {
			return ""
		}
		end := strings.Index(body, match) + len(match)
		closing := strings.Index(strings.ToLower(body[end:]), "</"+strings.ToLower(name)+">")
		if closing >= 0 {
			return html.UnescapeString(textOnly(body[end : end+closing]))
		}
		return ""
	}
	return ""
}

func detailInstitutions(body string) []string {
	wxTitle := firstCapture(body, wxTitleRE)
	if wxTitle == "" {
		return nil
	}
	var authorHeadings []string
	for _, match := range authorHeadingRE.FindAllStringSubmatch(wxTitle, -1) {
		if len(match) != 3 {
			continue
		}
		class := strings.ToLower(attrValue("<h3 "+match[1]+">", "class"))
		if strings.Contains(class, "author") {
			authorHeadings = append(authorHeadings, match[2])
		}
	}
	if len(authorHeadings) < 2 {
		return nil
	}
	return anchorTexts(authorHeadings[1])
}

func topTipMetadata(topTipHTML string) (year int, volume, issue, pages string) {
	if topTipHTML == "" {
		return
	}
	for _, match := range topTipAnchorRE.FindAllStringSubmatch(topTipHTML, -1) {
		if len(match) < 3 {
			continue
		}
		text := textOnly(match[2])
		if found := firstYear(text); found > 0 && year == 0 {
			year = found
			if fields := topTipYearVolumeRE.FindStringSubmatch(text); len(fields) == 4 {
				volume = fields[2]
				issue = strings.TrimSpace(fields[3])
			}
		}
	}
	plain := textOnly(topTipHTML)
	if year == 0 {
		year = firstYear(plain)
	}
	if match := topTipPagesRE.FindStringSubmatch(plain); len(match) == 2 {
		pages = match[1]
	}
	return
}

func statsItemValue(body, name string) string {
	clean := htmlCommentRE.ReplaceAllString(body, "")
	var re *regexp.Regexp
	switch name {
	case "quote":
		re = statsQuoteRE
	case "download":
		re = statsDownloadRE
	default:
		return ""
	}
	for _, match := range re.FindAllStringSubmatch(clean, -1) {
		if len(match) < 2 {
			continue
		}
		for _, span := range statsNumberRE.FindAllStringSubmatch(match[1], -1) {
			if len(span) == 3 && strings.Contains(strings.ToLower(attrValue("<span "+span[1]+">", "class")), "num") {
				if v := textOnly(span[2]); v != "" {
					return v
				}
			}
		}
	}
	return ""
}

func citationMeta(body string) map[string]string {
	out := map[string]string{}
	for _, m := range metaTagRE.FindAllStringSubmatch(body, -1) {
		if len(m) < 2 {
			continue
		}
		name := strings.ToLower(attrValue("<meta "+m[1]+">", "name"))
		if !strings.HasPrefix(name, "citation_") {
			continue
		}
		content := strings.TrimSpace(html.UnescapeString(attrValue("<meta "+m[1]+">", "content")))
		if name != "" && content != "" && out[name] == "" {
			out[name] = content
		}
	}
	return out
}

func metaValues(body, name string) []string {
	name = strings.ToLower(name)
	var out []string
	for _, m := range metaTagRE.FindAllStringSubmatch(body, -1) {
		if len(m) < 2 {
			continue
		}
		tag := "<meta " + m[1] + ">"
		if strings.ToLower(attrValue(tag, "name")) != name {
			continue
		}
		content := strings.TrimSpace(html.UnescapeString(attrValue(tag, "content")))
		if content != "" {
			out = append(out, content)
		}
	}
	return out
}

func cleanSourceName(source string) string {
	return strings.TrimRight(strings.TrimSpace(source), " .。·")
}

func cleanVolume(volume string) string {
	return strings.TrimLeft(strings.TrimSpace(volume), "vV.")
}

func pagesFromMeta(meta map[string]string) string {
	first := meta["citation_firstpage"]
	last := meta["citation_lastpage"]
	switch {
	case first != "" && last != "":
		return first + "-" + last
	case first != "":
		return first
	default:
		return last
	}
}

func quoteAPIURLFromDetailHTML(body string) string {
	apiPrefix := firstMatch(body, `(?is)url\s*:\s*['"]([^'"]*getChineseEnglishQuotePaperFormat\?paperId=)['"]\s*\+\s*contentId`)
	if apiPrefix == "" {
		apiPrefix = firstMatch(body, `(?is)url\s*:\s*['"]([^'"]*getQuotePaperFormat\?paperId=)['"]\s*\+\s*contentId`)
	}
	if apiPrefix == "" {
		return ""
	}
	contentID := firstMatch(body, `(?is)quoteDown(?:ChineseAndEnglish|ForNreWorkChineseAndEnglish|ForNreWork|En)?\(['"]([^'"]+)['"]\)`)
	if contentID == "" {
		return ""
	}
	return apiPrefix + contentID
}

func (c *Client) fetchQuoteCitation(ctx context.Context, body, referer string) (string, error) {
	apiURL := quoteAPIURLFromDetailHTML(body)
	if apiURL == "" {
		return "", nil
	}
	req, err := c.newRequest(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("Referer", referer)
	respBody, err := c.doText(req)
	if err != nil {
		return "", err
	}
	var payload struct {
		Data struct {
			GBT string `json:"gbt"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(respBody), &payload); err != nil {
		return "", err
	}
	return strings.TrimSpace(payload.Data.GBT), nil
}

func firstNonEmptyText(body string, patterns []string) string {
	for _, pattern := range patterns {
		if t := textOnly(firstMatch(body, pattern)); t != "" {
			t = strings.TrimSuffix(t, " - 中国知网")
			if t != "" {
				return t
			}
		}
	}
	return ""
}

func anchorsFromClass(body, className string) []string {
	block := blockByClass(body, className)
	if block == "" {
		return nil
	}
	return anchorTexts(block)
}

func blockByClass(body, className string) string {
	for _, tag := range []string{"div", "p", "h3", "section", "span"} {
		pattern := fmt.Sprintf(`(?is)<%s\b[^>]*class\s*=\s*["'][^"']*\b%s\b[^"']*["'][^>]*>(.*?)</%s>`, tag, regexp.QuoteMeta(className), tag)
		if block := firstMatch(body, pattern); block != "" {
			return block
		}
	}
	return ""
}

func cleanKeywords(in []string) []string {
	out := make([]string, 0, len(in))
	for _, keyword := range in {
		keyword = strings.Trim(keyword, " ;；,，、")
		if keyword != "" {
			out = append(out, keyword)
		}
	}
	return out
}

func matchAfter(text, label string) string {
	pattern := fmt.Sprintf(`(?is)%s\s*[：:]\s*([^\n\r]+)`, regexp.QuoteMeta(label))
	m := regexFor(pattern).FindStringSubmatch(text)
	if len(m) < 2 {
		return ""
	}
	value := strings.TrimSpace(m[1])
	for _, next := range []string{" DOI", " 分类号", " 基金", " 来源", " 被引", " 下载"} {
		if idx := strings.Index(value, next); idx >= 0 {
			value = strings.TrimSpace(value[:idx])
		}
	}
	if label == "分类号" || label == "DOI" {
		if fields := strings.Fields(value); len(fields) > 0 {
			value = fields[0]
		}
	}
	return strings.Trim(value, " ;；,，")
}

func sourceFromTopTip(topTip string) string {
	if topTip == "" {
		return ""
	}
	loc := detailYearRE.FindStringIndex(topTip)
	if loc == nil {
		return topTip
	}
	return strings.TrimSpace(topTip[:loc[0]])
}

func issueFromTopTip(topTip string) string {
	if topTip == "" {
		return ""
	}
	if m := detailIssueYearRE.FindString(topTip); m != "" {
		return strings.TrimSpace(m)
	}
	return ""
}
