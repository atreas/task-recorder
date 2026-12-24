# Guide

## The window

**On the left** is the list of what uses your PC. The numbers are averages of the last five seconds, and rows change places only every five seconds, so that you can read them. The stronger the color of a cell, the higher the use.

- **By owner** groups processes by what started them: an app, a project folder, a Docker container, a Claude Code session. **By program** puts all copies of a program together. **By process** lists them one by one.
- **Everything, WSL, Windows** at the top left choose the side.
- Click a column to sort by it.
- **Just start typing** to filter. The first match is selected as you type.

**On the right** is one graph with four lines: CPU, memory, disk and network. Click one of the four boxes above it to hide or show its line.

- **Nothing selected:** it shows the whole PC, with details below.
- **An app selected:** it shows only that app, and its processes below. Click a process for its folder, command line, and what started it.
- The scale always ends at 100%, so that a quiet PC looks quiet. **Zoom graph** fits it to the highest value instead.
- **Threads**, in the CPU box, shows a small graph for each thread of the processor. These are live only and are not kept in the history.

![One app selected](images/app.png)

| Key | |
|---|---|
| Letters, Backspace | Change the filter |
| Up, Down, Page Up, Page Down | Move through the list |
| Esc | One step back: clears the filter, then leaves the process, then the app, then returns to now |
| F5 | Load everything again |

## Looking back

Choose a range from one minute to seven days, then click or drag on the graph. The list and the details show that moment until you press **Now**.

**Jump to** lists the latest events, and **All events** the rest:

| Event | When |
|---|---|
| CPU busy | above 85% for 7 seconds |
| Disk busy | above 150 MB/s for 9 seconds |
| Network busy | above 80% of the speed in the settings for 9 seconds |
| Memory grew | an owner grew within ten minutes by as much as the settings say |
| WSL nearly full | above 92% of its memory for 3 seconds |
| Heavy swapping | WSL moved more than 50 MB/s to or from its swap for 5 seconds |
| WSL not responding | nothing heard from inside WSL for 10 seconds |
| WSL out of memory | Linux stopped a process to get memory back |

The history is limited to seven days and 500 MB. Every sample is kept while there is room. When there is not, the oldest detail goes first, and one-minute averages, with the highest second of each minute, stay until the end.

## Alerts and settings

- **Warn me when WSL has less memory left than** and **when one owner grows by**: a Windows notification, at most every ten and every thirty minutes.
- **Stop Chrome inside WSL when WSL has less left than**: off at first. When Linux runs out of memory it stops whatever it thinks best, which can be your editor's server. This stops Chrome and Chromium before that, on the assumption that a browser under test is easier to lose. It checks twice a second, and stops **all** of them inside WSL.
- **Network speed that counts as 100%**: use the speed of your internet connection rather than that of the cable.
- **Start recording when I sign in to Windows.**
- **Show network per Windows app**: Windows reveals this to administrators only. It asks for permission, and lasts until the recorder restarts.

## Stopping something

Select an app and choose **Stop group…**, or one process and choose **Stop…**. You see the exact list first, and only those processes are stopped, even if new ones have started since. What Windows, WSL and Task Recorder need is left alone. Claude Code itself is only stopped if you pick that one process. Unsaved work in a stopped program is lost.

## Why the numbers differ from other tools

- **CPU** counts a processor that runs above its rated speed as more work, like Task Manager does.
- **WSL cache and unused memory** is what the virtual machine holds but its programs do not use. Task Manager counts it under `vmmem`.
- **Windows kernel and shared memory** and **Linux kernel and short commands** are what is left when everything that has a name is subtracted.

## When something is wrong

- **"Network per Windows app is off"** at the bottom is normal, see above.
- **WSL is missing:** the agent starts within 15 seconds after WSL does. If only background services run in a distro, it leaves again after two minutes so that WSL can shut the distro down.
- **Anything else:** the last lines of `%LOCALAPPDATA%\TaskRecorder\recorder.log` usually say why.

## Removing it

1. Turn off **Start recording when I sign in to Windows**.
2. Right-click the four bars in the notification area and choose **Quit and stop recording**.
3. Delete the two programs, and the folder `%LOCALAPPDATA%\TaskRecorder` with the history.

Nothing stays behind, neither in Windows nor in WSL.
