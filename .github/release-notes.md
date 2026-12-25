<!-- changelog -->

## Install or update

Run **TaskRecorder-Setup.exe**, or this in any terminal:

```
powershell.exe -c "irm https://github.com/atreas/task-recorder/releases/latest/download/install.ps1 | iex"
```

Your history and settings stay. The programs are not signed, so [Windows may object](https://github.com/atreas/task-recorder#if-windows-objects). TaskRecorder-Portable.zip has them without the setup program.

GitHub built these files from this tag. To check that: `gh attestation verify TaskRecorder-Setup.exe --repo atreas/task-recorder`
