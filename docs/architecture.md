# Architecture

Three programs, each small and with one job.

| | Written in | Runs | Does |
|---|---|---|---|
| `TaskRecorderBackground.exe` | Go | always | samples Windows, collects from WSL, keeps the history, tray icon, local API |
| `tr-agent`, embedded in it | Go | in every running WSL distro, as root | reports what changed in `/proc` |
| `TaskRecorder.exe` | C#, WPF | while you look | draws |

Recording has to go on when nobody is looking, so it is separate from the window. The window can be closed, or crash, without a gap in the history, and its memory is given back.

```mermaid
flowchart TB
    subgraph wsl["WSL distro"]
        proc["/proc, sock_diag, cgroups"] --> agent[cmd/wsl-agent]
    end
    subgraph bg["TaskRecorderBackground.exe"]
        nt["Windows API"] --> winsample[internal/winsample]
        winsample --> recorder[internal/recorder]
        wslpkg[internal/wsl] --> recorder
        recorder --> history[internal/history]
        recorder --> tray[internal/tray]
        process["internal/process<br/>who owns what"] -.-> recorder
    end
    agent -- "agentproto over stdout" --> wslpkg
    history <--> files[(files)]
    recorder <-- "HTTP on 127.0.0.1, with a key" --> feed
    subgraph win["TaskRecorder.exe"]
        feed[Feed] --> model["Model<br/>tables, averages, order"] --> views["MainWindow, Controls"]
    end
```

## A sample, start to end

1. Every two seconds, or every second while a window is open, `winsample` asks Windows for all processes in **one** call, `NtQuerySystemInformation`. That list has everything needed for every process, without opening a single one.
2. `process.Classify` gives new processes an owner. It walks up the tree, so a compiler that a script started in a project belongs to that project.
3. Each agent sends its own samples at its own pace. They get a Windows timestamp when they arrive, because the clock of the VM drifts after sleep.
4. `history` appends one record with only the processes that changed, and `events` checks whether something is out of the ordinary.
5. A window that waits at `/api/live` gets the new second.

## Decisions

**One lock.** One mutex guards everything that changes with a sample. Nothing slow happens while it is held: no `wsl.exe`, no Docker, no permission prompt. A finer scheme would be harder to trust and would not be faster, because a sample takes only milliseconds.

**The table has to add up.** Windows measures the PC, Linux measures its VM, and both list their processes. The three never agree exactly. `balance.go` compares them for every step in time: what no process explains gets a row with an honest name, and what processes claim beyond the measured total is scaled down.

**CPU like Task Manager.** Windows counts CPU *time*, but Task Manager shows CPU *work*, which is higher when the processor runs above its rated speed. The recorder converts all times, those from Linux too, so that the figures can be compared.

**Text between the agent and the recorder.** One line per message ([agentproto](../internal/agentproto/agentproto.go)). It costs little, can be read in a terminal, and has a fuzz test, because it is where data from one system enters the other.

**A local API, not a shared library.** The window asks questions with HTTP and JSON on `127.0.0.1`. Both sides have that built in, and the demo and the tests use the same door. [SECURITY.md](../SECURITY.md) says how it is locked.

**No dependencies.** The recorder needs about fifty Windows functions. Declaring them takes a few lines each and leaves nothing to audit but this repository.

**.NET Framework 4.8.** It is old, but it is part of Windows. The window is 0.2 MB instead of 70 or more, and nobody has to install a runtime.

**The demo is the real program.** `--demo` replaces only what measures ([internal/demo](../internal/demo)): the made-up PC goes through the same recorder, history, events and API. It is also the end-to-end test.

## Where to look

| To change | Look at |
|---|---|
| what a process is called, or who owns it | `internal/process/linux.go`, `windows.go`, with table tests next to them |
| when an event or a warning appears | `internal/recorder/events.go`, `watch.go` |
| what is measured | `internal/winsample`, `cmd/wsl-agent` |
| the list, its averages and its order | `window/TaskRecorder/Model` |
| the graph | `window/TaskRecorder/Controls/UsageGraph.cs`, `FlowingChart.cs` |
