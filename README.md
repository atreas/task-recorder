# Task Recorder

**A task manager for Windows that remembers, and that can see inside WSL.**

[![CI](https://github.com/atreas/task-recorder/actions/workflows/ci.yml/badge.svg)](https://github.com/atreas/task-recorder/actions/workflows/ci.yml)

Something made your PC crawl a minute ago, and by the time Task Manager is open it is over. Or it is still going on, and all Task Manager says is `vmmem`. Task Recorder keeps seven days of history for every process on both sides, so you can go back to that moment and see what it was.

![Looking back at the moment WSL ran out of memory](docs/images/looking-back.png)

*Every screenshot here comes from the built-in demo, which records a made-up PC.*

## What it does

- **Goes back in time.** Click or drag on the graph and the list shows what ran then, up to seven days ago. It marks spikes, sudden memory growth and WSL running out of memory by itself, and you can jump straight to them.
- **Opens up `vmmem`.** Processes inside WSL stand next to those of Windows, with their CPU, memory, disk and network.
- **Says whose they are.** Processes are grouped by what started them: an app, a project folder, a Docker container, a Claude Code session with its title. "Node.js, 14 times" becomes three projects you know.
- **Adds up.** What no process accounts for, such as the kernel, the file cache and memory that WSL holds without using it, has rows of its own instead of going missing.
- **Can step in.** It warns you before WSL runs out of memory. If you turn it on, it also stops test browsers inside WSL before Linux picks a victim itself.
- **Stays out of the way.** With the window closed, everything together takes about 1% of one core and 70 MB of memory. [How it was measured](docs/performance.md).

| Everything, live | Each thread |
|---|---|
| ![Live view](docs/images/overview.png) | ![Threads](docs/images/threads.png) |

## Try it

1. Download the zip from [Releases](../../releases) and unpack it anywhere. Keep the two programs in the same folder.
2. To look around first, run `TaskRecorder.exe --demo`. It shows a made-up PC with a day of history, and does not record yours.
3. Run `TaskRecorder.exe` to start recording. Four small bars in the notification area show CPU, memory, disk and network from then on. Click them to open the window.
4. Turn on **Alerts and settings > Start recording when I sign in to Windows**, so that the history is there when you need it.

Windows may warn that it does not know the publisher, because the programs are not signed with a paid certificate. You can check that GitHub built them from this source with `gh attestation verify (Get-Item TaskRecorder-*.zip) --repo atreas/task-recorder`, or [build them yourself](CONTRIBUTING.md#build).

**You need** 64-bit Windows 11, or Windows 10 from version 1903 on. There is nothing else to install: the .NET Framework 4.8 it uses is part of those. WSL 2 and Docker are optional. [The guide](docs/guide.md) explains the rest, and how to remove it.

## Is it safe to run?

It sees every command line on your PC, so it is fair to ask.

- **Nothing leaves your PC.** There is no account, no telemetry and no update check.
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
- A program that starts and ends between two samples is counted in the totals, but it has no name.
- The history says which process used something, not why. It is not a profiler.
- Stopping a program inside WSL needs a WSL kernel from version 5.3 on. If yours is older, `wsl --update` brings a new one.
- WSL 1 and ARM are not supported.

## Contributing

Bug reports and ideas are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) explains how to build and test it. The license is [MIT](LICENSE).

Task Recorder is not affiliated with Microsoft, Docker, Google or Anthropic. Their names and icons belong to them.
