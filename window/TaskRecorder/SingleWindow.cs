using System;
using System.Threading;
using System.Windows;

namespace TaskRecorder;

/// <summary>
/// Makes sure that there is only one window. When the program is started again,
/// that process has the first one show its window, and ends.
/// </summary>
internal sealed class SingleWindow : IDisposable
{
    private readonly EventWaitHandle call;
    private RegisteredWaitHandle? listener;

    /// <param name="name">Is different for each window that there can be one of.</param>
    public SingleWindow(string name)
    {
        call = new EventWaitHandle(initialState: false, EventResetMode.AutoReset, @"Local\" + name, out bool first);
        IsFirst = first;
    }

    public bool IsFirst { get; }

    public void Dispose()
    {
        listener?.Unregister(null);
        call.Dispose();
    }

    /// <summary>Has the process that was first show its window.</summary>
    public void CallFirst()
    {
        // Only a program that the user has just started can come to the front, or pass that right on.
        Native.LetOthersComeToFront();
        call.Set();
    }

    /// <summary>Shows a window whenever another process calls.</summary>
    public void Answer(Window window) =>
        listener = ThreadPool.RegisterWaitForSingleObject(
            call,
            (_, _) => window.Dispatcher.BeginInvoke(new Action(() => Show(window))),
            state: null,
            Timeout.Infinite,
            executeOnlyOnce: false
        );

    private static void Show(Window window)
    {
        if (window.WindowState == WindowState.Minimized)
        {
            SystemCommands.RestoreWindow(window);
        }
        window.Activate();
    }
}
