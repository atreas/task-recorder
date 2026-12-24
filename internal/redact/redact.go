// Package redact removes secrets from command lines before they are stored.
package redact

import (
	"regexp"
	"strings"
)

var (
	// A name that promises a secret, and the value after it: --api-key x,
	// PASSWORD=x, Authorization: Bearer x.
	named = regexp.MustCompile(`(?i)([\w.-]*(?:token|passw|passphrase|secret|api_?-?key|access_?-?key|account_?-?key|credential|pwd|cookie)[\w.-]*(?:=|:\s*|\s+)|(?:^|\s)--?pat(?:=|\s+)|\b(?:bearer|basic)\s+)("[^"]*"|'[^']*'|\S+)`)
	// Values that are a secret whatever they are called: the well-known
	// prefixes of GitHub, GitLab, OpenAI, Stripe, Slack, AWS and others, and
	// JSON web tokens.
	known = regexp.MustCompile(`\b(?:(?:sk|pk|rk|gh[opsu]|github_pat|glpat|xox[a-z]|tpu|npm|lin_api)[_-]|AKIA|ASIA|AIza|eyJ)[A-Za-z0-9_.-]{16,}`)
	// user:password@ and signatures in URLs.
	userInfo  = regexp.MustCompile(`://[^/@\s]+@`)
	signature = regexp.MustCompile(`(?i)([?&](?:sig|signature|x-amz-signature|code|key)=)[^&\s"']+`)
)

// Command returns the command line s with anything that looks like a secret
// replaced. It cannot recognize every secret: a password that is passed as a
// bare word looks like any other argument.
func Command(s string) string {
	s = named.ReplaceAllString(s, "${1}***")
	s = known.ReplaceAllString(s, "***")
	s = signature.ReplaceAllString(s, "${1}***")
	return userInfo.ReplaceAllString(s, "://***@")
}

// Clip puts s on one line and cuts it to at most max bytes.
func Clip(s string, max int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < ' ' || r == '\uFFFD' {
			return ' '
		}
		return r
	}, s))
	if len(s) > max {
		s = strings.ToValidUTF8(s[:max], "") + "…"
	}
	return s
}
