package aula

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/duxweb/runa/route"
)

// PublicBaseURL returns the configured app.public_base_url without a trailing
// slash, or the origin resolved by the router. Set the configuration for
// callbacks in deployments that accept requests on untrusted host names.
func (kit *Kit) PublicBaseURL(ctx *route.Context) (string, error) {
	var raw string
	if kit != nil && kit.Config() != nil {
		raw = strings.TrimSpace(kit.Config().GetString("app.public_base_url", ""))
	}
	if raw == "" {
		if ctx == nil || strings.ContainsAny(ctx.Host(), "/?#@\\") {
			return "", fmt.Errorf("aula: invalid request origin")
		}
		scheme := strings.ToLower(ctx.Scheme())
		if scheme != "http" && scheme != "https" {
			return "", fmt.Errorf("aula: invalid request scheme")
		}
		raw = scheme + "://" + ctx.Host()
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#\\") {
		return "", fmt.Errorf("aula: invalid public base URL")
	}
	return strings.TrimRight(u.String(), "/"), nil
}
