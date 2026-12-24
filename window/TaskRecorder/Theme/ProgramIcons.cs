using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Windows;
using System.Windows.Interop;
using System.Windows.Media;
using System.Windows.Media.Imaging;
using TaskRecorder.Model;

namespace TaskRecorder.Theme;

/// <summary>
/// The icons of programs, taken from the programs that are installed. What runs
/// inside WSL has no icon of its own, so it borrows that of the Windows version.
/// Everything else gets a colored tile with its initials.
/// </summary>
public static class ProgramIcons
{
    /// <summary>Programs that lend their icon to others.</summary>
    private enum App
    {
        Claude,
        VSCode,
        Chrome,
        Docker,
        Node,
        Python,
        Wsl,
        Windows,
        Defender,
        TaskRecorder,
    }

    private static readonly string WindowsFolder = Environment.GetFolderPath(Environment.SpecialFolder.Windows) + "\\";

    private static readonly Dictionary<string, ImageSource?> byFile = new(StringComparer.OrdinalIgnoreCase);
    private static readonly Dictionary<App, ImageSource?> byApp = [];

    /// <summary>The icon for the whole PC, or one side of it.</summary>
    public static ImageSource? ForSide(string? side) =>
        OfApp(
            side == Group.Wsl ? App.Wsl
            : side == Group.Windows ? App.Windows
            : App.TaskRecorder
        );

    /// <param name="group">What to find an icon for.</param>
    /// <param name="isProcess">Whether it is a process rather than an app.</param>
    public static ImageSource For(Group group, bool isProcess)
    {
        string owner = group.Key.Substring(group.Key.IndexOf('|') + 1);
        App? app = !group.HasProcesses || !isProcess ? ByOwner(group, owner) : null;
        ImageSource? icon = app is App known ? OfApp(known) : null;
        if (group.OnWindows)
        {
            icon ??= OfFile(group.Exe);
        }
        if (ByProgram(group.Program ?? "") is App program)
        {
            icon ??= OfApp(program);
        }
        if (group.OnWindows && IsPartOfWindows(group))
        {
            icon ??= OfApp(App.Windows);
        }
        bool project = !isProcess && owner.StartsWith("p:", StringComparison.Ordinal);
        return icon ?? LetterTile.For((project ? group.Name : group.Program ?? group.Name) ?? "");
    }

    /// <summary>The kinds of owner are defined in internal/process/process.go.</summary>
    private static App? ByOwner(Group group, string owner)
    {
        if (!group.HasProcesses)
        {
            return group.Key == Group.RestOfWindowsKey ? App.Windows : App.Wsl;
        }
        bool Is(string prefix) => owner.StartsWith(prefix, StringComparison.Ordinal);
        return Is("s:") ? App.Claude
            : Is("c:") || Is("a:docker") ? App.Docker
            : Is("a:vscode") ? App.VSCode
            : Is("a:windows") ? App.Windows
            : Is("a:defender") ? App.Defender
            : Is("a:linux") || Is("a:wslhost") ? App.Wsl
            : Is("a:recorder") ? App.TaskRecorder
            : null;
    }

    private static App? ByProgram(string program)
    {
        bool Is(string prefix) => program.StartsWith(prefix, StringComparison.Ordinal);
        return Is("Claude") ? App.Claude
            : Is("VS Code") ? App.VSCode
            : program is "Chrome" or "Google Chrome" ? App.Chrome
            : Is("Node") ? App.Node
            : Is("Python") ? App.Python
            : Is("Docker") || Is("containerd") ? App.Docker
            : Is("Windows Defender") ? App.Defender
            : program == "tr-agent" ? App.TaskRecorder
            : Is("init") || Is("Relay(") || program == "SessionLeader" ? App.Wsl
            : null;
    }

    private static bool IsPartOfWindows(Group group) =>
        group.Program is "Memory compression" or "Registry" or "System"
        || (group.Exe ?? "").StartsWith(WindowsFolder, StringComparison.OrdinalIgnoreCase);

    private static ImageSource? OfApp(App app)
    {
        if (!byApp.TryGetValue(app, out ImageSource? icon))
        {
            icon = Candidates(app).Select(OfFile).FirstOrDefault(i => i != null);
            byApp[app] = icon;
        }
        return icon;
    }

    private static IEnumerable<string> Candidates(App app)
    {
        string local = Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData);
        string installed = Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles);
        string system = Environment.GetFolderPath(Environment.SpecialFolder.System);
        string home = Environment.GetFolderPath(Environment.SpecialFolder.UserProfile);
        return app switch
        {
            App.Claude => Newest(
                Path.Combine(home, @".vscode\extensions"),
                "anthropic.claude-code-*",
                @"resources\native-binary\claude.exe"
            ),
            App.VSCode =>
            [
                Path.Combine(local, @"Programs\Microsoft VS Code\Code.exe"),
                Path.Combine(installed, @"Microsoft VS Code\Code.exe"),
            ],
            App.Chrome =>
            [
                Path.Combine(installed, @"Google\Chrome\Application\chrome.exe"),
                Path.Combine(local, @"Google\Chrome\Application\chrome.exe"),
            ],
            App.Docker => [Path.Combine(installed, @"Docker\Docker\Docker Desktop.exe")],
            App.Node => [Path.Combine(installed, @"nodejs\node.exe")],
            App.Python => Newest(Path.Combine(local, @"Programs\Python"), "Python3*", "python.exe")
                .Append(Path.Combine(system, @"..\py.exe")),
            App.Wsl => [Path.Combine(installed, @"WSL\wsl.exe"), Path.Combine(system, "wsl.exe")],
            App.Windows => [Path.Combine(system, "winver.exe")],
            App.Defender => [Path.Combine(system, "SecurityHealthSystray.exe")],
            App.TaskRecorder => [Assembly.GetExecutingAssembly().Location],
            _ => throw new ArgumentOutOfRangeException(nameof(app)),
        };
    }

    /// <summary>A file in each of the matching folders, the newest folder first.</summary>
    private static IEnumerable<string> Newest(string folder, string pattern, string file)
    {
        try
        {
            return
            [
                .. new DirectoryInfo(folder)
                    .GetDirectories(pattern)
                    .OrderByDescending(d => d.LastWriteTimeUtc)
                    .Select(d => Path.Combine(d.FullName, file)),
            ];
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            return [];
        }
    }

    private static ImageSource? OfFile(string? path)
    {
        if (path is not { Length: > 3 } || path[1] != ':') // never look on the network
        {
            return null;
        }
        if (!byFile.TryGetValue(path, out ImageSource? icon))
        {
            icon = Extract(path);
            byFile[path] = icon;
        }
        return icon;
    }

    private static BitmapSource? Extract(string path)
    {
        var handle = new IntPtr[1];
        if (!File.Exists(path) || Native.ExtractIconExW(path, 0, handle, null, 1) == 0 || handle[0] == IntPtr.Zero)
        {
            return null;
        }
        try
        {
            BitmapSource icon = Imaging.CreateBitmapSourceFromHIcon(handle[0], Int32Rect.Empty, BitmapSizeOptions.FromEmptyOptions());
            icon.Freeze();
            return icon;
        }
        catch (Exception e) when (e is ArgumentException or System.Runtime.InteropServices.COMException)
        {
            return null; // a damaged icon
        }
        finally
        {
            Native.DestroyIcon(handle[0]);
        }
    }
}
