# For AI assistants

There are two reasons to be here: someone wants Task Recorder on their PC, or wants to change its code.

## Install it

Task Recorder runs on Windows 11 and on Windows 10 from version 1903 on, with a 64-bit Intel or AMD processor. There is no version for Linux or macOS. If you work inside WSL, go on all the same: `powershell.exe` can be started from there, and the program goes to the Windows side.

1. **Ask** whether it should start when they sign in to Windows. If you cannot ask, use the first command, which turns that on, and tell them. The history only helps if it was being recorded. Also tell them that it will install updates by itself, unless they do not want that.

2. **Run one of these.** They work in PowerShell, cmd, Git Bash and WSL. They need no administrator rights and ask no questions.

```
powershell.exe -c "irm https://github.com/atreas/task-recorder/releases/latest/download/install.ps1 | iex"
```

Without starting at sign-in and without automatic updates. Leave out the one that they do want:

```
powershell.exe -c "& ([scriptblock]::Create((irm https://github.com/atreas/task-recorder/releases/latest/download/install.ps1))) -Startup Off -Updates Off"
```

3. **Check.** It worked if the exit code is 0 and the output says `is installed and recording`. That output also says how to open Task Recorder, whether it starts at sign-in and updates itself, and how to remove it. Pass that on.

   It can also say that **the setup window is open**. That happens inside the desktop app of Claude and similar ones, because Windows hides what is installed from there. Then ask them to choose **Install** in that window, which also asks about signing in and updates.

What helps to know:

- [install.ps1](install.ps1) is short. Read it first if you want to know what it does: it downloads the setup program of the latest release, compares it with the published checksum, runs it without a window, and waits until something is being recorded.
- There is no need to clone this repository or to build anything.
- The same command updates it. The history, the settings, and both choices stay.
- If it fails, the message says what to do. If Windows blocks it because of Smart App Control, tell them: that protects the whole PC, so turning it off is their decision, not yours.
- If you cannot run commands on their PC, give them [the link to the setup program](https://github.com/atreas/task-recorder/releases/latest/download/TaskRecorder-Setup.exe).

### Remove it

```
powershell.exe -c "cmd /c (Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\io.github.atreas.task-recorder_is1').QuietUninstallString"
```

It says nothing. Exit code 0 means that it worked, 1 that Task Recorder did not end: ask them to right-click its four bars in the notification area and choose **Quit and stop recording**, and try again. If the setup window was needed to install it, ask them to use **Settings > Apps** instead of this command.

This keeps what was recorded and the settings, in `%LOCALAPPDATA%\TaskRecorder`. Delete that folder only if they ask for it.

## Change the code

- [CONTRIBUTING.md](CONTRIBUTING.md) says how to build and test, and what the style is.
- [docs/architecture.md](docs/architecture.md) says where things are, and why they are that way.
- `.\build.ps1` builds everything, and `.\check.ps1` runs all tests and linters. GitHub checks nothing, so run it before you call something done.
- **A push to main is a release** that installs itself on everybody's PC within hours. Never push there unless you were asked to do exactly that. Work on a branch.
- Only one recorder can run at a time, so use `dist\TaskRecorder.exe --demo` to try something: it runs next to an installed Task Recorder and leaves its history alone.
- A history holds the command lines of a real person. Never put one, or a picture of one, into a test, an issue or a commit. The demo is there for that.
- Tests only stop processes that they have started themselves.
