package process

import (
	"regexp"
	"strings"
)

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

var (
	// Better names than the ones in the programs themselves.
	windowsPrograms = map[string]string{
		"code.exe": "VS Code", "chrome.exe": "Google Chrome", "msedge.exe": "Microsoft Edge", "msmpeng.exe": "Windows Defender",
		"explorer.exe": "Windows Explorer", "vmmem": "WSL virtual machine", "vmmemwsl": "WSL virtual machine",
		"java.exe": "Java", "javaw.exe": "Java", "node.exe": "Node", "python.exe": "Python", "pythonw.exe": "Python",
		"powershell.exe": "PowerShell", "cmd.exe": "Command Prompt", "memory compression": "Memory compression",
	}

	// Programs that belong to the project they run in.
	devRuntimes = set("node.exe", "java.exe", "javaw.exe", "python.exe", "pythonw.exe", "bun.exe", "deno.exe", "php.exe",
		"ruby.exe", "go.exe", "gradle.exe", "dotnet.exe", "coldfusion.exe", "git.exe", "esbuild.exe")

	// Programs that only launch others; what they start owns itself.
	launchers = set("explorer.exe", "services.exe", "svchost.exe", "wininit.exe", "winlogon.exe", "userinit.exe",
		"sihost.exe", "taskeng.exe", "system", "runtimebroker.exe", "smss.exe", "")

	shells = set("bash.exe", "sh.exe", "cmd.exe", "powershell.exe", "pwsh.exe", "conhost.exe", "openconsole.exe")

	// Windows stops with a blue screen, or the desktop goes, without these.
	vital = set("csrss.exe", "lsass.exe", "dwm.exe")

	ownProcesses = set("taskrecorder.exe", "taskrecorderbackground.exe")
)

// IsDevRuntime says whether programs with this image name are named after the
// project they work on.
func IsDevRuntime(image string) bool { return devRuntimes[strings.ToLower(image)] }

func (p *Proc) nameWindows() {
	if n := windowsPrograms[strings.ToLower(p.Name)]; n != "" {
		p.Program = n
	} else if p.Program == "" {
		p.Program = strings.TrimSuffix(p.Name, ".exe")
	}
}

func (p *Proc) ownWindows() {
	name, exe := strings.ToLower(p.Name), strings.ToLower(p.Exe)
	const extensions = `\.vscode\extensions\`
	switch {
	case name == "vmmem" || name == "vmmemwsl":
		p.own(OwnerVM, "WSL")
		return
	case ownProcesses[name] || p.Parent != nil && p.Parent.Owner == OwnerRecorder:
		p.own(OwnerRecorder, "Task Recorder")
		return
	}
	if s := p.inheritedSession(); s != "" {
		p.own(KindSession+":"+s, "")
		return
	}
	switch {
	case name == "msmpeng.exe" || name == "nissrv.exe" || name == "mpdefendercoreservice.exe":
		p.own(OwnerDefender, "Windows Defender")
		return
	case strings.HasPrefix(name, "wsl") || name == "vmcompute.exe" || name == "vmwp.exe":
		p.own(OwnerWSLHost, "WSL helpers")
		return
	case name == "code.exe" || strings.Contains(exe, extensions) || strings.Contains(strings.ToLower(p.Cmd), extensions):
		p.own(OwnerVSCode, "VS Code")
		return
	case strings.Contains(exe, `\docker\`) || strings.HasPrefix(name, "com.docker") || strings.HasPrefix(name, "docker"):
		p.own(OwnerDockerWin, "Docker Desktop")
		return
	case devRuntimes[name] && p.GitRoot != "":
		p.ownBy(KindProject, folderName(p.GitRoot))
		return
	}
	if a := p.Parent; a != nil && !launchers[strings.ToLower(a.Name)] && a.Owner != "" && a.Owner != OwnerWindows && p.sameApp(a) {
		p.own(a.Owner, a.OwnerName)
		return
	}
	if p.partOfWindows(name, exe) {
		p.own(OwnerWindows, "Windows")
		return
	}
	p.ownBy(KindProgram, p.Program)
}

func (p *Proc) partOfWindows(name, exe string) bool {
	if devRuntimes[name] || name == "cmd.exe" || name == "powershell.exe" {
		return false
	}
	switch name {
	case "memory compression", "registry", "secure system":
		return true
	}
	return p.PID <= 4 || p.Exe == "" && p.WinSession == 0 || inWindowsFolder(exe)
}

var windowsFolder = regexp.MustCompile(`^[a-z]:\\windows\\`)

func inWindowsFolder(exe string) bool { return windowsFolder.MatchString(exe) }

// sameApp says whether p belongs to the app that started it, rather than being
// another app opened from it, like a browser opened by a launcher.
func (p *Proc) sameApp(parent *Proc) bool {
	name, exe := strings.ToLower(p.Name), strings.ToLower(p.Exe)
	return exe == "" || shells[name] || devRuntimes[name] || inWindowsFolder(exe) ||
		p.Program == parent.Program || installFolder(exe) == installFolder(strings.ToLower(parent.Exe))
}

var installed = regexp.MustCompile(`^[a-z]:\\(?:program files(?: \(x86\))?|programdata|users\\[^\\]+\\appdata\\(?:local|roaming|locallow)(?:\\programs)?)\\[^\\]+`)

// installFolder is the folder an app was installed to, or else the one its
// program is in.
func installFolder(exe string) string {
	if m := installed.FindString(exe); m != "" {
		return m
	}
	if i := strings.LastIndexByte(exe, '\\'); i > 0 {
		return exe[:i]
	}
	return exe
}
