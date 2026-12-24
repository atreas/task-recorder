using System;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Threading;
using System.Windows;

namespace TaskRecorder;

/// <summary>Starts the window, once.</summary>
public static class Program
{
    private const string DemoPrefix = "TaskRecorderDemo-";

    [STAThread]
    public static int Main(string[] args)
    {
        bool demo = args.Contains("--demo");
        string title = demo ? "Task Recorder (demo)" : "Task Recorder";
        using var once = new Mutex(initiallyOwned: true, @"Local\" + title, out bool first);
        if (!first)
        {
            Native.BringToFront(title);
            return 0;
        }
        string folder = demo
            ? NewDemoFolder()
            : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "TaskRecorder");
        Directory.CreateDirectory(folder);

        var app = new Application();
        app.DispatcherUnhandledException += (_, e) =>
        {
            WriteLog(folder, e.Exception);
            e.Handled = true; // the next tick draws everything again
        };
        app.Resources.MergedDictionaries.Add(
            new ResourceDictionary { Source = new Uri("/TaskRecorder;component/Theme/Styles.xaml", UriKind.Relative) }
        );
        using var client = new RecorderClient(folder);
        using var feed = new Feed(client, () => StartRecorder(folder, demo));
        return app.Run(new MainWindow(client, feed) { Title = title });
    }

    private static void StartRecorder(string folder, bool demo)
    {
        string path = Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "TaskRecorderBackground.exe");
        if (!File.Exists(path))
        {
            throw new FileNotFoundException("TaskRecorderBackground.exe has to be in the same folder as this program.");
        }
        using var self = Process.GetCurrentProcess();
        string arguments = "--background";
        if (demo)
        {
            arguments += string.Format(CultureInfo.InvariantCulture, " --demo --until={0} \"--dir={1}\"", self.Id, folder);
        }
        Process.Start(new ProcessStartInfo(path, arguments) { UseShellExecute = false })?.Dispose();
    }

    /// <summary>Makes a folder for a demo, and removes what earlier ones left.</summary>
    private static string NewDemoFolder()
    {
        string temp = Path.GetTempPath();
        foreach (string old in Directory.GetDirectories(temp, DemoPrefix + "*"))
        {
            try
            {
                Directory.Delete(old, recursive: true);
            }
            catch (Exception e) when (e is IOException or UnauthorizedAccessException)
            {
                // Its recorder is about to end; the next demo gets it.
            }
        }
        return Path.Combine(temp, DemoPrefix + Guid.NewGuid().ToString("N"));
    }

    private static void WriteLog(string folder, Exception e)
    {
        try
        {
            File.AppendAllText(
                Path.Combine(folder, "window.log"),
                string.Format(CultureInfo.InvariantCulture, "{0:u} {1}{2}", DateTime.Now, e, Environment.NewLine)
            );
        }
        catch (Exception x) when (x is IOException or UnauthorizedAccessException)
        {
            // There is nowhere left to say it.
        }
    }
}
