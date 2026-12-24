package redact

import "testing"

func TestCommand(t *testing.T) {
	for in, want := range map[string]string{
		"x --api-key abc123 --port 1":                "x --api-key *** --port 1",
		"GITHUB_TOKEN=ghp_x node a.js":               "GITHUB_TOKEN=*** node a.js",
		"java -Ddb.password=hunter2 -jar a":          "java -Ddb.password=*** -jar a",
		"psql postgres://me:pw@host/db":              "psql postgres://***@host/db",
		"node upload --pat tpu_0123456789abcdef01":   "node upload --pat ***",
		`curl -H "Authorization: Bearer abc.def" x`:  `curl -H "Authorization: Bearer *** x`,
		`curl -H "Cookie: session=abc" x`:            `curl -H "Cookie: *** x`,
		"tool run sk-abcdefghijklmnop0123 fast":      "tool run *** fast",
		"app --passphrase 'two words' go":            "app --passphrase *** go",
		"az AccountKey=abc== x":                      "az AccountKey=*** x",
		"get https://a.b/c?x=1&sig=abc%3D&y=2":       "get https://a.b/c?x=1&sig=***&y=2",
		"run eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.s": "run ***",
		"git apply --path a --patch b":               "git apply --path a --patch b",
		"node server.js --port 4000 --verbose":       "node server.js --port 4000 --verbose",
	} {
		if got := Command(in); got != want {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

func TestClip(t *testing.T) {
	for _, c := range []struct {
		in   string
		max  int
		want string
	}{
		{" a\tb\n", 10, "a b"},
		{"abcdef", 3, "abc…"},
		{"aéb", 2, "a…"}, // never half a character
	} {
		if got := Clip(c.in, c.max); got != c.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
		}
	}
}
