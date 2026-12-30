using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Automation.Peers;
using System.Windows.Automation.Provider;
using System.Windows.Controls.Primitives;
using System.Windows.Input;
using System.Windows.Media;
using System.Windows.Media.Imaging;
using System.Windows.Threading;
using TaskRecorder.Theme;
using Xunit;

namespace TaskRecorder.Tests;

/// <summary>For all tests that need a <see cref="Ui"/>. They run one after the other.</summary>
[CollectionDefinition(Name)]
public class UiTests : ICollectionFixture<Ui>
{
    public const string Name = "Windows";
}

/// <summary>
/// The thread that windows need, and what a user does with them. There can only
/// be one application per process, so there is only one of these.
/// </summary>
public sealed class Ui : IDisposable
{
    private readonly List<Exception> errors = [];
    private readonly Thread thread;
    private readonly Dispatcher dispatcher;

    public Ui()
    {
        using var ready = new ManualResetEventSlim();
        Dispatcher? started = null;
        thread = new Thread(() =>
        {
            var app = new Application { ShutdownMode = ShutdownMode.OnExplicitShutdown };
            app.Resources.MergedDictionaries.Add(
                new ResourceDictionary { Source = new Uri("/TaskRecorder;component/Theme/Styles.xaml", UriKind.Relative) }
            );
            app.DispatcherUnhandledException += (_, e) =>
            {
                errors.Add(e.Exception);
                e.Handled = true;
            };
            started = app.Dispatcher;
            started.InvokeAsync(ready.Set);
            Dispatcher.Run();
        })
        {
            IsBackground = true,
        };
        thread.SetApartmentState(ApartmentState.STA);
        thread.Start();
        ready.Wait();
        dispatcher = started!;
    }

    public void Dispose()
    {
        dispatcher.InvokeShutdown();
        thread.Join();
    }

    /// <summary>Runs a test on that thread. It fails too if anything else goes wrong there meanwhile.</summary>
    public async Task RunAsync(Func<Task> test)
    {
        await await dispatcher.InvokeAsync(async () =>
        {
            errors.Clear();
            Magnifier.Apply(1);
            await test();
            await Dispatcher.Yield(DispatcherPriority.ContextIdle);
            Assert.Empty(errors);
        });
    }

    /// <summary>For tests that expect errors.</summary>
    public IReadOnlyList<Exception> TakeErrors()
    {
        Exception[] taken = [.. errors];
        errors.Clear();
        return taken;
    }

    /// <summary>Waits until something is as it should be.</summary>
    /// <param name="what">What to wait for, for the message if it never comes.</param>
    /// <param name="holds">Whether it is there.</param>
    public async Task WaitForAsync(string what, Func<bool> holds)
    {
        var clock = Stopwatch.StartNew();
        while (!holds())
        {
            Assert.True(
                clock.Elapsed < TimeSpan.FromSeconds(10),
                $"{what}: this did not happen. {string.Join("; ", errors.Select(e => e.Message))}"
            );
            await Task.Delay(10);
        }
    }

    /// <summary>Shows a window where nobody sees it, and without taking the focus from anyone.</summary>
    public static void ShowOutOfSight(Window window)
    {
        window.WindowStartupLocation = WindowStartupLocation.Manual;
        window.Left = window.Top = -20_000;
        window.ShowActivated = window.ShowInTaskbar = false;
        window.Show();
        window.UpdateLayout();
    }

    /// <summary>Presses a button the way a screen reader does.</summary>
    public static async Task PressAsync(ButtonBase button)
    {
        Assert.True(button.IsVisible, $"Nobody can see the button “{button.Content}”.");
        AutomationPeer peer = UIElementAutomationPeer.CreatePeerForElement(button);
        if (peer.GetPattern(PatternInterface.SelectionItem) is ISelectionItemProvider choice)
        {
            choice.Select();
        }
        else if (peer.GetPattern(PatternInterface.Toggle) is IToggleProvider toggle)
        {
            toggle.Toggle();
        }
        else
        {
            ((IInvokeProvider)peer.GetPattern(PatternInterface.Invoke)).Invoke();
        }
        await Dispatcher.Yield(DispatcherPriority.ContextIdle);
    }

    /// <summary>Presses a key while an element has the focus.</summary>
    public static void Press(Key key, UIElement element)
    {
        foreach (RoutedEvent what in new[] { Keyboard.PreviewKeyDownEvent, Keyboard.KeyDownEvent })
        {
            var e = new KeyEventArgs(Keyboard.PrimaryDevice, PresentationSource.FromVisual(element), 0, key) { RoutedEvent = what };
            element.RaiseEvent(e);
            if (e.Handled)
            {
                return;
            }
        }
    }

    /// <summary>Types a text. The first letter goes to an element, and the next ones to where the focus is by then.</summary>
    public static void Type(string text, IInputElement element)
    {
        foreach (char letter in text)
        {
            TextCompositionManager.StartComposition(new TextComposition(InputManager.Current, element, letter.ToString()));
            element = Keyboard.FocusedElement ?? element;
        }
    }

    /// <summary>What can be seen at a point of an element.</summary>
    public static Color ColorAt(FrameworkElement element, Point point)
    {
        const double Dpi = 96;
        const int BytesPerPixel = 4;
        var picture = new RenderTargetBitmap((int)element.ActualWidth, (int)element.ActualHeight, Dpi, Dpi, PixelFormats.Pbgra32);
        picture.Render(element);
        byte[] pixel = new byte[BytesPerPixel];
        picture.CopyPixels(new Int32Rect((int)point.X, (int)point.Y, 1, 1), pixel, BytesPerPixel, 0);
        return Color.FromRgb(pixel[2], pixel[1], pixel[0]);
    }

    /// <summary>What a screen reader calls an element.</summary>
    public static string NameOf(UIElement element) => UIElementAutomationPeer.CreatePeerForElement(element).GetName();
}
