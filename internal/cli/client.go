package cli

import (
	"fmt"
	"os"

	"github.com/ExquisiteCore/cnki-search/internal/cnki"
)

func newClient() (*cnki.Client, error) {
	client := cnki.NewClient(cnki.ClientOptions{UserAgent: globals.UserAgent})
	cookieFile := firstNonEmpty(globals.CookieFile, os.Getenv("CNKI_COOKIE_FILE"))
	cookieHeader := firstNonEmpty(globals.CookieHeader, os.Getenv("CNKI_COOKIE"))
	if cookieFile != "" {
		if err := client.LoadCookieFile(cookieFile); err != nil {
			return nil, fmt.Errorf("load --cookie-file: %w", err)
		}
	}
	if cookieHeader != "" {
		if err := client.SetCookieHeader(cookieHeader); err != nil {
			return nil, fmt.Errorf("load --cookie: %w", err)
		}
	}
	return client, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
