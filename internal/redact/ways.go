package redact

import (
	"slices"
	"strings"
)

// way is how some programs are given their secrets, beyond what the names of
// their flags tell.
type way struct {
	kind kind
	// The arguments that a secret comes with: "-p" if it is the next one,
	// "-p*" if it is the rest of the same one, and "-*p" if there may be other
	// letters in between, as in curl -su.
	flags []string
}

type kind int

const (
	byFlag     kind = iota
	bareNames       // after its name, without any sign: git config token x
	anyValue        // behind every =
	everything      // anywhere
)

func has(ways []way, k kind) bool {
	return slices.ContainsFunc(ways, func(w way) bool { return w.kind == k })
}

// anywhere applies to all programs.
var anywhere = after("bearer Bearer BEARER")

// wayOf has the programs, and the words within a command, that change what
// follows them.
var wayOf = func(ways map[string]way) map[string]way {
	m := map[string]way{}
	for names, w := range ways {
		for _, name := range strings.Fields(names) {
			m[name] = w
		}
	}
	return m
}(map[string]way{
	"curl":          after("-*u -u* -*U -U* -*b -b* --user --proxy-user --oauth2-bearer"),
	"http https xh": after("-a -a*"), // HTTPie
	"mysql mysqladmin mysqldump mysqlimport mysqlcheck mysqlshow mysqlslap": after("-p*"),
	"mariadb mariadb-admin mariadb-dump mariadb-import":                     after("-p*"),
	"redis-cli": after("-a"),
	"mongo mongosh mongodump mongorestore mongoexport mongoimport": after("-p -p*"),
	"sqlcmd bcp osql": after("-P -P*"),
	"ldapsearch ldapadd ldapmodify ldapdelete ldappasswd ldapwhoami": after("-w -w*"),
	"sshpass":                                after("-p -p*"),
	"plink pscp psftp putty":                 after("-pw"),
	"smbclient":                              after("-U -U*"),
	"psexec psexec64":                        after("-p"),
	"xfreerdp wfreerdp":                      after("/p:*"),
	"schtasks":                               after("/rp /RP"),
	"signtool":                               after("/p /P"),
	"openssl":                                after("-k -K"),
	"7z 7za 7zz":                             after("-p*"),
	"rar unrar winrar":                       after("-p* -hp*"),
	"zip unzip":                              after("-P -P*"),
	"mosquitto_pub mosquitto_sub":            after("-P"),
	"useradd usermod":                        after("-p"),
	"twine":                                  after("-p"),
	"nuget":                                  after("-k"),
	"ngrok":                                  after("authtoken add-authtoken"),
	"powershell pwsh":                        after("-e -E -ec -enc"),
	"login":                                  after("-p -p*"),   // docker login, az login
	"identified":                             after("by BY By"), // SQL
	"set setx config configure create alter": {kind: bareNames},
	"secret secrets":                         {kind: anyValue, flags: []string{"-b", "--body", "--value"}},
	"sqlplus htpasswd convertto-securestring": {kind: everything},
})

func after(flags string) way { return way{flags: strings.Fields(flags)} }

// secretAt returns where a secret starts in arg: at its end if it is the next
// argument, and 0 if there is none.
func (w way) secretAt(arg string) int {
	for _, f := range w.flags {
		if start, ok := strings.CutSuffix(f, "*"); ok {
			if strings.HasPrefix(arg, start) && len(arg) > len(start) {
				return len(start)
			}
		} else if letter, ok := strings.CutPrefix(f, "-*"); ok {
			if strings.HasPrefix(arg, "-") && strings.HasSuffix(arg, letter) {
				return len(arg)
			}
		} else if arg == f {
			return len(arg)
		}
	}
	return 0
}

// programName returns what a program is called in wayOf.
func programName(arg string) string {
	arg = arg[strings.LastIndexAny(arg, `/\`)+1:]
	return strings.TrimSuffix(strings.ToLower(strings.TrimLeft(arg, "$(&")), ".exe")
}
