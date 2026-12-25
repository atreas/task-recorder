# Contributing

Thank you for helping. For anything larger than a fix, please open an issue first, so that we agree on the idea before you spend time on it.

## Build

You need Windows, [Go](https://go.dev/dl/) and the [.NET SDK](https://dotnet.microsoft.com/download). The versions are in [go.mod](go.mod) and [window/global.json](window/global.json).

```powershell
.\build.ps1          # builds dist\TaskRecorder.exe and dist\TaskRecorderBackground.exe
.\build.ps1 -Test    # and runs the tests
.\build.ps1 -Package -Version 1.2.3 # and makes the setup program and the zip in dist\release
dist\TaskRecorder.exe --demo
```

If Windows does not allow scripts, use `powershell -ExecutionPolicy Bypass -File build.ps1`.

The demo runs next to an installed Task Recorder without touching its history. Use it for screenshots, because your own PC shows more than you might want.

## Test

| | |
|---|---|
| `go test ./...` | on Windows the recorder, with an end-to-end run of the demo; on Linux or in WSL the agent |
| `dotnet test window/TaskRecorder.Tests` | the window |
| `setup\test.ps1` | the setup program: installs, updates and removes it for real, so it refuses to run where Task Recorder is installed; CI does it |
| `go test -fuzz FuzzReadSegment ./internal/history` | the history reader against damaged files |
| `go test -fuzz FuzzParse ./internal/agentproto` | the messages of the agent |
| `go test -fuzz FuzzCommand ./internal/redact` | hiding secrets in command lines |

The tests of the agent and of stopping processes only stop processes that they started themselves. Please keep it that way.

[CI](.github/workflows/ci.yml) also runs the linters. To run them first:

```powershell
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
dotnet tool restore; dotnet csharpier format window
```

The setup program is a script for [Inno Setup](https://jrsoftware.org/isinfo.php), which `build.ps1` downloads when it needs it. The commands in [README.md](README.md) and [AGENTS.md](AGENTS.md) are part of the product: `setup\test.ps1` takes them from there word for word.

## Release

**Every push to `main` that changes the program is a release.** [GitHub](.github/workflows/release.yml) runs all checks, builds it, installs and updates it on a clean PC, and publishes it. Installed copies update themselves within hours. Then [the last step](.github/workflows/published.yml) installs it with the command from the README.

If the top of [CHANGELOG.md](CHANGELOG.md) has a version that is not released yet, that is the one. Otherwise it is the next patch, such as 1.2.4 after 1.2.3, and the titles of the commits say what is new. A push that only changes documentation or tests releases nothing.

So work on a branch, and merge when it is ready for everybody.

## Style

- **Comments say why**, or what cannot be seen from the code. Names say what.
- **No new dependencies** in the recorder, the agent, or the window. What it takes to avoid one is usually short.
- **Measure what runs with every sample.** [docs/performance.md](docs/performance.md) says how. A change there should come with its cost before and after.
- **Text for people is plain.** "WSL ran out of memory", not "OOM event detected".
- `gofmt` and CSharpier settle the formatting.
