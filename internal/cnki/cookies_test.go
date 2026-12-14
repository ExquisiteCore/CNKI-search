package cnki

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestClientSetCookieHeaderSendsCookiesToBaseURL(t *testing.T) {
	t.Parallel()

	var gotLogin string
	var gotUserKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie("Ecp_LoginStuts"); err == nil {
			gotLogin = cookie.Value
		}
		if cookie, err := r.Cookie("cnkiUserKey"); err == nil {
			gotUserKey = cookie.Value
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewClient(ClientOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	if err := client.SetCookieHeader("Ecp_LoginStuts=1; cnkiUserKey=raw-token"); err != nil {
		t.Fatalf("SetCookieHeader returned error: %v", err)
	}

	req, err := client.newRequest(context.Background(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.doText(req); err != nil {
		t.Fatalf("request returned error: %v", err)
	}

	if gotLogin != "1" || gotUserKey != "raw-token" {
		t.Fatalf("cookies sent = login %q userKey %q", gotLogin, gotUserKey)
	}
}

func TestClientLoadCookieFileSupportsJSONBrowserExport(t *testing.T) {
	t.Parallel()

	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie("cnkiUserKey"); err == nil {
			got = cookie.Value
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	path := filepath.Join(t.TempDir(), "cookies.json")
	if err := os.WriteFile(path, []byte(`[
  {"name":"cnkiUserKey","value":"json-token","path":"/","secure":false}
]`), 0o600); err != nil {
		t.Fatal(err)
	}

	client := NewClient(ClientOptions{
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	if err := client.LoadCookieFile(path); err != nil {
		t.Fatalf("LoadCookieFile returned error: %v", err)
	}

	req, err := client.newRequest(context.Background(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.doText(req); err != nil {
		t.Fatalf("request returned error: %v", err)
	}

	if got != "json-token" {
		t.Fatalf("cookie value = %q, want json-token", got)
	}
}

func TestClientLoadCookieFileSupportsNetscapeDomainCookies(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(path, []byte(`# Netscape HTTP Cookie File
.cnki.net	TRUE	/	FALSE	1893456000	cnkiUserKey	netscape-token
`), 0o600); err != nil {
		t.Fatal(err)
	}

	client := NewClient(ClientOptions{})
	if err := client.LoadCookieFile(path); err != nil {
		t.Fatalf("LoadCookieFile returned error: %v", err)
	}

	kns, err := url.Parse(URLKNSBase)
	if err != nil {
		t.Fatal(err)
	}
	var got string
	for _, cookie := range client.httpClient.Jar.Cookies(kns) {
		if cookie.Name == "cnkiUserKey" {
			got = cookie.Value
		}
	}
	if got != "netscape-token" {
		t.Fatalf("cnkiUserKey = %q, want netscape-token", got)
	}
}
