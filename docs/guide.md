# Guide

## The window

**On the left** is the list of what uses your PC. The numbers are averages of the last five seconds, and rows change places only every five seconds, so that you can read them. The stronger the color of a cell, the higher the use.

- **By owner** groups processes by what started them: an app, a project folder, a Docker container, a Claude Code session. **By program** puts all copies of a program together. **By process** lists them one by one.
- **Everything, WSL, Windows** at the top left choose the side.
- Click a column to sort by it.
- **Just start typing** to filter. The first match is selected as you type. The filter stays when you switch to programs or processes.
- **Right-click** a row for [what you can do with it](#what-you-can-do-with-a-row).

**On the right** is one graph with five lines: CPU, memory, disk, network and GPU. Click one of the five boxes above it to hide or show its line.

- **Nothing selected:** it shows the whole PC, with details below.
- **An app selected:** it shows only that app, and its processes below. Click a process for its folder, command line, and what started it.
- The scale always ends at 100%, so that a quiet PC looks quiet. **Zoom graph** fits it to the highest value instead.
- **Threads**, in the CPU box, adds a small graph for each thread of the processor. They always show the last 60 seconds of the whole PC. Older ones are not kept.

![One app selected](images/app.png)

| Key | |
|---|---|
| Letters, Backspace | Change the filter |
| Up, Down, Page Up, Page Down | Move through the list |
| Enter, in the list of processes | Show the details of the selected one |
| Left, Right, Page Up, Page Down, on the graph | Move through time |
| Menu key, on a row | The same as a right-click |
| Esc | One step back: clears the filter, then leaves the process, then the app, then returns to now. In the compact window: returns to now, then to the whole window |
| F11 | Switch between the compact and the whole window |
| Ctrl and the mouse wheel, Ctrl and + or − | Make everything larger or smaller |
| Ctrl and 0 | The normal size again |
| F5 | Load everything again |

Tab gets you everywhere else. A screen reader is told the numbers too, also those in the graph.

### Making room

Drag the bar between the list and the graph, or the one below the graph, to resize what is next to it. If you drag it far enough, that part disappears. It comes back when you drag the bar away from the edge again or click on it. If you type while the list is hidden, it comes back too, with the filter. A double-click on a bar brings back the usual sizes.

### The compact window

**Compact**, or F11, leaves only the five boxes and the graph, in a small window with a size and place of its own. It keeps showing the app that you had selected. Clicking and dragging on the graph work as usual. Right-click it to keep it **always on top**. The button that appears in the corner when you point at the window, or Esc, brings back the whole one.

![The compact window](images/compact.png)

## Looking back

Choose a range from one minute to seven days, then click on the graph or drag along it. The list, the details and the numbers all show that moment, and stand still. At the top of the graph is which moment it is, next to **Back to now**, which lets everything go on.

![Dragging along the graph](images/look-back.gif)

A long range has fewer points than seconds: one for every four minutes in 24 hours, and one for every half hour in seven days. **Highest** still finds the busiest moment of the whole PC, for CPU, disk, network and GPU. For an app it is the highest of these points, so a short spike looks smaller than it was. Choose a shorter range to see its real height.

### Events

Task Recorder notices by itself when something is out of the ordinary, and who did most of it. The line below the buttons at the top lists the latest of these events, and **All events** the rest. A click shows the moment when it was in full swing, with the culprit selected. **Clear** removes all events from the list. The history stays, and what happens after that is listed again.

![Clicking on events](images/alerts.gif)

| Event | When |
|---|---|
| CPU busy | above 85% for 7 seconds |
| Disk busy | above 150 MB/s for 9 seconds |
| Network busy | above 80% of the speed in the settings for 9 seconds |
| GPU busy | above 85% for 7 seconds |
| Memory grew | an owner grew within ten minutes by as much as the settings say |
| WSL nearly full | above 92% of its memory for 3 seconds |
| Heavy swapping | WSL moved more than 50 MB/s to or from its swap for 5 seconds |
| WSL not responding | nothing heard from inside WSL for 10 seconds |
| WSL out of memory | Linux stopped a process to get memory back |

The history is limited to seven days and 500 MB. Every sample is kept while there is room. When there is not, the oldest detail goes first, and one-minute averages, with the highest second of each minute, stay until the end.

## Alerts and settings

Trouble with memory also comes as a Windows notification, because there may still be time to do something. A click on it opens the window.

- **Warn me when WSL has less memory left than**: once, and again each time only half as much is left. The notification says who uses the most. How much it is at first depends on the memory of your PC. You also hear about it when WSL did run out, and what Linux stopped.
- **Warn me when one owner grows, within 10 minutes, by**: 3 GB at first. At most every thirty minutes for the same owner.
- **Stop Chrome inside WSL when WSL has less left than**: off at first. When Linux runs out of memory it stops whatever it thinks best, which can be your editor's server. This stops Chrome and Chromium before that, on the assumption that a browser under test is easier to lose. It checks twice a second, and stops **all** of them inside WSL.
- **Network speed that counts as 100%**: use the speed of your internet connection rather than that of the cable.
- **Start recording when I sign in to Windows**: the same switch as in the setup program. Windows has one too, under **Startup apps**. If you turn it off there, it is off here as well.
- **Install updates automatically**: on at first, see [below](#updating). The portable copy does not have it.
- **Graph**, **Line thickness** and **Fill the area below the lines**: how the graph looks. **Smooth** draws curves, **Straight** straight lines from value to value, and **Steps** keeps each value until halfway to the next. You see the difference at once, and **Cancel** takes it back.
- **Size of everything**: the same as Ctrl and the mouse wheel.
- **Show network per Windows app**: Windows reveals this to administrators only. It asks for permission, and lasts until the recorder restarts.

## What you can do with a row

Right-click an app, a program or a process. What does not apply to it is left out.

| | |
|---|---|
| **Stop…** | See [below](#stopping-something) |
| **Set priority** | Who goes first when the processor is busy. A mark shows what it is now. Inside WSL this sets the *nice* value. |
| **Set affinity…** | Which threads of the processor it may use |
| **Open file location**, **Properties** | Of the program's file in Windows |
| **Search online** | Opens your browser and searches Google for the name of the file, without its path |
| **Copy command** | Of a process, as it was started |

Priority and affinity apply to all processes that the row stands for at that moment. They last until those end. What such a process starts later inherits both, except that Windows does not pass on a priority above normal. Windows does not allow it for programs that run as administrator. "Realtime" is missing on purpose: it can keep the mouse, the keyboard and the disks from working.

## Stopping something

Select an app and choose **Stop group…**, or one process and choose **Stop…**. You see the exact list first, and only those processes are stopped, even if new ones have started since. What Windows, WSL and Task Recorder need is left alone. Claude Code and its MCP servers are only stopped if you pick that one process. Unsaved work in a stopped program is lost.

## Why the numbers differ from other tools

- **CPU** counts a processor that runs above its rated speed as more work, like Task Manager does.
- **Disk** of a Windows app is all that it reads and writes, also from the cache and to other programs. Windows tells only administrators how much of it reaches the disk. The total is what the disks really did, and if all apps together claim more than that, each of them is scaled down.
- **WSL cache and unused memory** is what the virtual machine holds but its programs do not use. Task Manager counts it under `vmmem`.
- **Windows kernel and shared memory** and **Linux kernel and short commands** are what is left when everything that has a name is subtracted.

## When something is wrong

- **"Network per Windows app is off"** at the bottom is normal, see above.
- **"Nothing is being recorded"** means that the recorder does not run. **Start recording** starts it. If that happens after every restart of the PC, turn on **Start recording when I sign in to Windows**.
- **WSL is missing:** it appears within 15 seconds after it was started, and a second distro within a minute. If no Windows program, such as a terminal or VS Code, has used a distro for two minutes, the recorder leaves it, even if services still run inside. Otherwise WSL could never shut it down. If you come back before WSL has done that, it can take three minutes until the distro appears again.
- **Anything else:** the last lines of `recorder.log` in `%LOCALAPPDATA%\TaskRecorder` usually say why. Errors of the window are in `window.log` next to it.

## Updating

Task Recorder looks for a new version one minute after it starts and every six hours from then on. It installs it without a window or a question, which interrupts the recording for a few seconds. While its window is open it waits: a line at the top says that a new version is ready, and it is installed as soon as you close the window. **Update now** in that line does it at once, and opens the window again. The compact window says it in its title, and has the update in its right-click menu. **Check for updates** in the settings looks without waiting for the six hours. `recorder.log` says when it has updated, and why it could not. It does not know about a proxy that is set in Windows, so behind one, update as described below.

If you have turned that off, **Check for updates** still works. You can also run the setup program of the [latest release](https://github.com/atreas/task-recorder/releases/latest), or the command from the [README](../README.md#install), again. Either way, your history, your settings and your choices stay as they are.

With the portable zip:

1. Right-click the five bars in the notification area and choose **Quit and stop recording**.
2. Replace both programs with the new ones, in the same folder.
3. Start `TaskRecorder.exe`.

## Removing it

Use **Settings > Apps** in Windows. It asks whether to delete the history and your settings as well.

With the portable zip:

1. Turn off **Start recording when I sign in to Windows**.
2. Right-click the five bars in the notification area and choose **Quit and stop recording**.
3. Delete the two programs, and the folder `%LOCALAPPDATA%\TaskRecorder` with the history.

Nothing else stays behind, neither in Windows nor in WSL. Only the last demo may still be in the temporary folder of Windows.
