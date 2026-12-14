package cnki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/ExquisiteCore/cnki-search/internal/model"
)

// Search searches CNKI through the kns8s brief/grid HTTP endpoint.
func (c *Client) Search(ctx context.Context, q model.Query, opts ...SearchOptions) (*model.SearchResult, error) {
	options := SearchOptions{}
	if len(opts) > 0 {
		options = opts[0]
	}
	if strings.TrimSpace(q.Q) == "" {
		return nil, fmt.Errorf("query cannot be empty")
	}
	if q.Size <= 0 {
		q.Size = defaultPageSize
	}

	field := fieldCodeMap[q.Field]
	if field == "" {
		field = "SU"
	}
	sort := httpSortCodeMap[q.Sort]

	crossIDs := crossIDsForTypes(q.Types)
	if crossIDs == "" {
		crossIDs = defaultCrossIDs
	}

	if err := c.warmSearch(ctx, q.Q, field, crossIDs); err != nil {
		return nil, fmt.Errorf("warm search session: %w", err)
	}

	collected := make([]model.Paper, 0, q.Size)
	seen := make(map[string]bool)
	turnpage := ""
	total := 0
	pageSize := pageSizeFor(q.Size)
	maxPages := (q.Size+pageSize-1)/pageSize + 3

	for page := 1; page <= maxPages && len(collected) < q.Size; page++ {
		gp, err := c.fetchGridPage(ctx, q, field, crossIDs, sort, page, turnpage)
		if err != nil {
			return nil, err
		}
		if total == 0 && gp.total > 0 {
			total = gp.total
		}
		if len(gp.papers) == 0 {
			break
		}
		for _, paper := range gp.papers {
			key := paper.URL
			if key == "" {
				key = paper.Title
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			paper.Seq = len(collected) + 1
			collected = append(collected, paper)
			if len(collected) >= q.Size {
				break
			}
		}
		turnpage = gp.turnpage
		if turnpage == "" {
			break
		}
		if gp.maxPage > 0 && page >= gp.maxPage {
			break
		}
	}

	if len(collected) == 0 {
		return nil, ErrEmpty
	}
	if options.EnrichCitations {
		c.enrichCitations(ctx, collected)
	}
	return &model.SearchResult{
		Query:     q,
		TotalHits: total,
		Fetched:   len(collected),
		Results:   collected,
	}, nil
}

// SearchOptions configures optional search post-processing.
type SearchOptions struct {
	EnrichCitations bool
}

func (c *Client) enrichCitations(ctx context.Context, papers []model.Paper) {
	covered := make([]bool, len(papers))
	blocked := false
	blockedError := ""
	for start := 0; start < len(papers); {
		batchIndices := make([]int, 0, 20)
		for start < len(papers) && len(batchIndices) < 20 {
			if papers[start].ExportKey != "" {
				batchIndices = append(batchIndices, start)
			}
			start++
		}
		if len(batchIndices) == 0 {
			continue
		}
		batch := make([]model.Paper, 0, len(batchIndices))
		for _, index := range batchIndices {
			batch = append(batch, papers[index])
		}
		citations, err := c.fetchBatchExportCitations(ctx, batch)
		if err != nil {
			for _, index := range batchIndices {
				papers[index].CitationError = err.Error()
			}
			if errors.Is(err, ErrCaptcha) {
				blocked = true
				blockedError = err.Error()
				break
			}
			continue
		}
		for i, citation := range citations {
			if i >= len(batchIndices) || citation == "" {
				continue
			}
			index := batchIndices[i]
			papers[index].Citation = rewriteCitationSequence(citation, papers[index].Seq)
			papers[index].CitationError = ""
			covered[index] = true
		}
	}

	for i := range papers {
		if covered[i] {
			continue
		}
		if blocked {
			break
		}
		if citation, err := c.fetchExportCitation(ctx, papers[i]); err == nil && citation != "" {
			papers[i].Citation = rewriteCitationSequence(citation, papers[i].Seq)
			papers[i].CitationError = ""
			continue
		} else if err != nil {
			papers[i].CitationError = err.Error()
			if errors.Is(err, ErrCaptcha) {
				blocked = true
				blockedError = err.Error()
				break
			}
		}
		if papers[i].URL == "" {
			continue
		}
		d, err := c.Detail(ctx, papers[i].URL, false)
		if err != nil {
			if papers[i].CitationError == "" {
				papers[i].CitationError = err.Error()
			}
			if errors.Is(err, ErrCaptcha) {
				blocked = true
				blockedError = err.Error()
				break
			}
			continue
		}
		papers[i].Volume = d.Volume
		papers[i].Pages = d.Pages
		papers[i].DOI = d.DOI
		if d.Issue != "" {
			papers[i].Issue = d.Issue
		}
		if d.Year != 0 {
			papers[i].Year = d.Year
		}
		if d.Source != "" {
			papers[i].Source = d.Source
		}
		if len(d.Authors) > 0 {
			papers[i].Authors = d.Authors
		}
		if d.Title != "" {
			papers[i].Title = d.Title
		}
		papers[i].Citation = rewriteCitationSequence(d.Citation, papers[i].Seq)
		if papers[i].Citation != "" {
			papers[i].CitationError = ""
		}
	}
	if blocked && blockedError != "" {
		for i := range papers {
			if !covered[i] && papers[i].Citation == "" && papers[i].CitationError == "" {
				papers[i].CitationError = blockedError
			}
		}
	}
}

func pageSizeFor(size int) int {
	switch {
	case size <= 10:
		return 10
	case size <= 20:
		return 20
	default:
		return 50
	}
}

func (c *Client) fetchBatchExportCitations(ctx context.Context, papers []model.Paper) ([]string, error) {
	if len(papers) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(papers))
	for _, paper := range papers {
		keys = append(keys, paper.ExportKey)
	}
	values := url.Values{}
	values.Set("filename", strings.Join(keys, ","))
	values.Set("displaymode", "GBTREFER")
	values.Set("uniplatform", "NZKPT")
	values.Set("language", "CHS")
	req, err := c.newRequest(ctx, http.MethodPost, c.resolve("/dm8/API/GetExport"), strings.NewReader(values.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("Referer", c.resolve("/"))
	body, err := c.doText(req)
	if err != nil {
		return nil, err
	}
	return parseGetExportCitations(body), nil
}

func parseGetExportCitations(body string) []string {
	var payload struct {
		Data []struct {
			Mode  string   `json:"mode"`
			Value []string `json:"value"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(body), &payload) != nil {
		return nil
	}
	var citations []string
	for _, item := range payload.Data {
		if strings.EqualFold(item.Mode, "GBTREFER") {
			for _, value := range item.Value {
				citations = append(citations, cleanExportCitation(value))
			}
		}
	}
	return citations
}

var exportSequenceRE = regexp.MustCompile(`(?s)^\s*\[\s*\d+\s*\](\s*)`)

func rewriteCitationSequence(citation string, sequence int) string {
	citation = cleanExportCitation(citation)
	if citation == "" {
		return ""
	}
	if match := exportSequenceRE.FindStringSubmatch(citation); len(match) > 0 {
		citation = citation[len(match[0]):]
		return fmt.Sprintf("[%d]%s%s", sequence, match[1], citation)
	}
	return fmt.Sprintf("[%d] %s", sequence, citation)
}

func cleanExportCitation(citation string) string {
	citation = strings.TrimSpace(textOnly(citation))
	return strings.TrimSpace(citation)
}

func (c *Client) fetchExportCitation(ctx context.Context, paper model.Paper) (string, error) {
	if paper.ExportKey != "" {
		// This is the same export endpoint used by the search page's
		// "GB/T 7714" menu. CNKI may still require login or client
		// verification; callers fall back to detail parsing if it fails.
		values := url.Values{}
		values.Set("FileName", paper.ExportKey)
		values.Set("DisplayMode", "GBTREFER")
		values.Set("OrderParam", "0")
		values.Set("OrderType", "desc")
		req, err := c.newRequest(ctx, http.MethodPost, c.resolve("/dm8/api/ShowExport"), strings.NewReader(values.Encode()))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
		req.Header.Set("Referer", c.resolve("/dm/manage/export.html"))
		body, err := c.doText(req)
		if err != nil {
			return "", err
		}
		if citation := parseShowExportCitation(body); citation != "" {
			return citation, nil
		}
	}

	if paper.FileName == "" || paper.DBName == "" {
		return "", nil
	}
	values := url.Values{}
	values.Set("displaymode", "GBTREFER")
	values.Set("filename", paper.FileName)
	values.Set("dbname", paper.DBName)
	req, err := c.newRequest(ctx, http.MethodGet, c.resolve("/KNS8/manage/export.html?"+values.Encode()), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Referer", c.resolve("/"))
	body, err := c.doText(req)
	if err != nil {
		return "", err
	}
	return parseExportCitationHTML(body), nil
}

func parseShowExportCitation(body string) string {
	var payload struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		return ""
	}
	return parseExportCitationHTML(payload.Data)
}

func parseExportCitationHTML(body string) string {
	return textOnly(body)
}

func (c *Client) warmSearch(ctx context.Context, keyword, field, crossIDs string) error {
	home := c.resolve("/")
	if c.baseURL.Host == "kns.cnki.net" {
		home = URLHome
	}
	req, err := c.newRequest(ctx, http.MethodGet, home, nil)
	if err != nil {
		return err
	}
	if _, err := c.doText(req); err != nil {
		return err
	}
	if err := c.ensureClientID(ctx); err != nil {
		return err
	}

	req, err = c.newRequest(ctx, http.MethodGet, c.searchIndexURL(keyword, field, crossIDs), nil)
	if err != nil {
		return err
	}
	_, err = c.doText(req)
	return err
}

func (c *Client) fetchGridPage(ctx context.Context, q model.Query, field, crossIDs string, sort sortSpec, page int, turnpage string) (gridPage, error) {
	isFirst := page == 1 && turnpage == ""
	searchFrom := 1
	if !isFirst {
		searchFrom = 4
	}

	queryJSON, err := buildQueryJSON(q, field, crossIDs, searchFrom)
	if err != nil {
		return gridPage{}, err
	}

	form := url.Values{}
	form.Set("boolSearch", strconv.FormatBool(isFirst))
	form.Set("QueryJson", queryJSON)
	form.Set("queryJson", queryJSON)
	form.Set("pageNum", strconv.Itoa(page))
	pageSize := pageSizeFor(q.Size)
	form.Set("pageSize", strconv.Itoa(pageSize))
	form.Set("CurPage", strconv.Itoa(page))
	form.Set("RecordsCntPerPage", strconv.Itoa(pageSize))
	form.Set("sortField", sort.field)
	form.Set("sortType", sort.order)
	form.Set("dstyle", "listmode")
	form.Set("productStr", defaultProductStr)
	form.Set("aside", valueIf(isFirst, fieldTitleMap[field]+"："+q.Q))
	form.Set("searchFrom", "资源范围：总库")
	form.Set("language", "")
	form.Set("uniplatform", "")
	if turnpage != "" {
		form.Set("turnpage", turnpage)
	}

	req, err := c.newRequest(ctx, http.MethodPost, c.resolve(URLBriefGridPath), strings.NewReader(form.Encode()))
	if err != nil {
		return gridPage{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Origin", c.baseURL.Scheme+"://"+c.baseURL.Host)
	req.Header.Set("Referer", c.searchIndexURL(q.Q, field, crossIDs))
	req.Header.Set("X-Requested-With", "XMLHttpRequest")

	body, err := c.doText(req)
	if err != nil {
		return gridPage{}, err
	}
	if strings.Contains(body, `class="no-content"`) {
		return gridPage{}, ErrEmpty
	}
	gp := parseGridHTML(body, c)
	gp.pageIndex = page
	return gp, nil
}

func (c *Client) searchIndexURL(keyword, field, crossIDs string) string {
	values := url.Values{}
	values.Set("crossids", crossIDs)
	values.Set("korder", field)
	values.Set("kw", keyword)
	return c.resolve("/kns8s/defaultresult/index?" + values.Encode())
}
