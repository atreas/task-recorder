# Contributing

Thank you for helping. For anything larger than a fix, please open an issue first, so that we agree on the idea before you spend time on it.

## Build

You need Windows, [Go](https://go.dev/dl/) and the [.NET SDK](https://dotnet.microsoft.com/download). The versions are in [go.mod](go.mod) and [window/global.json](window/global.json).

```powershell
.\build.ps1          # builds dist\TaskRecorder.exe and dist\TaskRecorderBackground.exe
.\build.ps1 -Test    # and runs the tests
dist\TaskRecorder.exe --demo
```

If Windows does not allow scripts, use `powershell -ExecutionPolicy Bypass -File build.ps1`.

The demo runs next to an installed Task Recorder without touching its history. Use it for screenshots, because your own PC shows more than you might want.

## Test

| | |
|---|---|
| `go test ./...` | on Windows the recorder, with an end-to-end run of the demo; on Linux or in WSL the agent |
| `dotnet test window/TaskRecorder.Tests` | the window |
| `go test -fuzz FuzzReadSegment ./internal/history` | the history reader against damaged files |
| `go test -fuzz FuzzParse ./internal/agentproto` | the messages of the agent |
| `go test -fuzz FuzzCommand ./internal/redact` | hiding secrets in command lines |

The tests of the agent and of stopping processes only stop processes that they started themselves. Please keep it that way.

[CI](.github/workflows/ci.yml) also runs the linters. To run them first:

```powershell
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
dotnet tool restore; dotnet csharpier format window
```

## Style

- **Comments say why**, or what cannot be seen from the code. Names say what.
- **No new dependencies** in the recorder, the agent, or the window. What it takes to avoid one is usually short.
- **Measure what runs with every sample.** [docs/performance.md](docs/performance.md) says how. A change there should come with its cost before and after.
- **Text for people is plain.** "WSL ran out of memory", not "OOM event detected".
- `gofmt` and CSharpier settle the formatting.
