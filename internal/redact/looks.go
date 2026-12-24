package redact

import (
	"regexp"
	"strings"
)

// hostFirst matches what follows the :// of a URL without a user, so that any
// @ comes later: localhost:80/@scope/package.
var hostFirst = regexp.MustCompile(`^[^/?#@:]*(?::\d*)?[/?#]`)

// hideUserInfo hides the user and password of every URL in s. People put
// passwords there as they are, so these may hold a / or an @ themselves.
func hideUserInfo(s string) string {
	parts := strings.Split(s, "://")
	for i, p := range parts[1:] {
		url, _, _ := cutBlank(p)
		if at := strings.LastIndexByte(url, '@'); at >= 0 && !hostFirst.MatchString(url) {
			parts[i+1] = mask + p[at:]
		}
	}
	return strings.Join(parts, "://")
}

// The start of well-known tokens and keys.
var tokenPrefixes = []string{
	"sk-", "sk_", "rk_", "pk_", // OpenAI, Anthropic, Stripe
	"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_", "glpat-", "gldt-", "glrt-", "glcbt-", "glptt-",
	"AKIA", "ASIA", "AIza", "ya29.", "GOCSPX-", // Amazon, Google
	"xox", "xapp-", "SG.", "shpat_", "shpca_", "shppa_", "shpss_",
	"npm_", "pypi-", "dckr_pat_", "hf_", "tskey-", "hvs.", "whsec_", "lin_api_", "pscale_", "sbp_", "tpu_",
	"eyJ", // a JSON web token
}

const privateKey = "-----BEGIN "

// hideTokens hides what is a secret by its looks.
func hideTokens(s string) string {
	if i := strings.Index(s, privateKey); i >= 0 {
		s = s[:i] + mask
	}
	var out strings.Builder
	done := 0
	for i := 0; i < len(s); i++ {
		start := i
		for i < len(s) && (isAlphanumeric(s[i]) || strings.IndexByte("_-.", s[i]) >= 0) {
			i++
		}
		if isToken(s[start:i]) {
			out.WriteString(s[done:start])
			out.WriteString(mask)
			done = i
		}
	}
	out.WriteString(s[done:])
	return out.String()
}

func isToken(s string) bool {
	if len(s) < 20 {
		return false
	}
	for _, p := range tokenPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	for part := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == '_' || r == '-' || r == '.' }) {
		if isRandom(part) {
			return true
		}
	}
	return false
}

// isRandom says whether s is long and has capitals, small letters and digits
// all mixed up. In names they change less often, and hashes have no capitals.
func isRandom(s string) bool {
	if len(s) < 24 {
		return false
	}
	const digit, capital, small = 0, 1, 2
	var count [3]int
	changes, last := 0, -1
	for i := range len(s) {
		class := small
		switch c := s[i]; {
		case c <= '9':
			class = digit
		case c <= 'Z':
			class = capital
		}
		if class != last {
			changes++
		}
		count[class]++
		last = class
	}
	return count[digit] > 0 && min(count[capital], count[small]) >= len(s)/6 && changes*100 >= len(s)*45
}

func isAlphanumeric(c byte) bool {
	return '0' <= c && c <= '9' || 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z'
}
