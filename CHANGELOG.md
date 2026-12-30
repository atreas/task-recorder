# Changelog

This project follows [semantic versioning](https://semver.org).

## 1.3.1, 2026-12-30

- **Back to now** and the time that you are looking at lie on the graph itself, as in the compact window, and only while you look back. They no longer take a line of their own

## 1.3.0, 2026-12-30

- **Back to now** is right above the graph, next to the time that you are looking at, so that it is clear why the list stands still
- A compact window with only the numbers and the graph, if you like always on top
- The bars between the list, the graph and the details go all the way: a part that gets too small disappears, and comes back with a click
- Ctrl and the mouse wheel make everything larger or smaller
- The menu of a row has more of what Task Manager has: priority, affinity, properties and searching online. Priority and affinity work inside WSL too
- The settings have a choice of line thickness and graph style
- A new version is installed as soon as you close the window, or right away with **Update now**. **Check for updates** is in the settings
- The icon has a fifth bar, for the GPU
- What the window needs to start no longer counts as the usual cost of Task Recorder

## 1.2.0, 2026-12-28

- The GPU is the fifth thing that is recorded, next to CPU, memory, disk and network: for the whole PC and for each app, in the graph, the list, the history and the notification area
- An event says when the GPU was kept busy, and by whom
- What WSL does with the GPU is shown too, as one sum. Windows does not say which of its programs it is for
- The PC's details show each graphics card and how much of its memory is in use

## 1.1.0, 2026-12-25

The first release to download.

- A setup program, with two questions: whether to start when you sign in to Windows, and whether to install updates automatically
- It keeps itself up to date
- Installing with one command, which AI assistants can use too
- An app and its processes always show the same numbers. For the disk, the processes could show much more than their app
- A click on an event shows the moment when it was in full swing, not the second it began
- **Clear** empties the list of events
- The tooltip in the notification area shows memory in GB
- Task Recorder knows when starting at sign-in was turned off in Windows itself
- A new process of the app you are looking at appears right away
- The demo has a day worth looking at, and shows all of it from the start

## 1.0.0, 2026-12-25

First public version of the source.

- Records every process in Windows and WSL 2, for seven days or 500 MB
- Groups processes by app, project folder, Docker container and Claude Code session
- Finds spikes, sudden memory growth, heavy swapping and WSL running out of memory, and jumps to them
- Warnings, and optionally stopping test browsers before WSL runs out of memory
- Live graph for the PC, an app or a process, and for each thread of the processor
- Tray icon with four live bars
- Demo with a made-up PC
