// Package redact removes secrets from command lines before they are stored.
//
// A command line is looked at argument by argument, because only arguments
// show where a secret ends: a password can hold blanks, quotes and anything
// else. A secret is recognized
//
//   - by its name: --password x, DB_PASS=x, "Cookie: a=b"
//   - by the way some programs are given it: curl -u me:x, mysql -px
//   - by its place in an address: postgres://me:x@host, ?token=x
//   - by its looks: ghp_…, or a long random text
//   - by its company: an Amazon key comes with its ID
//
// Whatever is in doubt goes. That costs little, as command lines are only kept
// to help people recognize a process.
package redact

import (
	"strings"
	"unicode"
)

const (
	mask = "***"

	longestLooked = 4000 // bytes of a command line that are looked at
	longestKept   = 1000 // and that are left of it
)

// Args returns a command line that is ready to be stored: on one line, not too
// long, and without the secrets in it. The arguments are separated by zero
// bytes, as in /proc/<pid>/cmdline.
//
// It cannot recognize every secret: a password that is given as a bare word
// looks like any other argument.
func Args(args string) string {
	args = hideKeyPairs(shorten(strings.TrimRight(args, "\x00"), longestLooked))
	clean, _ := hide(strings.Split(args, "\x00"))
	return Clip(strings.Join(clean, " "), longestKept)
}

// Command does the same for a command line in one piece, as Windows keeps it.
func Command(line string) string {
	clean, _ := hideWithin(hideKeyPairs(shorten(line, longestLooked)))
	return Clip(clean, longestKept)
}

// Clip puts s on one line and cuts it to at most max bytes. Characters that
// could change how the text around them is shown are left out.
func Clip(s string, max int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r >= ' ' && r < unicode.MaxASCII:
			return r
		case unicode.IsControl(r), r == '\u2028', r == '\u2029', r == unicode.ReplacementChar:
			return ' '
		case unicode.Is(unicode.Bidi_Control, r):
			return -1
		}
		return r
	}, s))
	if len(s) > max {
		s = strings.ToValidUTF8(s[:max], "") + "…"
	}
	return s
}

const blanks = " \t\r\n"

// shorten cuts s to at most max bytes, between two words if possible: half a
// token may no longer look like one.
func shorten(s string, max int) string {
	if len(s) <= max {
		return s
	}
	if i := strings.LastIndexAny(s[:max], "\x00"+blanks); i >= 0 {
		return s[:i]
	}
	return s[:max]
}

// hide returns args without the secrets in them. next says that a secret would
// follow, as after "--password".
func hide(args []string) (clean []string, next bool) {
	clean = make([]string, len(args))
	ways := []way{anywhere}
	for i, arg := range args {
		secret := next && !strings.HasPrefix(arg, "--")
		clean[i], next = hideIn(arg, ways)
		if secret || !strings.HasPrefix(arg, "-") && has(ways, everything) {
			clean[i] = mask
		}
		if isSign(arg) && i > 0 && isSecret(args[i-1]) { // password = x
			clean[i], next = arg, true
		}
		if w, ok := wayOf[programName(arg)]; ok {
			ways = append(ways, w)
		}
		if arg != "" && strings.IndexByte(";|&)", arg[len(arg)-1]) >= 0 { // another program follows
			ways = ways[:1]
		}
	}
	return clean, next
}

// hideIn removes the secrets from one argument, and says whether another one
// follows it.
func hideIn(arg string, ways []way) (clean string, next bool) {
	arg = hideTokens(hideUserInfo(hideListed(arg)))
	for _, w := range ways {
		switch at := w.secretAt(arg); {
		case at == len(arg):
			return arg, at > 0
		case at > 0:
			return arg[:at] + mask, false
		}
	}
	first, _, several := cutBlank(arg)
	clean, open := hideValues(first, has(ways, anyValue))
	switch {
	case open && clean != first: // nobody knows where the value ends, so the rest goes
		return clean, false
	case open && several: // Cookie: a=b
		return first + " " + mask, false
	case open:
		return arg, true
	case several:
		return hideWithin(arg)
	}
	return clean, isSecretFlag(arg) || has(ways, bareNames) && isSecret(arg)
}

// hideWithin removes the secrets from a text that holds several arguments.
func hideWithin(line string) (clean string, next bool) {
	words := split(line)
	args := make([]string, len(words))
	for i, w := range words {
		args[i] = w.text
	}
	hidden, next := hide(args)
	var out strings.Builder
	done := 0
	for i, w := range words {
		if hidden[i] == w.text {
			continue
		}
		out.WriteString(line[done:w.start])
		if strings.ContainsAny(hidden[i], blanks) {
			hidden[i] = `"` + hidden[i] + `"`
		}
		out.WriteString(hidden[i])
		done = w.end
	}
	out.WriteString(line[done:])
	return out.String(), next
}

// word is one argument within a line.
type word struct {
	start, end int
	text       string // without its quotes
}

// split finds the words of a line by what the rules of Windows and of shells
// have in common: quotes hold a word together, and a backslash takes away the
// meaning of a quote or a blank.
func split(line string) (words []word) {
	var text []byte
	var quote byte
	start := -1
	for i := 0; i < len(line); i++ {
		c := line[i]
		blank := strings.IndexByte(blanks, c) >= 0
		if start < 0 {
			if blank {
				continue
			}
			start = i
		}
		switch {
		case blank && quote == 0:
			words = append(words, word{start, i, string(text)})
			start, text = -1, text[:0]
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '"' || c == '\''):
			quote = c
		case c == '\\' && quote != '\'' && i+1 < len(line) && strings.IndexByte(`\"'`+blanks, line[i+1]) >= 0:
			i++
			text = append(text, line[i])
		default:
			text = append(text, c)
		}
	}
	if start >= 0 {
		words = append(words, word{start, len(line), string(text)})
	}
	return words
}

// cutBlank separates the first word of s from the rest.
func cutBlank(s string) (first, rest string, several bool) {
	i := strings.IndexAny(s, blanks)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+1:], true
}
