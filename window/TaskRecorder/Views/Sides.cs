using System;
using System.Collections.Generic;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>What of the PC can be shown: one of the sides in <see cref="Group"/>, or null for both.</summary>
public static class Sides
{
    public static readonly IReadOnlyList<string?> All = [null, Group.Wsl, Group.Windows];

    public static string Name(string? side) =>
        side switch
        {
            null => "Everything",
            Group.Wsl => "WSL",
            Group.Windows => "Windows",
            _ => throw new ArgumentOutOfRangeException(nameof(side)),
        };
}
