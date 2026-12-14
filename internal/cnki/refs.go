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
	"strconv"
	"strings"

	"github.com/ExquisiteCore/cnki-search/internal/model"
)

// References fetches a paper abstract page and extracts its reference list.
func (c *Client) References(ctx context.Context, rawURL string) ([]model.Reference, error) {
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
	refs := parseReferencesHTML(body)
	if len(refs) > 0 {
		return refs, nil
	}
	return c.fetchReferencesAPI(ctx, body, rawURL)
}

const (
	maxReferenceResults = 500
	maxReferenceCalls   = 100
)

var (
	referenceTagRE    = regexp.MustCompile(`(?is)<([a-z][a-z0-9]*)\b[^>]*\bid\s*=\s*["']([^"']+)["'][^>]*>`)
	typeAttributeRE   = regexp.MustCompile(`(?is)\btype\s*=\s*["']([^"']+)["']`)
	referenceItemRE   = regexp.MustCompile(`(?is)<li\b[^>]*>(.*?)</li>`)
	referenceAuthorRE = regexp.MustCompile(`\s*[,，;；]+\s*`)
	isoDateRE         = regexp.MustCompile(`^\d{4}-\d{1,2}-\d{1,2}$`)
	volumeNumberRE    = regexp.MustCompile(`(?i)\bv\.?\s*(\d+)`)
)

var defaultReferenceTypes = []string{
	"CJFDREF", "CDFDREF", "CMFDREF", "CPFDREF", "IPFDREF", "CYFDREF",
	"CCNDREF", "WWJDREF", "CBBDREF", "SCPDREF", "SCSDREF", "NLNKREF",
}

func (c *Client) fetchReferencesAPI(ctx context.Context, body, referer string) ([]model.Reference, error) {
	param := elementAttributeByID(body, "paramkcmslink", "value", "data-value", "data-param", "href")
	if param == "" {
		return nil, nil
	}
	apiHost := elementAttributeByID(body, "apiHost", "value", "content", "data-value", "data-host")
	if apiHost == "" {
		apiHost = "https://kns.cnki.net/restapi"
	}
	apiHost = strings.TrimRight(html.UnescapeString(apiHost), "/")
	if parsed, err := url.Parse(apiHost); err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, nil
	}
	param = strings.TrimLeft(html.UnescapeString(strings.TrimSpace(param)), "?&")
	if param == "" {
		return nil, nil
	}
	metricsURL := apiHost + "/citation-api/v1/literature/quotations/metrics?" + param
	metricsBody, err := c.getReferenceAPI(ctx, metricsURL, referer)
	if err != nil {
		return nil, err
	}
	count := referenceCount(metricsBody)
	if count <= 0 {
		return nil, nil
	}
	if count > maxReferenceResults {
		count = maxReferenceResults
	}

	types := referenceTypesFromHTML(body)
	refs := make([]model.Reference, 0, count)
	seen := make(map[string]bool)
	calls := 0
	for _, refType := range types {
		for start := 1; len(refs) < count && calls < maxReferenceCalls; {
			values := url.Values{}
			values.Set("type", refType)
			values.Set("start", strconv.Itoa(start))
			values.Set("size", "10")
			endpoint := apiHost + "/citation-api/v1/literature/references?" + param + "&" + values.Encode()
			pageBody, err := c.getReferenceAPI(ctx, endpoint, referer)
			calls++
			if err != nil {
				if errors.Is(err, ErrCaptcha) {
					// CNKI often gates reference pagination (start > 1) with
					// 403/captcha for anonymous sessions. Keep any references
					// already fetched rather than discarding the entire list.
					if start > 1 || len(refs) > 0 {
						break
					}
					return nil, err
				}
				break
			}
			items, typeTotal := parseReferenceAPIPage(pageBody)
			if len(items) == 0 {
				break
			}
			for _, item := range items {
				text := formatReferenceAPIItem(item)
				if text == "" || seen[text] {
					continue
				}
				seen[text] = true
				refs = append(refs, model.Reference{Seq: len(refs) + 1, Text: text})
				if len(refs) >= count {
					break
				}
			}
			start += len(items)
			if len(items) < 10 || (typeTotal > 0 && start > typeTotal) {
				break
			}
		}
		if len(refs) >= count || calls >= maxReferenceCalls {
			break
		}
	}
	return refs, nil
}

func (c *Client) getReferenceAPI(ctx context.Context, rawURL, referer string) (string, error) {
	req, err := c.newRequest(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Referer", referer)
	req.Header.Set("unitoken", "")
	req.Header.Set("uniplatform", "NZKPT")
	req.Header.Set("language", "CHS")
	return c.doText(req)
}

func referenceTypesFromHTML(body string) []string {
	tagStart, tagEnd := -1, -1
	tagName := ""
	for _, match := range referenceTagRE.FindAllStringSubmatchIndex(body, -1) {
		if len(match) >= 6 && strings.EqualFold(body[match[4]:match[5]], "quoted-references") {
			tagStart, tagEnd = match[0], match[1]
			tagName = body[match[2]:match[3]]
			break
		}
	}
	if tagStart < 0 {
		return append([]string(nil), defaultReferenceTypes...)
	}
	end := tagEnd + 8192
	if end > len(body) {
		end = len(body)
	}
	block := extractBalancedTagContent(body, tagStart, tagEnd, tagName, end)
	var types []string
	seen := make(map[string]bool)
	for _, match := range typeAttributeRE.FindAllStringSubmatch(block, -1) {
		if len(match) < 2 {
			continue
		}
		for _, value := range strings.Split(match[1], ",") {
			value = strings.TrimSpace(value)
			if value != "" && !seen[value] {
				seen[value] = true
				types = append(types, value)
			}
		}
	}
	if len(types) == 0 {
		return append([]string(nil), defaultReferenceTypes...)
	}
	return types
}

func extractBalancedTagContent(body string, tagStart, tagEnd int, tagName string, limit int) string {
	lowerTag := strings.ToLower(tagName)
	tagScanRE := regexFor(fmt.Sprintf(`(?is)<(/?)%s\b[^>]*>`, regexp.QuoteMeta(lowerTag)))
	depth := 1
	for _, match := range tagScanRE.FindAllStringSubmatchIndex(body[tagEnd:limit], -1) {
		if len(match) < 4 {
			continue
		}
		isClose := body[tagEnd+match[2]:tagEnd+match[3]] == "/"
		if isClose {
			depth--
			if depth == 0 {
				return body[tagStart : tagEnd+match[0]]
			}
		} else {
			depth++
		}
	}
	return body[tagStart:limit]
}

func referenceCount(body string) int {
	var value any
	if json.Unmarshal([]byte(body), &value) != nil {
		return 0
	}
	var find func(any) int
	find = func(v any) int {
		switch item := v.(type) {
		case map[string]any:
			if name := objectString(item["name"]); strings.EqualFold(name, "references") {
				if val, ok := item["value"]; ok {
					switch count := val.(type) {
					case float64:
						return int(count)
					case string:
						return intOrZero(count)
					}
				}
			}
			for key, nested := range item {
				if strings.EqualFold(key, "references") {
					switch count := nested.(type) {
					case float64:
						return int(count)
					case string:
						return intOrZero(count)
					case []any:
						return len(count)
					}
				}
			}
			for _, nested := range item {
				if count := find(nested); count > 0 {
					return count
				}
			}
		case []any:
			for _, nested := range item {
				if count := find(nested); count > 0 {
					return count
				}
			}
		}
		return 0
	}
	return find(value)
}

func parseReferenceAPIPage(body string) ([]map[string]any, int) {
	var value any
	if json.Unmarshal([]byte(body), &value) != nil {
		return nil, 0
	}
	total := 0
	if root, ok := value.(map[string]any); ok {
		if dataObj, ok := root["data"].(map[string]any); ok {
			if t, ok := dataObj["total"].(float64); ok {
				total = int(t)
			}
		}
	}
	items := make([]map[string]any, 0)
	var walk func(any)
	walk = func(v any) {
		switch item := v.(type) {
		case map[string]any:
			if _, ok := item["metadata"]; ok {
				items = append(items, item)
				return
			}
			if _, ok := item["source"]; ok {
				items = append(items, item)
				return
			}
			for _, nested := range item {
				walk(nested)
			}
		case []any:
			for _, nested := range item {
				walk(nested)
			}
		}
	}
	walk(value)
	return items, total
}

func extractReferenceMetadata(raw any) map[string]any {
	switch m := raw.(type) {
	case map[string]any:
		return m
	case []any:
		out := make(map[string]any, len(m))
		for _, entry := range m {
			pair, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			name := objectString(pair["name"])
			if name == "" {
				continue
			}
			if _, exists := out[name]; !exists {
				out[name] = pair["value"]
			}
		}
		return out
	default:
		return nil
	}
}

func formatReferenceAPIItem(item map[string]any) string {
	metadata := extractReferenceMetadata(item["metadata"])
	source, _ := item["source"].(map[string]any)
	var authors []string
	if items, ok := item["authors"].([]any); ok {
		for _, value := range items {
			if author, ok := value.(map[string]any); ok {
				if title := objectString(author["title"]); title != "" {
					authors = append(authors, title)
				}
			}
		}
	}
	if len(authors) == 0 {
		authorText := firstObjectString(metadata, "AU")
		for _, part := range referenceAuthorRE.Split(authorText, -1) {
			part = strings.TrimSpace(part)
			if part != "" {
				authors = append(authors, part)
			}
		}
	}
	title := firstObjectString(metadata, "TI")
	if title == "" {
		title = objectString(item["title"])
	}
	if title == "" {
		for _, key := range []string{"text", "value"} {
			if value := objectString(item[key]); value != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	flag := referenceMarker(firstObjectString(metadata, "FLAG"))
	publication := firstObjectString(metadata, "LY")
	if publication == "" {
		publication = objectString(source["title"])
	}
	year := firstObjectString(metadata, "YE")
	if year == "" {
		year = objectString(source["year"])
	}
	volume := cleanRefVolume(objectString(source["volume"]))
	if volume == "" {
		volume = cleanRefVolume(firstObjectString(metadata, "JU"))
	}
	if volume == year {
		volume = ""
	}
	issue := firstObjectString(metadata, "QI")
	if issue == "" {
		issue = objectString(source["issue"])
	}
	pages := firstObjectString(metadata, "PG", "PAGE")
	if pages == "" {
		if pd := firstObjectString(metadata, "PD"); pd != "" && pd != year && !isoDateRE.MatchString(pd) {
			pages = pd
		}
	}
	if len(authors) == 0 && title == "" && publication == "" {
		return ""
	}
	var b strings.Builder
	if len(authors) > 0 {
		b.WriteString(strings.Join(authors, ", "))
		b.WriteString(". ")
	}
	b.WriteString(title)
	if flag != "" {
		b.WriteString("[")
		b.WriteString(flag)
		b.WriteString("]")
	}
	tail := make([]string, 0, 3)
	if publication != "" {
		tail = append(tail, publication)
	}
	if year != "" {
		tail = append(tail, year)
	}
	if volume != "" || issue != "" {
		volumeIssue := volume
		if issue != "" {
			volumeIssue += "(" + issue + ")"
		}
		tail = append(tail, volumeIssue)
	}
	if len(tail) > 0 || pages != "" {
		if b.Len() > 0 {
			b.WriteString(". ")
		}
		b.WriteString(strings.Join(tail, ", "))
		if pages != "" {
			if len(tail) == 0 {
				b.WriteString(pages)
			} else {
				b.WriteString(": ")
				b.WriteString(pages)
			}
		}
	}
	return strings.TrimSpace(strings.TrimSuffix(b.String(), ".")) + "."
}

func cleanRefVolume(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if m := volumeNumberRE.FindStringSubmatch(raw); len(m) == 2 {
		return m[1]
	}
	return cleanVolume(raw)
}

func firstObjectString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if value := objectString(values[key]); value != "" {
			return value
		}
	}
	return ""
}

func objectString(value any) string {
	switch item := value.(type) {
	case string:
		return strings.TrimSpace(html.UnescapeString(item))
	case float64:
		return strconv.FormatInt(int64(item), 10)
	default:
		return ""
	}
}

func referenceMarker(flag string) string {
	flag = strings.Trim(strings.TrimSpace(flag), "[]")
	lower := strings.ToLower(flag)
	switch {
	case strings.Contains(lower, "journal") || lower == "j":
		return "J"
	case strings.Contains(lower, "thesis") || strings.Contains(lower, "dissertation") || lower == "d":
		return "D"
	case strings.Contains(lower, "conference") || lower == "c":
		return "C"
	case strings.Contains(lower, "newspaper") || lower == "n":
		return "N"
	default:
		return flag
	}
}

func parseReferencesHTML(body string) []model.Reference {
	block := firstNonEmptyRaw(body, []string{
		`(?is)<[^>]*\bid\s*=\s*["']CataLogContent["'][^>]*>(.*?)(?:</section>|<footer\b|</body>)`,
		`(?is)<[^>]*class\s*=\s*["'][^"']*ref-list[^"']*["'][^>]*>(.*?)</[^>]+>`,
		`(?is)<[^>]*\bid\s*=\s*["']references["'][^>]*>(.*?)</[^>]+>`,
		`(?is)<[^>]*\bid\s*=\s*["']div_Summary["'][^>]*>(.*?)</[^>]+>`,
	})
	if block == "" {
		return nil
	}

	items := referenceItemRE.FindAllStringSubmatch(block, -1)
	refs := make([]model.Reference, 0, len(items))
	for _, item := range items {
		if len(item) < 2 {
			continue
		}
		text := textOnly(item[1])
		if text == "" {
			continue
		}
		refs = append(refs, model.Reference{
			Seq:  len(refs) + 1,
			Text: text,
		})
	}
	return refs
}

func firstNonEmptyRaw(body string, patterns []string) string {
	for _, pattern := range patterns {
		m := regexFor(pattern).FindStringSubmatch(body)
		if len(m) >= 2 && m[1] != "" {
			return m[1]
		}
	}
	return ""
}
