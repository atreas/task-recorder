# Performance

A monitor that slows the PC down is part of the problem. This is what Task Recorder costs, how that was measured, and which ideas made a difference.

All figures are from one PC: Ryzen 9 5950X (32 threads), Windows 10, about 600 processes in Windows and 230 in WSL. "One core" means 100% of one of the 32 threads.

## What it costs

| | CPU, of one core | Memory |
|---|---|---|
| Recorder, window closed | 0.6% | 60 MB |
| Recorder, window open | 1.3% | 65 MB |
| Agent in WSL, window closed / open | 0.3% / 0.5% | 9 MB |
| Window, 1 minute | 2.6% | 145 MB |
| Window, 1 minute, with every thread | 3.7% | 155 MB |
| Window, 15 minutes | 2.0% | 145 MB |
| Window, 24 hours | 1.1% | 150 MB |

The PC was about 20% busy while this was measured. The same work takes longer on a busy PC, because two threads share a core: at 66%, the window took 4.0% for the last minute instead of 2.6%. With 1,000 processes in WSL instead of 230, the agent goes from 0.3% to 0.4%.

## How it was measured

- **In cycles, not in CPU time.** Windows books CPU time in ticks of 15.6 ms. A program that wakes up for 3 ms each second can be missed, or booked for a whole tick. `QueryProcessCycleTime` counts what the processor really did.
- **Old and new at the same time.** How much a sample costs depends on what else runs on the PC. Two versions are therefore compared side by side over the same seconds.

## What made a difference

### Asking Windows once

The profile of the recorder had one large item. A sample needs the list of all processes, which takes Windows about 10 ms to put together. The sampler also called `GetPerformanceInfo` for four numbers, such as the count of handles. That function makes Windows put the same list together *again*. Three of the numbers can be added up from the list that is already there, and the rest comes from `GlobalMemoryStatusEx`.

| | Before | After |
|---|---|---|
| Machine-wide figures, per sample | 10.6 ms | 0.0006 ms |
| Recorder with a window open | 2.5% | 1.3% |

### Moving a picture instead of drawing lines

The graph flows continuously. Drawing anti-aliased curves for every frame was the largest cost in the window. Now the lines are drawn once a second into a bitmap that is a little wider than the graph, and between seconds the bitmap only slides. It moves by whole pixels, and only when it would move by at least one: about 17 times a second instead of 30, with no visible difference.

### Text without layout

About a hundred numbers in the list change every second. As WPF `TextBlock`s, each of them goes through binding, measuring and arranging before it is drawn. [`NumberCell`](../window/TaskRecorder/Controls/NumberCell.cs) draws its text itself in a cell of fixed size, and `TextCache` keeps recent texts ready to draw, because "0.1%" comes back all the time.

| | Before | After |
|---|---|---|
| 100 changed cells | 9.6 ms | 1.0 to 1.3 ms |
| All details of the PC | 3.3 ms | 0.4 ms |

### Smaller things

- **Only what changed is sent and stored.** The agent keeps `/proc` files open and reports processes that did something, not all of them.
- **Names travel once.** Command lines are long, so the API sends each one the first time only, and again if the name of a row changes.
- **One counter for the total and every thread.** Windows has the load of the whole processor and of each thread as instances of the same counter, and reading all of them takes hardly longer than reading one. So the last minute of every thread is always there, for 0.05 ms per sample.
- **The GPU as one list.** Windows counts each engine for each process, several hundred numbers in all. They come in one call, and their names are read in place, without making strings: 0.5 ms per sample, of about 8.
- **New seconds are appended.** The window does not ask for the whole range again; it merges the new second into the table it has.
- **Long ranges use one-minute copies**, which are about a third of the size.
- **Slower when nobody looks.** Two seconds between samples instead of one.

## What is left

About half of the window's work is WPF turning the picture into pixels. Less would need a different toolkit. In the recorder, most of what remains is Windows putting the process list together, and that costs the same in any language.
