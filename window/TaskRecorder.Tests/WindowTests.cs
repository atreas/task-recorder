using System;
using System.IO;
using System.Runtime.ExceptionServices;
using System.Threading;
using System.Windows;
using TaskRecorder.Dialogs;
using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

/// <summary>Mistakes in XAML only show when it is loaded.</summary>
public class WindowTests
{
    [Fact]
    public void Every_window_can_be_made() =>
        OnWindowThread(() =>
        {
            var app = new Application { ShutdownMode = ShutdownMode.OnExplicitShutdown };
            app.Resources.MergedDictionaries.Add(
                new ResourceDictionary { Source = new Uri("/TaskRecorder;component/Theme/Styles.xaml", UriKind.Relative) }
            );
            var status = new Status
            {
                Incidents =
                [
                    new Incident
                    {
                        Kind = "cpu",
                        Text = "CPU busy",
                        Value = 97,
                        Start = 1_700_000_000_000,
                    },
                ],
            };

            Lay(new SettingsDialog(status));
            Lay(new IncidentsDialog(status.Incidents!));
            Lay(new StopDialog(new StopAnswer { Processes = [new StopItem { Name = "Node", Pid = 1 }], Kept = 2 }));
            Lay(new StopDialog(new StopAnswer()));
            using var client = new RecorderClient(Path.Combine(Path.GetTempPath(), Guid.NewGuid().ToString("N")));
            using var feed = new Feed(client, () => { });
            Lay(new MainWindow(client, feed));
        });

    /// <summary>Lays out what is in a window, without showing it.</summary>
    private static void Lay(Window window)
    {
        var content = (FrameworkElement)window.Content;
        content.Measure(new Size(1400, 900));
        content.Arrange(new Rect(0, 0, 1400, 900));
        Assert.True(content.IsArrangeValid);
        Assert.True(content.ActualHeight > 0);
    }

    private static void OnWindowThread(Action test)
    {
        ExceptionDispatchInfo? failure = null;
        var thread = new Thread(() =>
        {
            try
            {
                test();
            }
            catch (Exception e)
            {
                failure = ExceptionDispatchInfo.Capture(e);
            }
        });
        thread.SetApartmentState(ApartmentState.STA);
        thread.Start();
        thread.Join();
        failure?.Throw();
    }
}
