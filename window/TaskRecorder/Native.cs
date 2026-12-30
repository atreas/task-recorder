using System;
using System.Diagnostics;
using System.IO;
using System.Runtime.InteropServices;
using System.Windows;
using System.Windows.Interop;
using System.Windows.Media;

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

    [DllImport("shell32.dll", CharSet = CharSet.Unicode)]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool ShellExecuteExW(ref ShellOrder order);

    [DllImport("user32.dll")]
    private static extern IntPtr MonitorFromRect(ref Edges area, uint otherwise);

    [DllImport("user32.dll")]
    private static extern IntPtr MonitorFromWindow(IntPtr window, uint otherwise);

    [DllImport("user32.dll", CharSet = CharSet.Unicode)]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static extern bool GetMonitorInfoW(IntPtr monitor, ref MonitorInfo info);

    /// <summary>RECT, in pixels.</summary>
    [StructLayout(LayoutKind.Sequential)]
    private struct Edges
    {
        public int Left;
        public int Top;
        public int Right;
        public int Bottom;
    }

    /// <summary>MONITORINFO.</summary>
    [StructLayout(LayoutKind.Sequential)]
    private struct MonitorInfo
    {
        public int Size;
        public Edges All;
        public Edges Work;
        public uint Flags;
    }

    /// <summary>SHELLEXECUTEINFOW.</summary>
    [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
    private struct ShellOrder
    {
        public int Size;
        public uint Mask;
        public IntPtr Window;
        public string Verb;
        public string File;
        public string? Parameters;
        public string? Directory;
        public int Show;
        public IntPtr Instance;
        public IntPtr IdList;
        public string? Class;
        public IntPtr ClassKey;
        public uint HotKey;
        public IntPtr IconOrMonitor;
        public IntPtr Process;
    }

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

    /// <summary>Whether a monitor shows any of an area. Not all that lies between two monitors is on one.</summary>
    /// <param name="area">In the units of WPF.</param>
    /// <param name="pixels">So many pixels a unit has.</param>
    public static bool IsOnMonitor(Rect area, double pixels)
    {
        var edges = new Edges
        {
            Left = (int)(area.Left * pixels),
            Top = (int)(area.Top * pixels),
            Right = (int)(area.Right * pixels),
            Bottom = (int)(area.Bottom * pixels),
        };
        return MonitorFromRect(ref edges, otherwise: 0) != IntPtr.Zero;
    }

    /// <summary>The part of the monitor with a window that the taskbar leaves free, or null if the window is on none.</summary>
    public static Rect? WorkAreaOf(Window window)
    {
        IntPtr monitor = MonitorFromWindow(new WindowInteropHelper(window).Handle, otherwise: 0);
        var info = new MonitorInfo { Size = Marshal.SizeOf<MonitorInfo>() };
        if (monitor == IntPtr.Zero || !GetMonitorInfoW(monitor, ref info))
        {
            return null;
        }
        double pixels = VisualTreeHelper.GetDpi(window).DpiScaleX;
        Edges work = info.Work;
        return new Rect(work.Left / pixels, work.Top / pixels, (work.Right - work.Left) / pixels, (work.Bottom - work.Top) / pixels);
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

    /// <summary>Opens the browser. The search engine gets this text and nothing else.</summary>
    public static void SearchOnline(string text) =>
        Process
            .Start(new ProcessStartInfo("https://www.google.com/search?q=" + Uri.EscapeDataString(text)) { UseShellExecute = true })
            ?.Dispose();

    /// <summary>Opens the window that Explorer has for the properties of a file.</summary>
    public static void ShowProperties(string file)
    {
        const uint EvenIfNoDefault = 0xC; // SEE_MASK_INVOKEIDLIST: the verb belongs to Explorer and not to the kind of file
        const int Show = 5;
        var order = new ShellOrder
        {
            Mask = EvenIfNoDefault,
            Verb = "properties",
            File = file,
            Show = Show,
        };
        order.Size = Marshal.SizeOf(order);
        ShellExecuteExW(ref order); // Windows says itself if the file is not there any more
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
