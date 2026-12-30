# Security and privacy

## Reporting a problem

Please use **Security > Report a vulnerability** on GitHub rather than a public issue. Only the latest release gets fixes.

## What it sees and keeps

Everything lies in `%LOCALAPPDATA%\TaskRecorder`.

| Data | For how long |
|---|---|
| Name, path, folder, command line and parent of every process, and what it used | about seven days |
| Events, such as a spike and who caused it | eight days |
| Names of Docker containers and titles of Claude Code sessions, to give groups a name | until eight days after they last ran |
| Logs of warnings and errors, which can name programs | at most 2 MB each for the recorder and the window |
| Your settings | until you delete them |

The load of each processor thread is only kept in memory, for about a minute.

**None of this is sent anywhere.** The only connections are to itself on `127.0.0.1`, to the local Docker pipe if Docker runs, to `wsl.exe`, and, for updates, to GitHub. If you choose **Search online** for a program, your browser searches Google for the name of its file, without the path.

Command lines can contain passwords. Before one is stored, [`redact`](internal/redact/redact.go) replaces what follows names such as `--token`, `PASSWORD=` or `Authorization: Bearer`, user names and passwords in URLs, and well-known kinds of keys such as those of GitHub or Stripe. **It cannot recognize every secret.** A password that is passed as a plain word looks like any other argument, so treat the history as private.

Of the environment of a process, on both sides, only one variable is used: `CLAUDE_CODE_SESSION_ID`, to group what a session has started. Session titles come from the transcripts in `~/.claude`; nothing else in them is kept.

## How it gets on your PC

The setup program installs for you alone, in `%LOCALAPPDATA%\Programs\TaskRecorder`, without administrator rights. It adds an entry to the Start menu, one to the list of installed apps, and, if you want that, one that starts the recorder when you sign in.

- **GitHub builds it**, from the source at the tag of the release, and signs a statement about that. `gh attestation verify TaskRecorder-Setup.exe --repo atreas/task-recorder` checks it.
- **[install.ps1](install.ps1)** compares the download with the checksum in the same release. That catches a damaged file, but not someone who can change the release. The statement above does.
- **It has no code signing certificate**, so Windows cannot name a publisher, and [may warn or refuse](README.md#if-windows-objects).

## Updates

An installed Task Recorder asks GitHub every six hours for the number of the latest release. Like any website, GitHub sees your IP address, and the request says which version of Task Recorder asks. If there is a newer one, it downloads the setup program, compares it with the checksum, and runs it without a window, with your rights. **Check for updates** in the settings asks at once, also if automatic updates are off.

- **Turn it off** in the setup program, under **Alerts and settings**, or with `-Updates Off` for `install.ps1`. Then it asks nothing by itself. The portable copy never does.
- **Whoever can publish a release here can run code on your PC**, as with every program that updates itself. The connection is encrypted, and the checksum finds damage, but neither would help against someone who has taken over the repository. If that is too much trust for you, turn updates off and check each release with `gh attestation verify`.
- **It never goes back** to an older version. If a new version does not start, the setup program puts the old one back, which goes on recording. It tries that version again after a day.

## Rights

| Part | Runs as | Why |
|---|---|---|
| Setup program, window and recorder | you, without administrator rights | |
| Agent inside WSL | root | only root can see the processes of all users there |
| Network helper, off by default | administrator, after Windows asked you | Windows reveals network use by app only to administrators |

Being root inside WSL is nothing new for a program that runs as you: anyone who can start `wsl.exe` can add `--user root`.

- **The agent** is inside the recorder's own file and reaches WSL through a pipe. It is never read from a file on the Windows side, which another program could have replaced. It is written to `/run`, which belongs to root and is in memory, and deletes itself as soon as it runs. It opens no port.
- **The network helper** writes no files and takes no commands. It counts bytes by process, reports them, and ends with the recorder. Granting it trusts `TaskRecorderBackground.exe`, so keep the program in a folder that only you can change.
- **Stopping programs** always takes two steps. The first lists the processes, the second names exactly those. A process is identified by its number *and* start time, through a handle that keeps the number from being reused in between.
- **Changing the priority or affinity** goes by number and start time too, and leaves alone what Windows, WSL and Task Recorder need.

## The local API

The window talks to the recorder on `127.0.0.1`. Because command lines are private, that door is locked:

- The port and a random key are new each time and lie in `connect.json`, in your profile, which other users of the PC cannot read. Every request needs the key.
- A web page in your browser cannot read the key, and cannot send the header it goes into without permission that the API never gives. Requests with a foreign `Host` are refused, against DNS rebinding.
- The key is compared in constant time. Requests have limits for size, time and range.

## What it does not protect against

- **Programs that run as you.** They can read the history and the key, just as they can read your other files and list your processes themselves.
- **Administrators** of the PC.

## How this is checked

Before a release, [check.ps1](check.ps1) runs all tests, `staticcheck`, `govulncheck`, `gosec` and the .NET analyzers, and searches all commits for secrets. The readers of the history and of the agent's messages are fuzz-tested, and so is the code that hides secrets. The recorder has no third-party dependencies. Actions in the build are pinned to exact commits, and what compiles and tests the window and makes the setup program is locked by hash. After a change to the setup program or to updates, [setup/test.ps1](setup/test.ps1) installs, updates and removes Task Recorder for real on a clean PC, where an older version has to update itself. The maintainer runs both; GitHub only builds and publishes.
