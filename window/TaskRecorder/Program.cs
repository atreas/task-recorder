using System;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Windows;
using TaskRecorder.Connection;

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
        using var single = new SingleWindow(title);
        if (!single.IsFirst)
        {
            single.CallFirst();
            return 0;
        }
        string folder = demo
            ? NewDemoFolder()
            : Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "TaskRecorder");
        Directory.CreateDirectory(folder);
        var errors = new ErrorLog(folder);
        AppDomain.CurrentDomain.UnhandledException += (_, e) => errors.Write((Exception)e.ExceptionObject);

        var app = new Application();
        app.Resources.MergedDictionaries.Add(
            new ResourceDictionary { Source = new Uri("/TaskRecorder;component/Theme/Styles.xaml", UriKind.Relative) }
        );
        using var recorder = new RecorderClient(folder);
        using var feed = new Feed(recorder, () => StartRecorder(demo ? folder : null));
        var window = new MainWindow(recorder, feed, Look.Load(folder)) { Title = title };
        app.DispatcherUnhandledException += (_, e) =>
        {
            errors.Write(e.Exception);
            window.Complain($"This window has a problem: {e.Exception.Message} There is more about it in {errors.File}.");
            e.Handled = true; // the next tick draws everything again
        };
        single.Answer(window);
        return app.Run(window);
    }

    /// <param name="demoFolder">Where a demo keeps its data, or null for the real thing.</param>
    private static void StartRecorder(string? demoFolder)
    {
        string path = Path.Combine(AppDomain.CurrentDomain.BaseDirectory, "TaskRecorderBackground.exe");
        if (!File.Exists(path))
        {
            throw new FileNotFoundException("TaskRecorderBackground.exe has to be in the same folder as this program.");
        }
        using var self = Process.GetCurrentProcess();
        string arguments = demoFolder == null ? "--background" : $"--demo=\"{demoFolder}\" --until={self.Id}";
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
}
