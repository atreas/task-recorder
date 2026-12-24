package process

import (
	"strings"

	"github.com/atreas/task-recorder/internal/history"
)

// folderName names a project by its folder. A git worktree is named together
// with the folder that holds the worktrees: "fix-login (shop)".
func folderName(path string) string {
	parts := strings.Split(strings.TrimRight(strings.ReplaceAll(path, `\`, "/"), "/"), "/")
	name := strings.TrimPrefix(parts[len(parts)-1], ".")
	if len(parts) > 1 {
		if project, ok := worktreesOf(parts[len(parts)-2]); ok {
			return name + " (" + project + ")"
		}
	}
	return name
}

// worktreesOf recognizes folders like "shop-worktrees" and "shop-wt".
func worktreesOf(folder string) (project string, ok bool) {
	for _, suffix := range []string{"worktrees", "-wt"} {
		if p, found := strings.CutSuffix(folder, suffix); found {
			return strings.TrimSuffix(p, "-"), true
		}
	}
	return "", false
}

// Project names the project that p works on, or returns "".
func (p *Proc) Project() string {
	if p.Source == history.Windows {
		return folderName(p.Cwd)
	}
	return linuxProject(p.Cwd, p.GitRoot)
}

func linuxProject(cwd, gitRoot string) string {
	if strings.Count(gitRoot, "/") > 2 { // deeper than /home/<user>
		return folderName(gitRoot)
	}
	parts := strings.Split(strings.Trim(cwd, "/"), "/")
	if len(parts) < 3 {
		return ""
	}
	switch {
	case parts[0] == "home":
		if _, ok := worktreesOf(parts[2]); ok && len(parts) >= 4 {
			return folderName(strings.Join(parts[:4], "/"))
		}
		return folderName(parts[2])
	case parts[0] == "mnt" && len(parts[1]) == 1 && !strings.EqualFold(parts[2], "windows"):
		return parts[2]
	}
	return ""
}
