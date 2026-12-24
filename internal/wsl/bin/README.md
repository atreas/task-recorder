The build puts the agent for WSL here as `tr-agent`, compiled from
`cmd/wsl-agent`. It becomes part of `TaskRecorderBackground.exe`. Without it
everything still builds and tests run, but WSL is not looked into.
