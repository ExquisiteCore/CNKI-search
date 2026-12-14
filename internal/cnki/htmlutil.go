package cnki

import (
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var (
	inlineHighlightTagRE = regexp.MustCompile(`(?is)</?(?:font|b|strong|i|em|mark)\b[^>]*>`)
	tagStripRE           = regexp.MustCompile(`(?is)<[^>]+>`)
	yearRE               = regexp.MustCompile(`\b(19|20|21)\d{2}\b`)
	nonDigitRE           = regexp.MustCompile(`\D+`)
	regexCache           sync.Map
)

func regexFor(pattern string) *regexp.Regexp {
	if compiled, ok := regexCache.Load(pattern); ok {
		return compiled.(*regexp.Regexp)
	}
	compiled := regexp.MustCompile(pattern)
	actual, _ := regexCache.LoadOrStore(pattern, compiled)
	return actual.(*regexp.Regexp)
}

func textOnly(fragment string) string {
	if fragment == "" {
		return ""
	}
	noInline := inlineHighlightTagRE.ReplaceAllString(fragment, "")
	noTags := tagStripRE.ReplaceAllString(noInline, " ")
	return collapseSpace(html.UnescapeString(noTags))
}

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

func attrValue(tag, attr string) string {
	if tag == "" {
		return ""
	}
	pattern := fmt.Sprintf(`(?is)\b%s\s*=\s*["']([^"']*)["']`, regexp.QuoteMeta(attr))
	m := regexFor(pattern).FindStringSubmatch(tag)
	if len(m) < 2 {
		return ""
	}
	return html.UnescapeString(m[1])
}

func firstMatch(s, pattern string) string {
	m := regexFor(pattern).FindStringSubmatch(s)
	if len(m) < 2 {
		if len(m) == 1 {
			return m[0]
		}
		return ""
	}
	return m[1]
}

func allMatches(s, pattern string) []string {
	matches := regexFor(pattern).FindAllStringSubmatch(s, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) > 1 {
			out = append(out, m[1])
		}
	}
	return out
}

func firstString(re *regexp.Regexp, s string) string {
	return re.FindString(s)
}

func allCaptures(re *regexp.Regexp, s string) []string {
	matches := re.FindAllStringSubmatch(s, -1)
	out := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) > 1 {
			out = append(out, match[1])
		}
	}
	return out
}

func firstYear(s string) int {
	m := yearRE.FindString(s)
	return intOrZero(m)
}

func intOrZero(s string) int {
	digits := nonDigitRE.ReplaceAllString(s, "")
	if digits == "" {
		return 0
	}
	n, err := strconv.Atoi(digits)
	if err != nil {
		return 0
	}
	return n
}
