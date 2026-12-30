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
        window[MainWindow] -- "Question" --> feed["Connection/Feed<br/>one loop"]
        feed -- "Model<br/>tables, averages" --> scene[Scene] --> views[Views, Controls]
        views -- "what the user does" --> window
    end
```

## A sample, start to end

1. Every two seconds, or every second while a window is open, `winsample` asks Windows for all processes in **one** call, `NtQuerySystemInformation`. That list has what each of them used so far. Only a new one is opened, once, for its command line and folder.
2. `process.ClassifyAll` gives new processes an owner. It walks up the tree, so a compiler that a script started in a project belongs to that project.
3. Each agent sends its own samples at its own pace. Nothing in one counts before its last line has come, so nobody ever sees half a sample.
4. `history` appends one record with only the processes that changed, and `watch.go` checks whether something is out of the ordinary. The load of each processor thread is not written: `threads.go` keeps the last minute of it in memory.
5. A window that waits at `/api/live` gets the new second.

## Decisions

**One lock.** One mutex guards everything that changes with a sample. Nothing slow happens while it is held: no `wsl.exe`, no Docker, no permission prompt, no network drive. The local disk is touched for two small things, a look at what a new process is and the record of the sample. A finer scheme would be harder to trust and would not be faster, because a sample takes only milliseconds. Two more locks each guard one thing that is slow, writing the small files and reading a long view, and are always taken first.

**The table has to add up.** Windows measures the PC, Linux measures its VM, and both list their processes. The three never agree exactly. [balance.go](../internal/recorder/balance.go) settles that for every step in time: Windows is right about the whole PC, what no process explains gets a row with an honest name, and if processes claim more than was measured, all of them are scaled down. The list of processes inside an app goes through the same account as the list of apps, so the two always agree. An app with more than about 40 processes lists only the largest.

**CPU like Task Manager.** Windows counts CPU *time*, but Task Manager shows CPU *work*, which is higher when the processor runs above its rated speed. The recorder converts all times, those from Linux too, so that the figures can be compared.

**The GPU like Task Manager.** A GPU has engines that work side by side, for 3D or for video. A process uses as much of it as of the engine that it uses most, and the GPU is as busy as its busiest engine; that is [how Task Manager counts](https://devblogs.microsoft.com/directx/gpus-in-the-task-manager/). The users can therefore have more than 100% together, so here nobody is scaled down. Windows has a counter for each process and engine. Programs inside WSL are among them, but all under the process number 0, so WSL gets them as one sum. See [gpu.go](../internal/winsample/gpu.go).

**Two clocks.** The clock of the VM drifts away from that of Windows, above all after sleep. The agent sends its own time, and the recorder looks at how much later each message arrives. A delay can only make that gap look larger, so the smallest gap of the last 30 messages is taken for the real one.

**WSL has to be able to go to sleep.** WSL [follows the programs on the Windows side](https://github.com/microsoft/WSL/blob/master/src/windows/service/exe/Lifetime.cpp) that hold on to a distro, and shuts it down some seconds after the last one, whatever still runs inside. The recorder is such a program because of its agent. Without a rule of its own, a monitor would keep the VM and its gigabytes alive forever. So the recorder counts who else holds on to the distro, and calls the agent back when there has been nobody for two minutes. See `idle` in [distro.go](../internal/recorder/distro.go).

**Text between the agent and the recorder.** One line per message ([agentproto](../internal/agentproto/agentproto.go)). It costs little, can be read in a terminal, and has a fuzz test, because it is where data from one system enters the other.

**A local API, not a shared library.** The window asks questions with HTTP and JSON on `127.0.0.1`. Both sides have that built in, and the demo and the tests use the same door. [SECURITY.md](../SECURITY.md) says how it is locked.

**No dependencies.** The recorder needs about fifty Windows functions. Declaring them takes a few lines each and leaves nothing to audit but this repository.

**.NET Framework 4.8.** It is old, but it is part of Windows. The window is 0.2 MB instead of 70 or more, and nobody has to install a runtime.

**A setup program for one person.** It installs into the profile and needs no administrator, just like the recorder. It is a script for Inno Setup ([setup/TaskRecorder.iss](../setup/TaskRecorder.iss)), which makes one file of 6 MB that can update, remove, and run without a window. [install.ps1](../install.ps1) only downloads, checks and starts it, so there is a single way in which files get on a PC.

**Updates use the same way.** [update](../internal/update/update.go) finds the latest release, checks the setup program and runs it, and the setup program ends the recorder and starts the new one. Whether to do that is one value in the registry, because the setup program asks about it too. The setup program waits until the new recorder really runs. If it does not, it puts the old one back and starts that, because only a recorder that runs can ever get a better version.

**One way through the window.** Whatever the user does changes a `Selection` or a `Look`, and ends in one method. That asks the feed for what is missing and gives every part of the window the same new `Scene` to show. The feed is a single loop that compares what is wanted with what is there and gets the most important missing thing, so a request that fails, or a question that changes in the middle of one, needs no special case.

**The demo is the real program.** `--demo` replaces only what measures ([internal/demo](../internal/demo)): the made-up PC goes through the same recorder, history, events and API. It is also the end-to-end test.

## Where to look

| To change | Look at |
|---|---|
| what a process is called, or who owns it | `internal/process/linux.go`, `windows.go`, with table tests next to them |
| when an event or a warning appears | `internal/recorder/watch.go`, `events.go` |
| what is measured | `internal/winsample`, `cmd/wsl-agent` |
| what is hidden in command lines | `internal/redact`, with a table of examples in its tests |
| how it updates itself | `internal/update` |
| what the setup program does | `setup/TaskRecorder.iss`, with `setup/test.ps1` |
| when the window asks for what | `window/TaskRecorder/Connection/Feed.cs` |
| averages, and the order of the list | `window/TaskRecorder/Model` |
| how large the parts of the window are, and the compact one | `window/TaskRecorder/MainWindow.Layout.cs`, `Controls/SplitPanel.cs` |
| what can be done with a row | `window/TaskRecorder/Views/RowMenu.cs`, `internal/recorder/tune.go`, `stop.go` |
| what a part of the window says | `window/TaskRecorder/Views` |
| the graph | `window/TaskRecorder/Controls/UsageGraph.cs`, `FlowingChart.cs` |
