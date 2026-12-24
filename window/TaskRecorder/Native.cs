using System;
using System.Diagnostics;
using System.IO;
using System.Runtime.InteropServices;
using System.Windows;
using System.Windows.Interop;

// Windows looks for DLLs next to the program first; these all belong to it.
[assembly: DefaultDllImportSearchPaths(DllImportSearchPath.System32)]

namespace TaskRecorder;

internal static class Native
{
    [DllImport("dwmapi.dll")]
    private static extern int DwmSetWindowAttribute(IntPtr window, int attribute, ref int value, int size);

    [DllImport("user32.dll")]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool AllowSetForegroundWindow(int process);

    [DllImport("shell32.dll", CharSet = CharSet.Unicode)]
    internal static extern uint ExtractIconExW(string file, int index, IntPtr[] large, IntPtr[]? small, uint count);

    [DllImport("user32.dll")]
    [return: MarshalAs(UnmanagedType.Bool)]
    internal static extern bool DestroyIcon(IntPtr icon);

    /// <summary>Makes the title bar dark, as soon as there is one.</summary>
    public static void UseDarkTitleBar(Window window)
    {
        const int DarkMode = 20;
        const int DarkModeBefore2004 = 19; // Windows 10 up to version 1909
        window.SourceInitialized += (_, _) =>
        {
            int on = 1;
            IntPtr handle = new WindowInteropHelper(window).Handle;
            if (DwmSetWindowAttribute(handle, DarkMode, ref on, sizeof(int)) != 0)
            {
                _ = DwmSetWindowAttribute(handle, DarkModeBefore2004, ref on, sizeof(int));
            }
        };
    }

    /// <summary>Lets the next process that wants to come to the front do so, if this one may.</summary>
    public static void LetOthersComeToFront()
    {
        const int Any = -1;
        AllowSetForegroundWindow(Any);
    }

    /// <summary>Opens the folder of a file and selects the file.</summary>
    public static void ShowInExplorer(string file)
    {
        string explorer = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.Windows), "explorer.exe");
        Process.Start(new ProcessStartInfo(explorer, $"/select,\"{file}\"") { UseShellExecute = false })?.Dispose();
    }

    public static void Copy(string text)
    {
        try
        {
            Clipboard.SetText(text);
        }
        catch (COMException)
        {
            // Another program has the clipboard open. The user will try again.
        }
    }
}
