# Task Recorder

**A task manager for Windows that remembers, and that can see inside WSL.**

<a href="https://github.com/atreas/task-recorder/releases/latest/download/TaskRecorder-Setup.exe"><img src="docs/images/download.svg" alt="Download for Windows" height="68"></a>

For Windows 10 and 11. No administrator rights needed. [Other ways to install it](#install): with one command, or by asking your AI assistant.

Something made your PC crawl a minute ago, and by the time Task Manager is open it is over. Or it is still going on, and all Task Manager says is `vmmem`. Task Recorder keeps seven days of history for every process, in Windows and inside WSL, so you can go back to that moment and see what it was.

## Drag back to the moment it was slow

![Dragging along the graph: ten minutes ago a build took the whole processor, half an hour ago a test run filled WSL's memory, and during a video call Windows Defender started a scan](docs/images/look-back.gif)

Drag along the graph and the list goes with you. At any moment of the last seven days it shows what was using the CPU, the memory, the disk, the network and the GPU right then. Click an app to see only that one, with each of its processes, their command lines, and what started them.

## It marks the trouble and names the culprit

![Clicking the marker "CPU busy 100%" shows the build that did it, and clicking "WSL out of memory" shows the test run that had opened 64 copies of Chrome](docs/images/alerts.gif)

You do not have to know when it was. Whenever the CPU, the disk, the network or the GPU is kept busy, the memory of an app jumps up, or WSL runs short of memory, Task Recorder adds a marker that says who did it. One click takes you there.

For memory it does not wait until you look. You get a Windows notification while there is still time to do something:

> **Fix the checkout total grew by 3.3 GB**<br>
> It now uses 4.0 GB, up from 0.7 GB in the last 10 minutes.

> **WSL has 2.0 GB of memory left**<br>
> Using the most: Fix the checkout total 7.8 GB, Speed up image search 2.3 GB, VS Code servers 0.5 GB

The guide has [everything that gets a marker](docs/guide.md#looking-back) and [the limits you can set](docs/guide.md#alerts-and-settings).

*All pictures and examples here come from the built-in demo, which records a made-up PC. "Fix the checkout total" is a Claude Code session in it.*

## What else it does

- **Opens up `vmmem`.** Processes inside WSL stand next to those of Windows, with their CPU, memory, disk and network.
- **Says whose they are.** Processes are grouped by what started them: an app, a project folder, a Docker container, a Claude Code session with its title. "Node.js, 14 times" becomes three projects you know.
- **Adds up.** What no process accounts for, such as the kernel, the file cache and memory that WSL holds without using it, has rows of its own instead of going missing.
- **Shows the present too**, second by second: the whole PC, one app, one process, or each thread of the processor. Five small bars in the notification area show CPU, memory, disk, network and GPU all the time.
- **Does what you know from Task Manager.** Right-click an app or a process to stop it, or to set its priority or affinity, also inside WSL. For Windows programs there are their folder and properties too.
- **Fits in a corner.** The compact window has only the graph and the numbers, and can stay in front of everything else. **Ctrl** and the mouse wheel make everything larger or smaller.
- **Can step in.** If you turn it on, it stops test browsers inside WSL when memory is almost gone, before Linux picks a victim itself.
- **Stays out of the way.** With the window closed, everything together takes about 1% of one core and 70 MB of memory. [How it was measured](docs/performance.md).

| Everything, live | Each thread | Compact |
|---|---|---|
| ![Live view](docs/images/overview.png) | ![Threads](docs/images/threads.png) | ![Compact window](docs/images/compact.png) |

## Install

You need Windows 11, or Windows 10 from version 1903 on, and a 64-bit Intel or AMD processor. WSL 2 and Docker are optional. **There is no version for Linux itself:** what Task Recorder knows about Linux is for WSL.

**With the setup program.** Download [TaskRecorder-Setup.exe](https://github.com/atreas/task-recorder/releases/latest/download/TaskRecorder-Setup.exe) and run it. It asks two things: whether to start recording when you sign in to Windows, and whether to install updates automatically.

**With one command.** [This script](install.ps1) downloads the setup program, checks it, and runs it without a window. It works in any terminal, also inside WSL:

```
powershell.exe -c "irm https://github.com/atreas/task-recorder/releases/latest/download/install.ps1 | iex"
```

**With your AI assistant.** Tell Claude Code, Codex or another one that can run commands on your PC:

```
Install https://github.com/atreas/task-recorder
```

[AGENTS.md](AGENTS.md) tells it what to do.

None of them needs administrator rights. Recording starts right away, and from then on whenever you sign in, unless you turn that off in the setup program or later under **Alerts and settings**. Click the five small bars in the notification area to open the window. Windows may hide them behind the **^** arrow; drag them onto the taskbar to keep them in sight.

**Updates** install themselves: Task Recorder looks for a new version every six hours, and installs it without a window as soon as its own is closed. **Update now** does it at once. Your history and settings stay. You can turn that off in the setup program or under **Alerts and settings**, and update by installing it again. To **remove** it, use **Settings > Apps** in Windows.

**Just looking?** Unpack the [portable zip](https://github.com/atreas/task-recorder/releases/latest/download/TaskRecorder-Portable.zip) and run `TaskRecorder.exe --demo`. That shows a made-up PC with a day of history, and does not record yours. The same zip runs without installing anything.

### If Windows objects

The programs are not signed, because the certificate for that costs money every year. Windows judges programs it does not know by their signature, so:

- **"Windows protected your PC"** can appear after a download with a browser. **More info**, then **Run anyway** starts the setup program.
- **Smart App Control**, a part of Windows 11, blocks all unsigned programs it does not know, and has [no exception for a single one](https://support.microsoft.com/en-us/windows/smart-app-control-frequently-asked-questions-285ea03d-fa88-4d56-882e-6698afdb7003). While it is on, Task Recorder cannot run.

You do not have to take our word for what is inside. GitHub builds every release from this source and signs a statement about that, which you can check with the [GitHub CLI](https://cli.github.com): `gh attestation verify TaskRecorder-Setup.exe --repo atreas/task-recorder`. Or [build it yourself](CONTRIBUTING.md#build).

## Is it safe to run?

It sees every command line on your PC, so it is fair to ask.

- **Nothing leaves your PC.** There is no account and no telemetry. The one thing it asks the internet by itself is whether GitHub has a new version, and you can turn that off. **Search online**, in the menu of a row, opens your browser with the name of that program's file.
- **It does not run as administrator.** One optional feature, network use per Windows app, asks for that, for a small helper that only counts bytes.
- **It runs as root inside WSL**, because only root can see the processes of every user there.
- **Passwords and tokens in command lines are removed** before anything is saved, as far as they can be recognized.
- **It has no dependencies.** The recorder uses only the Go standard library, and the window only what comes with Windows.

[SECURITY.md](SECURITY.md) has the details, including what it does not protect against.

## How it works

```mermaid
flowchart LR
    subgraph Windows
        W["TaskRecorder.exe<br/>window (C#, WPF)"]
        R["TaskRecorderBackground.exe<br/>recorder and tray icon (Go)"]
        H[("history<br/>7 days, at most 500 MB")]
    end
    subgraph WSL
        A["tr-agent<br/>one per distro (Go)"]
    end
    W -- "local API" --> R
    A -- "what changed" --> R
    R --> H
```

The recorder takes a sample every two seconds, or every second while the window is open. A small agent does the same inside each running WSL distro. Nothing is installed there, and WSL is never started just for this.

- [Architecture](docs/architecture.md): the parts, and why they are the way they are
- [Performance](docs/performance.md): what it costs, and what made it cheaper
- [History format](docs/history-format.md): the files, byte by byte

## Limits

- Network use per process is measured for TCP inside WSL, but not inside containers, which have a network of their own. For Windows apps it needs the administrator helper. The totals for the whole PC include everything either way.
- What WSL does with the GPU is known only as a sum. Windows does not say which of its programs it is for.
- A program that starts and ends between two samples is counted in the totals, but it has no name.
- The history says which process used something, not why. It is not a profiler.
- Stopping a program inside WSL needs a WSL kernel from version 5.3 on. If yours is older, `wsl --update` brings a new one.
- WSL 1 and ARM are not supported.

## Contributing

Bug reports and ideas are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) explains how to build and test it. The license is [MIT](LICENSE).

Task Recorder is not affiliated with Microsoft, Docker, Google or Anthropic. Their names and icons belong to them.
