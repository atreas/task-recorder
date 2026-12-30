<!-- changelog -->

## Install or update

An installed Task Recorder updates itself within hours, unless you have turned that off. Otherwise run **TaskRecorder-Setup.exe**, or this in any terminal:

```
powershell.exe -c "irm https://github.com/atreas/task-recorder/releases/latest/download/install.ps1 | iex"
```

Your history and settings stay. The programs are not signed, so [Windows may object](https://github.com/atreas/task-recorder#if-windows-objects). TaskRecorder-Portable.zip has them without the setup program.

These files are built on the maintainer's PC, from the source at this tag. You can also [build them yourself](https://github.com/atreas/task-recorder/blob/main/CONTRIBUTING.md#build).
