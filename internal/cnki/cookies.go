package cnki

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type importedCookie struct {
	cookie *http.Cookie
	domain string
}

type browserCookie struct {
	Name           string  `json:"name"`
	Value          string  `json:"value"`
	Domain         string  `json:"domain"`
	Path           string  `json:"path"`
	Secure         bool    `json:"secure"`
	HTTPOnly       bool    `json:"httpOnly"`
	HostOnly       bool    `json:"hostOnly"`
	ExpirationDate float64 `json:"expirationDate"`
	Expires        float64 `json:"expires"`
	Expiry         float64 `json:"expiry"`
}

// SetCookieHeader imports a raw Cookie header into the client's cookie jar.
func (c *Client) SetCookieHeader(header string) error {
	req := http.Request{Header: http.Header{"Cookie": []string{header}}}
	cookies := req.Cookies()
	if len(cookies) == 0 {
		return fmt.Errorf("cookie header did not contain any valid cookies")
	}
	for _, cookie := range cookies {
		cookie.Path = "/"
	}
	c.httpClient.Jar.SetCookies(cookieURLWithPath(c.baseURL), cookies)
	return nil
}

// LoadCookieFile imports browser-exported cookies. It accepts JSON exports from
// common extensions/Playwright and Netscape cookies.txt files.
func (c *Client) LoadCookieFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return fmt.Errorf("cookie file is empty")
	}

	var cookies []importedCookie
	if strings.HasPrefix(text, "[") || strings.HasPrefix(text, "{") {
		cookies, err = parseBrowserCookieJSON([]byte(text))
	} else {
		cookies, err = parseNetscapeCookies(text)
	}
	if err != nil {
		return err
	}
	if len(cookies) == 0 {
		return fmt.Errorf("cookie file did not contain any cookies")
	}

	c.applyImportedCookies(cookies)
	return nil
}

func parseBrowserCookieJSON(data []byte) ([]importedCookie, error) {
	var arr []browserCookie
	if err := json.Unmarshal(data, &arr); err != nil {
		var wrapped struct {
			Cookies []browserCookie `json:"cookies"`
		}
		if err2 := json.Unmarshal(data, &wrapped); err2 != nil {
			return nil, fmt.Errorf("parse cookie json: %w", err)
		}
		arr = wrapped.Cookies
	}

	cookies := make([]importedCookie, 0, len(arr))
	for _, item := range arr {
		cookie, domain, ok := browserCookieToHTTP(item)
		if ok {
			cookies = append(cookies, importedCookie{cookie: cookie, domain: domain})
		}
	}
	return cookies, nil
}

func browserCookieToHTTP(item browserCookie) (*http.Cookie, string, bool) {
	name := strings.TrimSpace(item.Name)
	if name == "" {
		return nil, "", false
	}
	path := item.Path
	if path == "" {
		path = "/"
	}
	domain := strings.TrimSpace(item.Domain)
	cookie := &http.Cookie{
		Name:     name,
		Value:    item.Value,
		Path:     path,
		Secure:   item.Secure,
		HttpOnly: item.HTTPOnly,
	}
	if domain != "" && !item.HostOnly && strings.HasPrefix(domain, ".") {
		cookie.Domain = domain
	}
	if expires := cookieExpiry(item); expires > 0 {
		cookie.Expires = time.Unix(expires, 0)
	}
	return cookie, domain, true
}

func cookieExpiry(item browserCookie) int64 {
	for _, value := range []float64{item.ExpirationDate, item.Expires, item.Expiry} {
		if value > 0 {
			return int64(value)
		}
	}
	return 0
}

func parseNetscapeCookies(text string) ([]importedCookie, error) {
	lines := strings.Split(text, "\n")
	cookies := make([]importedCookie, 0, len(lines))
	for idx, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "# Netscape") {
			continue
		}

		httpOnly := false
		if strings.HasPrefix(line, "#HttpOnly_") {
			httpOnly = true
			line = strings.TrimPrefix(line, "#HttpOnly_")
		} else if strings.HasPrefix(line, "#") {
			continue
		}

		fields := strings.Split(line, "\t")
		if len(fields) < 7 {
			fields = strings.Fields(line)
		}
		if len(fields) < 7 {
			return nil, fmt.Errorf("parse cookies.txt line %d: expected 7 fields", idx+1)
		}

		domain := strings.TrimSpace(fields[0])
		path := fields[2]
		if path == "" {
			path = "/"
		}
		secure := strings.EqualFold(fields[3], "TRUE")
		expiry, err := strconv.ParseInt(fields[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse cookies.txt line %d expiry: %w", idx+1, err)
		}

		cookie := &http.Cookie{
			Name:     fields[5],
			Value:    fields[6],
			Path:     path,
			Secure:   secure,
			HttpOnly: httpOnly,
		}
		if strings.EqualFold(fields[1], "TRUE") || strings.HasPrefix(domain, ".") {
			cookie.Domain = domain
		}
		if expiry > 0 {
			cookie.Expires = time.Unix(expiry, 0)
		}
		cookies = append(cookies, importedCookie{cookie: cookie, domain: domain})
	}
	return cookies, nil
}

func (c *Client) applyImportedCookies(cookies []importedCookie) {
	grouped := make(map[string][]*http.Cookie)
	urls := make(map[string]*url.URL)
	for _, item := range cookies {
		if item.cookie == nil {
			continue
		}
		target := c.cookieURLForDomain(item.domain)
		key := target.String()
		grouped[key] = append(grouped[key], item.cookie)
		urls[key] = target
	}
	for key, group := range grouped {
		c.httpClient.Jar.SetCookies(urls[key], group)
	}
}

func (c *Client) cookieURLForDomain(domain string) *url.URL {
	if strings.TrimSpace(domain) == "" {
		return cookieURLWithPath(c.baseURL)
	}
	host := strings.TrimPrefix(strings.TrimSpace(domain), ".")
	if host == "" {
		return cookieURLWithPath(c.baseURL)
	}
	scheme := c.baseURL.Scheme
	if scheme == "" {
		scheme = "https"
	}
	return &url.URL{Scheme: scheme, Host: host, Path: "/"}
}

func cookieURLWithPath(raw *url.URL) *url.URL {
	clone := *raw
	if clone.Path == "" {
		clone.Path = "/"
	}
	return &clone
}
