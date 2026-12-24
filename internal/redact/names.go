package redact

import (
	"regexp"
	"strings"
)

var (
	// The names of secrets, in the form that plain returns.
	secretName = regexp.MustCompile(`(?:passw(?:or)?ds?|passphrase|passcode|pwd|token|secrets?|credentials?|cookies?|authorization|jwt|encoded-?command|` +
		`(?:access|account|admin|api|app|application|auth|client|consumer|deploy|(?:en|de)cryption|license|master|private|secret|service|session|shared|signing|storage|subscription|webhook)-?key)(?:-|$)` +
		`|(?:^|-)pat$|(?:auth|pass)$`)
	// Names that only sound like one: TOKEN_URL, --password-file, SSH_ASKPASS.
	aboutSecret = regexp.MustCompile(`(?:^|-)(?:age|count|dir|enabled|endpoint|env|expires|expiration|fd|field|files?|folder|format|header|helper|hint|host|jar|label|length|limit|max|min|names?|path|policy|port|prompt|provider|required|size|stdin|store|timeout|ttl|type|ur[il]|version)$` +
		`|(?:ask-?|by|com)pass$`)
	// Flags that say what to do, and are not followed by a value.
	switchName = regexp.MustCompile(`^(?:no|skip|disable|enable|with|without|ask|use|show)-`)
	// Names that only mean a secret in the address of a web page.
	queryName = regexp.MustCompile(`^(?:code|key|sig|signature)$`)

	// A flag and its value in a list, as in JSON: "--token", "x".
	listed = regexp.MustCompile(`["'](--?[\w.-]+)["']\s*,\s*(?:"((?:[^"\\]|\\.)*)|'([^']*))`)

	flag = regexp.MustCompile(`^(?:--?|/)([\w.-]+)$`)
	// A name and the sign between it and its value.
	assignment = regexp.MustCompile(`[\w.$-]+["']?[=:]`)
)

// plain brings the many ways to write a name into one: dbPassword, DB_PASSWORD
// and db.password2 are all db-password.
func plain(name string) string {
	b := make([]byte, 0, len(name)+4)
	for i := range len(name) {
		switch c := name[i]; {
		case 'a' <= c && c <= 'z':
			b = append(b, c)
		case 'A' <= c && c <= 'Z':
			if i > 0 && 'a' <= name[i-1] && name[i-1] <= 'z' {
				b = append(b, '-')
			}
			b = append(b, c|0x20)
		case '0' <= c && c <= '9':
		case len(b) > 0 && b[len(b)-1] != '-':
			b = append(b, '-')
		}
	}
	return strings.TrimRight(string(b), "-")
}

// isSecret says whether what has this name is a secret.
func isSecret(name string) bool {
	name = plain(name)
	return secretName.MatchString(name) && !aboutSecret.MatchString(name)
}

// isSecretFlag says whether the argument after this one is a secret.
func isSecretFlag(arg string) bool {
	m := flag.FindStringSubmatch(arg)
	return m != nil && isSecret(m[1]) && !switchName.MatchString(plain(m[1]))
}

// isSign says whether arg stands between a name and its value.
func isSign(arg string) bool { return arg == "=" || arg == ":" || arg == ":=" }

// hideListed hides the values of secret flags in lists.
func hideListed(s string) string {
	if !strings.ContainsAny(s, "\"'") {
		return s
	}
	var out strings.Builder
	for {
		m := listed.FindStringSubmatchIndex(s)
		if m == nil {
			return out.String() + s
		}
		start, end := max(m[4], m[6]), max(m[5], m[7])
		if isSecretFlag(s[m[2]:m[3]]) && !strings.HasPrefix(s[start:], "--") {
			out.WriteString(s[:start] + mask)
		} else { // what follows this flag may be the next one
			end = m[3]
			out.WriteString(s[:end])
		}
		s = s[end:]
	}
}

// hideValues hides what has the name of a secret in a word, or, with all, what
// has any name. open says that the last value may go on after the word.
func hideValues(word string, all bool) (clean string, open bool) {
	if !strings.ContainsAny(word, "=:") {
		return word, false
	}
	var out strings.Builder
	done := 0
	for _, m := range assignment.FindAllStringIndex(word, -1) {
		if m[0] < done {
			continue // part of a secret
		}
		name, start, end := word[m[0]:m[1]], m[1], len(word)
		query := m[0] > 0 && strings.IndexByte("?&#", word[m[0]-1]) >= 0
		if !isSecret(name) && !(query && queryName.MatchString(plain(name))) && !(all && word[start-1] == '=') {
			continue
		}
		if query {
			if i := strings.IndexAny(word[start:], "&#"); i >= 0 {
				end = start + i
			}
		}
		out.WriteString(word[done:start])
		if start < end {
			out.WriteString(mask)
		}
		// "x=" with nothing behind is an empty value in a shell, but not "$x=".
		done, open = end, !query && (start < end || word[start-1] == ':' || name[0] == '$')
	}
	out.WriteString(word[done:])
	return out.String(), open
}
