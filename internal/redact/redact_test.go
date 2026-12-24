package redact

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestCommand(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		// Nothing to hide.
		{`node server.js --port 4000 --verbose`, `node server.js --port 4000 --verbose`},
		{`"C:\Program Files\nodejs\node.exe" "a b.js" -x`, `"C:\Program Files\nodejs\node.exe" "a b.js" -x`},
		{`git apply --path a --patch b --author me`, `git apply --path a --patch b --author me`},
		{`git commit -m "fix cookie banner on the token page"`, `git commit -m "fix cookie banner on the token page"`},
		{`powershell -ExecutionPolicy Bypass -File a.ps1`, `powershell -ExecutionPolicy Bypass -File a.ps1`},
		{`llm --max-tokens 4096 --tokenizer fast`, `llm --max-tokens 4096 --tokenizer fast`},
		{`tool --password-file /run/pw --token-url https://a.b/c --no-password x`, `tool --password-file /run/pw --token-url https://a.b/c --no-password x`},
		{`curl http://localhost:3000/@vite/client https://a.b/@me?x=1@2`, `curl http://localhost:3000/@vite/client https://a.b/@me?x=1@2`},
		{`code --folder-uri vscode-remote://wsl+ubuntu/home/me`, `code --folder-uri vscode-remote://wsl+ubuntu/home/me`},
		{`git show 5df1180c8e0f3f6f2a1b9c4d7e6f5a4b3c2d1e0f`, `git show 5df1180c8e0f3f6f2a1b9c4d7e6f5a4b3c2d1e0f`},
		{`dotnet test --filter WebApplicationFactoryTests2`, `dotnet test --filter WebApplicationFactoryTests2`},
		{`git -c core.askPass= status`, `git -c core.askPass= status`},
		{`env API_TOKEN= node a.js`, `env API_TOKEN= node a.js`},
		{`host.exe -ServerName:App.AppXq5hys5b2fk2cnmf0pqg6dq9hf1h57d82.mca`, `host.exe -ServerName:App.AppXq5hys5b2fk2cnmf0pqg6dq9hf1h57d82.mca`},
		{`mysql -u root -p shop`, `mysql -u root -p shop`}, // it will ask
		{`docker run -p 80:80 -v C:\a:/b nginx:1.29`, `docker run -p 80:80 -v C:\a:/b nginx:1.29`},
		{`docker run postgres:17@sha256:17e6 npm:tool@5.1 C:\x\@a:1`, `docker run postgres:17@sha256:17e6 npm:tool@5.1 C:\x\@a:1`},
		{`x "{\"args\":[\"--port\",\"1\",\"--no-token\",\"-y\"]}"`, `x "{\"args\":[\"--port\",\"1\",\"--no-token\",\"-y\"]}"`},

		// By name.
		{`x --api-key abc123 --port 1`, `x --api-key *** --port 1`},
		{`x --password= --port 1`, `x --password= --port 1`},
		{`x -Password abc /token abc --pass abc --db-pass=abc --auth-key=abc`, `x -Password *** /token *** --pass *** --db-pass=*** --auth-key=***`},
		{`x --private-key abc --encryption-key=abc --clientSecret abc`, `x --private-key *** --encryption-key=*** --clientSecret ***`},
		{`GITHUB_TOKEN=abc DB_PASS=abc SMTP_PASS=abc PGPASS=abc MYSQL_PWD=abc node a.js`, `GITHUB_TOKEN=*** DB_PASS=*** SMTP_PASS=*** PGPASS=*** MYSQL_PWD=*** node a.js`},
		{`java -Ddb.password=hunter2 -DapiKey=abc -jar a`, `java -Ddb.password=*** -DapiKey=*** -jar a`},
		{`az AccountName=me;AccountKey=abc==;x=1 y`, `az AccountName=me;AccountKey=*** y`},
		{`x "--password=two words" --port 1`, `x --password=*** --port 1`},
		{`x --passphrase "two words" --port 1`, `x --passphrase *** --port 1`},
		{`x --passphrase 'two words' --port 1`, `x --passphrase *** --port 1`},
		{`x --password "say \"hi\" now" y`, `x --password *** y`},
		{`curl -H "Authorization: Bearer abc.def" x`, `curl -H "Authorization: ***" x`},
		{`curl -H "Cookie: _ga=1; session=abc" -H "X-Api-Key:abc" x`, `curl -H "Cookie: ***" -H X-Api-Key:*** x`},
		{`curl -d "{\"user\": \"me\", \"password\": \"a b\", \"x\": 1}" y`, `curl -d "{"user": "me", "password": *** "x": 1}" y`},
		{`curl -d {"user":"me","password":"abc","x":1} y`, `curl -d {user:me,password:*** y`},
		{`npm config set //registry.npmjs.org/:_authToken abc`, `npm config set //registry.npmjs.org/:_authToken ***`},
		{`aws configure set aws_secret_access_key abc --profile x`, `aws configure set aws_secret_access_key *** --profile x`},
		{`powershell -Command "$password = 'a b'; $env:API_KEY='abc'; run"`, `powershell -Command "$password = *** $env:API_KEY=*** run"`},
		{`powershell "$password= 'abc'"`, `powershell "$password= ***"`},
		{`powershell -EncodedCommand SQBFAFgA -x`, `powershell -EncodedCommand *** -x`},
		{`x "say bearer abc now"`, `x "say bearer *** now"`},
		{`x "{\"args\":[\"--token\",\"a b\",\"-y\"],\"x\":1}" y`, `x {"args":["--token","***","-y"],"x":1} y`},
		{`x "['--api-key', 'a b']" y`, `x "['--api-key', '***']" y`},
		{`x "['-y', '-v', '--api-key', 'a b', '--token', '--pass', 'c']" y`, `x "['-y', '-v', '--api-key', '***', '--token', '--pass', '***']" y`},

		// By the program.
		{`curl -u me:abc https://x`, `curl -u *** https://x`},                                           // made up, so gitleaks:allow
		{`curl -sSu me:abc -ume:abc --user me:abc -b a=b x`, `curl -sSu *** -u*** --user *** -b *** x`}, // gitleaks:allow
		{`curl --oauth2-bearer abc https://x`, `curl --oauth2-bearer *** https://x`},
		{`mysql -uroot -pabc shop`, `mysql -uroot -p*** shop`},
		{`"C:\my programs\mysql.exe" -pabc shop`, `"C:\my programs\mysql.exe" -p*** shop`},
		{`docker exec -it db mysqldump -pabc shop`, `docker exec -it db mysqldump -p*** shop`},
		{`sshpass -p abc ssh me@host`, `sshpass -p *** ssh me@host`},
		{`redis-cli -a abc ping`, `redis-cli -a *** ping`},
		{`docker login -u me -p abc host`, `docker login -u me -p *** host`},
		{`openssl enc -k abc -passin pass:abc`, `openssl enc -k *** -passin pass:***`},
		{`7z x -pabc a.7z`, `7z x -p*** a.7z`},
		{`bash -c "cd /x && mysql -pabc shop; ls -pabc"`, `bash -c "cd /x && mysql -p*** shop; ls -pabc"`},
		{`cmd /c "sqlcmd -S x -P abc"`, `cmd /c "sqlcmd -S x -P ***"`},
		{`mysql -e "CREATE USER me IDENTIFIED BY 'abc'"`, `mysql -e "CREATE USER me IDENTIFIED BY ***"`},
		{`psql -c "ALTER USER me PASSWORD 'abc'"`, `psql -c "ALTER USER me PASSWORD ***"`},
		{`gh secret set NAME --body abc`, `gh secret set NAME --body ***`},
		{`kubectl create secret generic x --from-literal=a=abc`, `kubectl create secret *** x --from-literal=***`},
		{`powershell "x -Password (ConvertTo-SecureString 'abc' -AsPlainText -Force) -y z"`, `powershell "x -Password *** *** -AsPlainText -Force) -y z"`},
		{`sqlplus me/abc@db`, `sqlplus ***`},

		// In URLs.
		{`psql postgres://me:abc@host/db`, `psql postgres://***@host/db`},
		{`psql postgres://me:a@b/c#d@host/db`, `psql postgres://***@host/db`},
		{`x redis://:abc@host:1 http://localhost:80/@a,http://me:abc@host`, `x redis://***@host:1 http://localhost:80/@a,http://***@host`},
		{`curl -x me:a@b/c@proxy:3128 x`, `curl -x ***@proxy:3128 x`},
		{`x --proxy=me:abc@10.0.0.1:80 me:abc@db:27017/shop`, `x --proxy=***@10.0.0.1:80 ***@db:27017/shop`},
		{`get https://a.b/c?x=1&sig=abc%3D&y=2#z`, `get https://a.b/c?x=1&sig=***&y=2#z`},
		{`get https://a.b/c?code=abc https://a.b/#access_token=abc&x=1`, `get https://a.b/c?code=*** https://a.b/#access_token=***&x=1`},

		// By their looks.
		{`tool sk-abcdefghijklmnop0123 fast`, `tool *** fast`},
		{`tool ghr_abcdefghijklmnop0123 fast`, `tool *** fast`},
		{`run eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.s x`, `run *** x`},
		{`run --x=Zk3vQ9bT7mXw2LpR8sYc4HnJ`, `run --x=***`},
		{`mc alias set s3 https://a.b AKIAIOSFODNN7EXAMPLE wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY`, `mc alias set s3 https://a.b *** ***`}, // of Amazon's own examples, so gitleaks:allow
		{`s3 -s wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY -a AKIAIOSFODNN7EXAMPLE /a/file`, `s3 -s *** -a *** /a/file`},                       // gitleaks:allow
		{`x "-----BEGIN PRIVATE KEY-----` + "\n" + `abc"`, `x ***`},
	} {
		if got := Command(c.in); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

func TestArgs(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{"node", "a b.js", "--port", "1"}, "node a b.js --port 1"},
		{[]string{"x", "--passphrase", "two words", "y"}, "x --passphrase *** y"},
		{[]string{"x", "--password=two words", "y"}, "x --password=*** y"},
		{[]string{"x", "-e", "A=1", "-e", "DB_PASSWORD=it's mine", "y"}, "x -e A=1 -e DB_PASSWORD=*** y"},
		{[]string{"curl", "-H", "Cookie: a=b; c=d", "y"}, "curl -H Cookie: *** y"},
		{[]string{"bash", "-c", `TOKEN="two words" mysql -p'two words' shop`}, "bash -c TOKEN=***"},
		{[]string{"bash", "-c", `x; TOKEN="two words" mysql -p'two words' shop`}, "bash -c x; TOKEN=*** mysql -p*** shop"},
		{[]string{"mysql -pabc shop"}, "mysql -p*** shop"}, // some programs write their own title
	} {
		if got := Args(strings.Join(c.in, "\x00") + "\x00"); got != c.want {
			t.Errorf("%q\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

// Whatever a secret looks like, and whichever way it is given, no part of it
// may be left.
func TestNothingOfASecretIsLeft(t *testing.T) {
	secrets := []string{"hunter2", "two words", "p@ss/w:rd", "it's mine", `say "hi" now`, "a1;b2&c3|d4", "-dash", "x=y=zz", `back\slash \" end`, "(round) $x"}
	ways := map[string]func(secret string) []string{
		"flag":       func(s string) []string { return []string{"tool", "--password", s, "last"} },
		"assignment": func(s string) []string { return []string{"tool", "--db.password=" + s, "last"} },
		"variable":   func(s string) []string { return []string{"env", "A=1", "API_TOKEN=" + s, "last"} },
		"header":     func(s string) []string { return []string{"curl", "-H", "Authorization: Basic " + s, "last"} },
		"JSON":       func(s string) []string { return []string{"curl", "-d", `{"client_secret":"` + s} },
		"list": func(s string) []string {
			return []string{"tool", `{"args":["-v","--token",` + strconv.Quote(s) + `,"-y"]}`, "last"}
		},
		"program":  func(s string) []string { return []string{"/usr/bin/curl", "-u", s, "last"} },
		"attached": func(s string) []string { return []string{"mysql", "-p" + s, "last"} },
	}
	quoteMark := regexp.MustCompile(`(\\*)"`) // Windows wants the backslashes before it twice
	quote := map[string]func(arg string) string{
		"Windows": func(arg string) string {
			return `"` + quoteMark.ReplaceAllString(arg, `$1$1\"`) + `"`
		},
		"shell": func(arg string) string { return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'" },
	}
	check := func(t *testing.T, got, secret string, last bool) {
		t.Helper()
		for _, part := range strings.FieldsFunc(secret, func(r rune) bool { return strings.ContainsRune(blanks+`"'\`, r) }) {
			if len(part) > 1 && strings.Contains(got, part) {
				t.Errorf("%q is left of %q in %s", part, secret, got)
			}
		}
		if last && !strings.HasSuffix(strings.TrimRight(got, `"'`), "last") {
			t.Errorf("more than the secret is gone from %s", got)
		}
	}
	for way, args := range ways {
		for _, secret := range secrets {
			a := args(secret)
			last := a[len(a)-1] == "last"
			t.Run(way+"/Linux", func(t *testing.T) { check(t, Args(strings.Join(a, "\x00")), secret, last) })
			for shell, q := range quote {
				line := make([]string, len(a))
				for i := range a {
					line[i] = q(a[i])
				}
				t.Run(way+"/"+shell, func(t *testing.T) { check(t, Command(strings.Join(line, " ")), secret, last) })
				t.Run(way+"/within "+shell, func(t *testing.T) {
					check(t, Args("bash\x00-c\x00"+strings.Join(line, " ")), secret, last)
				})
			}
		}
	}
}

func TestLongCommandsAreCutBetweenWords(t *testing.T) {
	long := strings.Repeat("--password=abc ", 1000)
	if got := Command(long); len(got) > longestKept+len("…") || strings.Contains(got, "abc") {
		t.Errorf("%d bytes: %s", len(got), got)
	}
	// The token does not fit any more, so none of it may be there.
	got := Command(strings.Repeat("--password=abcdefghijklmno ", 148) + "ghp_abcdefghijklmnop0123")
	if strings.Contains(got, "ghp") {
		t.Errorf("half a token is left: %s", got)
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
		{"a\u202eb\u2028c\u0085d\x7fe", 20, "ab c d e"},
		{"Ελλάδα 🙂", 40, "Ελλάδα 🙂"},
	} {
		if got := Clip(c.in, c.max); got != c.want {
			t.Errorf("Clip(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
		}
	}
}

func FuzzCommand(f *testing.F) {
	f.Add(`"C:\a b\x.exe" --token "a \"b" 'c`)
	f.Add("curl -u a:b https://a:b@c/?d=e&code=f")
	f.Fuzz(func(t *testing.T, line string) {
		for _, got := range []string{Command(line), Args(line)} {
			if len(got) > longestKept+len("…") || strings.ContainsAny(got, "\t\r\n\x00") {
				t.Errorf("%q", got)
			}
		}
	})
}

func BenchmarkCommand(b *testing.B) {
	line := `"C:\Program Files\nodejs\node.exe" --max-old-space-size=8192 C:\work\app\node_modules\vite\bin\vite.js --config C:\work\app\vite.config.ts --port 4000 --host 0.0.0.0 --mode development NODE_ENV=development`
	b.SetBytes(int64(len(line)))
	for b.Loop() {
		Command(line)
	}
}
