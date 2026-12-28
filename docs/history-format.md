# History format

The history is a folder of small files, `%LOCALAPPDATA%\TaskRecorder\history`. The code is in [internal/history](../internal/history); [codec.go](../internal/history/codec.go) reads and writes the records.

## Files

One *segment* holds up to an hour of one *source*: `@win` for Windows, or the name of a WSL distro, which cannot have an `@`.

| Name | What it is |
|---|---|
| `<source>_<start>_live.seg` | being written, not compressed |
| `<source>_<start>_<end>.raw.gz` | finished, every sample |
| `<source>_<start>_<end>.min.gz` | the same time, one tick per minute |
| `*.tmp` | half-written; removed at the next start |

Times are Unix milliseconds. The two finished copies are made when a segment ends, or at the next start after a crash, and only then is the live file removed. For a moment all three can be there, so a reader takes one form of each segment.

Files older than seven days are deleted. Their age is counted from the last full hour that was recorded, not from the clock of the PC: a clock that is wrong for a while must not cost the history. If the folder is above 500 MB, the oldest `.raw.gz` files go first, then the oldest `.min.gz`.

## Records

A segment is a list of records, and every number in it is an unsigned varint. A text is its length in bytes, then UTF-8.

```
record  = length  kind  body          length counts kind and body, at most 16 MB
kind    = 'D' (definition) | 'T' (tick) | 'G' (GPU)
```

A reader skips the kinds that it does not know. It stops at the first record that is damaged or cut off, and keeps everything before it. A crash therefore loses a few seconds at most.

### Definition

Introduces a process, once per segment. After that it is only an index.

```
D  index  PID  parentPID  start(ms)
   name  program  command  folder  ownerKey  ownerName  chain  executable
   startID                            may be absent
```

The start of a process inside WSL is an estimate, because the clocks of the two systems differ, and another one each time the agent starts. There `startID` identifies the process: a hash of the boot ID of Linux in the upper 32 bits, and the start in ticks of 10 ms since then in the lower ones. On Windows it is 0, and the start is exact.

The same index can be defined again when something about the process changed, such as its owner.

### Tick

What happened between two samples.

```
T  distance  length                   ms from the end of the previous tick; ms this one covers
   n  total * n
   m  entry * m
   k  index * k                       processes that ended
   (index  ran)*                      only in one-minute copies, up to the end of the record

entry = (distance to the previous index << 5 | bits)  value for each bit that is set
bits  = 1 CPU (µs) | 2 memory (KB) | 4 swap (KB) | 8 disk (bytes) | 16 network (bytes)
```

Entries are sorted by index, so the distances are small and most of them fit into one or two bytes. A process that did almost nothing is left out of the tick, and its use is carried over to the next one that has it. Thousands of tiny commands never use enough to get a definition; they still count in the totals.

In a one-minute copy, a process that was there for less than the whole minute is listed with the ms it ran. Without that, everything that ran at some time in the minute would seem to have run side by side.

### GPU

What the GPU did in the tick that follows. Since version 1.2; earlier versions skip it, and read everything else.

```
G  used(µs)  peak                      peak only in one-minute copies, else 0
   (distance to the previous index  used(µs))*     up to the end of the record
```

The engines of a GPU work side by side. `used` is the time of the busiest one: for the whole GPU, or for one process. The processes can therefore have more than the GPU as a whole. `peak` is the highest second, in µs per second. Without this record, the GPU was not measured in that tick, which is not the same as 0.

### Totals

| Source | In this order |
|---|---|
| `@win` | CPU µs, memory KB, disk bytes, network bytes, installed memory KB, processor threads, busy time of the busiest disk in 1/100 % |
| distro | CPU µs, memory KB, disk bytes, network bytes, memory of the VM KB, its threads, swap KB, size of the swap KB, swap traffic in bytes |

These are for the whole PC, and for the whole virtual machine. All distros share one, so only one of them writes its totals, and the ticks of the others have none. In the one-minute copy of `@win`, the highest rate of the first four follows after the seven totals.

## Why not SQLite?

A graph reads nearly all values of a stretch of time, in order, and nothing is ever changed. That needs no index and no transactions, only a small format. The reader and the writer fit in one short file without a dependency, an hour of Windows takes 0.3 to 0.8 MB on a busy PC, and any file can be deleted without harming the others.
