package caddy

import (
	_ "embed"
)

// downPage is what a browser gets when Caddy is up and the control plane
// behind it is not (a 502 when Caddy cannot connect, a 504 when it does not
// answer): a page of its own, since Silo is not there to draw one. It is
// self-contained (no request goes back to the server it cannot reach),
// follows the console's theme, and checks again every few seconds, opening
// Silo once it answers.
//
//go:embed down.html
var downPage string

// downText is the same for anything that is not a browser (the console's
// API calls, curl): a line, not a page.
const downText = "Silo is not answering: Caddy is up, but the control plane behind it is not. Try again in a moment.\n"

// DownHeader marks an answer Caddy made because the control plane is down.
const DownHeader = "X-Silo-Down"

// errorRoutes answer the errors a handler raises: only the reverse proxy
// raises any, when the control plane cannot be reached. A response the
// control plane makes itself, an error page of Silo's included, is passed
// on as it is and never comes here.
func errorRoutes() []any {
	answer := func(kind, body string) map[string]any {
		return map[string]any{
			"handler":     "static_response",
			"status_code": "{http.error.status_code}",
			"headers": map[string]any{
				"Content-Type":  []any{kind},
				"Cache-Control": []any{"no-store"},
				"Retry-After":   []any{"5"},
				// How the page tells this answer from one Silo made.
				DownHeader: []any{"1"},
			},
			"body": body,
		}
	}
	return []any{
		map[string]any{
			"match":    []any{map[string]any{"header": map[string]any{"Accept": []any{"*text/html*"}}}},
			"handle":   []any{answer("text/html; charset=utf-8", downPage)},
			"terminal": true,
		},
		map[string]any{"handle": []any{answer("text/plain; charset=utf-8", downText)}},
	}
}
