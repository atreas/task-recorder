using System;
using System.Linq;

namespace TaskRecorder.Model;

/// <summary>What is typed to find an app. Every word has to be in its name, project or program.</summary>
public sealed class GroupFilter(string text)
{
    private readonly string[] words = text.Split([' '], StringSplitOptions.RemoveEmptyEntries);

    public string Text { get; } = text.Trim();

    public bool Empty => words.Length == 0;

    public bool Matches(Group group)
    {
        if (Empty)
        {
            return true;
        }
        string searched = $"{group.Name} {WithoutSide(group.About ?? "")} {group.Program} {FileName(group.Exe ?? "")}";
        return words.All(w => searched.IndexOf(w, StringComparison.OrdinalIgnoreCase) >= 0);
    }

    /// <summary>Every row says on which side it runs; "wsl" should not find half of them.</summary>
    private static string WithoutSide(string about)
    {
        foreach (string side in new[] { "WSL", "Windows" })
        {
            if (about == side)
            {
                return "";
            }
            if (about.EndsWith(", " + side, StringComparison.Ordinal))
            {
                return about.Substring(0, about.Length - side.Length - 2);
            }
        }
        return about;
    }

    private static string FileName(string path) => path.Substring(path.LastIndexOfAny(['\\', '/']) + 1);
}
