using System;

namespace TaskRecorder.Model;

/// <summary>What makes a row of the list.</summary>
public enum GroupMode
{
    /// <summary>The app, project, session or container that started a process.</summary>
    Owner,
    Program,
    Process,
}

public static class GroupModes
{
    /// <summary>The name that the recorder knows it by.</summary>
    public static string Name(this GroupMode mode) =>
        mode switch
        {
            GroupMode.Owner => "owner",
            GroupMode.Program => "program",
            GroupMode.Process => "process",
            _ => throw new ArgumentOutOfRangeException(nameof(mode)),
        };

    public static string Heading(this GroupMode mode) =>
        mode switch
        {
            GroupMode.Owner => "Owner",
            GroupMode.Program => "Program",
            GroupMode.Process => "Process",
            _ => throw new ArgumentOutOfRangeException(nameof(mode)),
        };
}
