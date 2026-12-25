using System;
using System.Collections.Generic;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Automation.Peers;
using System.Windows.Automation.Provider;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;
using System.Windows.Media;
using TaskRecorder.Connection;
using TaskRecorder.Controls;
using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

[Collection(UiTests.Name)]
public sealed class MainWindowTests(Ui ui) : IDisposable
{
    private readonly TemporaryFolder folder = new();
    private readonly FakeRecorder recorder = new();
    private int starts;

    public void Dispose() => folder.Dispose();

    [Fact]
    public Task It_begins_with_everything_and_the_whole_PC() =>
        WithWindowAsync(window =>
        {
            Assert.Equal(["Ben", "Anna", "Cache"], Apps(window)); // by memory
            Assert.Equal("Everything", window.Header.NameText.Text);
            Assert.Same(window.SystemPane, VisiblePane(window));
            Assert.False(window.Trouble.IsVisible);
            return Task.CompletedTask;
        });

    [Fact]
    public Task Typing_anywhere_filters_the_apps_and_chooses_the_first() =>
        WithWindowAsync(async window =>
        {
            Ui.Type("ann", window.MetricBar);
            Assert.Equal(["Anna"], Apps(window));
            Assert.Equal("Anna", window.Header.NameText.Text);
            await ui.WaitForAsync("her processes", () => window.MembersPane.List.Items.Count == 2);

            Ui.Type("x", window.Apps.FilterBox);
            Assert.Equal("No app matches “annx”.", window.Apps.EmptyText.Text);
            Assert.Equal("Everything", window.Header.NameText.Text);

            Ui.Press(Key.Escape, window);
            Assert.Equal(3, Apps(window).Count);
        });

    [Fact]
    public Task The_filter_stays_when_the_rows_become_something_else() =>
        WithWindowAsync(async window =>
        {
            Ui.Type("ann", window);
            await Ui.PressAsync((ButtonBase)window.Apps.Modes.Children[(int)GroupMode.Program]);
            await ui.WaitForAsync("the programs", () => (string)window.Apps.NameHeader.Content == "Program");

            Assert.Equal(["Anna"], Apps(window));
            Assert.Equal("Anna", window.Header.NameText.Text);
        });

    [Fact]
    public Task Escape_goes_back_one_step_at_a_time() =>
        WithWindowAsync(async window =>
        {
            Ui.Press(Key.Down, window);
            Assert.Equal("Ben", window.Header.NameText.Text);
            await ui.WaitForAsync("his processes", () => window.MembersPane.List.Items.Count == 2);
            window.MembersPane.List.SelectedIndex = 1;
            Assert.Same(window.MembersPane, VisiblePane(window)); // that only marks one

            Ui.Press(Key.Enter, window.MembersPane.List);
            Assert.Same(window.ProcessPane, VisiblePane(window));
            Assert.Equal(("two", "PID 2, running, part of Ben"), (window.Header.NameText.Text, window.Header.AboutText.Text));
            Assert.Equal("two --run", window.ProcessPane.CommandBox.Text);

            Ui.Press(Key.Escape, window);
            Assert.Same(window.MembersPane, VisiblePane(window));
            Ui.Press(Key.Escape, window);
            Assert.Same(window.SystemPane, VisiblePane(window));
        });

    [Fact]
    public Task A_click_on_a_heading_sorts_the_apps() =>
        WithWindowAsync(async window =>
        {
            await Ui.PressAsync(window.Apps.CpuHeader);

            Assert.Equal(["Anna", "Ben", "Cache"], Apps(window));
            Assert.Equal("CPU ▾", window.Apps.CpuHeader.Content);
        });

    [Fact]
    public Task A_side_only_has_its_own_apps() =>
        WithWindowAsync(async window =>
        {
            Ui.Press(Key.Down, window);

            await Ui.PressAsync((ButtonBase)window.SideChoice.Children[1]);

            Assert.Equal(["Cache"], Apps(window));
            Assert.Equal("WSL", window.Header.NameText.Text); // Ben is not in there
        });

    [Theory]
    [InlineData(1400, 900)]
    [InlineData(960, 680)] // as small as it gets
    public Task The_threads_are_full_as_soon_as_they_are_switched_on(double width, double height) =>
        WithWindowAsync(async window =>
        {
            (window.Width, window.Height) = (width, height);
            ThreadGrid threads = window.Graph.Children.OfType<ThreadGrid>().Single();
            Assert.False(threads.IsVisible);

            await Ui.PressAsync(
                window.MetricBar.Children.OfType<Panel>().SelectMany(p => p.Children.OfType<SwitchButton>()).Single(IsForThreads)
            );
            await ui.WaitForAsync("the threads", () =>
                Ui.NameOf(threads).EndsWith("Now: thread 0 80%, thread 1 0%", StringComparison.Ordinal)
            );

            Assert.True(threads.IsVisible);
            double bottom = threads.ActualHeight - 8;
            Color empty = Ui.ColorAt(threads, new Point(threads.ActualWidth * .55, bottom));
            for (double part = .05; part < .5; part += .1) // where the graph of the first thread is
            {
                Assert.NotEqual(empty, Ui.ColorAt(threads, new Point(threads.ActualWidth * part, bottom)));
            }
        });

    [Fact]
    public Task The_arrow_keys_look_back() =>
        WithWindowAsync(async window =>
        {
            GraphCursor cursor = window.Graph.Children.OfType<GraphCursor>().Single();
            Ui.Press(Key.Left, cursor);
            Ui.Press(Key.Left, cursor);

            Assert.False(window.Incidents.NowButton.IsChecked);
            Assert.StartsWith("Everything at ", window.Header.NameText.Text, StringComparison.Ordinal);
            var value = (IValueProvider)UIElementAutomationPeer.CreatePeerForElement(cursor).GetPattern(PatternInterface.Value);
            Assert.StartsWith(window.Incidents.StampText.Text + ", CPU 8.0%, Anna 8.0%", value.Value, StringComparison.Ordinal);

            await Ui.PressAsync(window.Incidents.NowButton);
            Assert.Equal("Everything", window.Header.NameText.Text);
        });

    [Fact]
    public Task An_event_shows_when_it_happened_and_who_did_it()
    {
        recorder.Status.Incidents =
        [
            new Incident
            {
                Kind = "cpu",
                Text = "CPU at",
                Value = 97.4,
                Start = recorder.Last - 60 * 60_000,
                Who = Tables.Anna,
                Name = "Anna",
            },
        ];
        return WithWindowAsync(async window =>
        {
            Ui.Type("ben", window);
            IncidentButton button = window.Incidents.Buttons.Children.OfType<IncidentButton>().Single();
            Assert.EndsWith("CPU at 97% Anna", Ui.NameOf(button), StringComparison.Ordinal);

            await Ui.PressAsync(button);
            await ui.WaitForAsync("that time", () => window.Header.NameText.Text.StartsWith("Anna at ", StringComparison.Ordinal));

            Assert.Equal("", window.Apps.FilterBox.Text);
            Assert.Equal("CPU ▾", window.Apps.CpuHeader.Content);
            Assert.Equal("Anna", ((Row)window.Apps.List.SelectedItem).Name);
        });
    }

    [Fact]
    public Task Events_can_be_cleared()
    {
        recorder.Status.Incidents = [new Incident { Start = 1000, Text = "Old" }, new Incident { Start = 2000, Text = "New" }];
        return WithWindowAsync(async window =>
        {
            recorder.Status.Incidents = [.. recorder.Status.Incidents, new Incident { Start = 3000, Text = "Not seen yet" }];
            await Ui.PressAsync(window.Incidents.ClearButton);
            IncidentButton[] Buttons() => [.. window.Incidents.Buttons.Children.OfType<IncidentButton>()];
            await ui.WaitForAsync("the rest", () => Buttons().Length == 1);
            Assert.Equal("Not seen yet", Buttons().Single().Incident.Text);

            await Ui.PressAsync(window.Incidents.ClearButton);
            await ui.WaitForAsync("nothing", () => window.Incidents.Hint.IsVisible);
            Assert.False(window.Incidents.ClearButton.IsVisible);
        });
    }

    [Fact]
    public Task Numbers_that_are_painted_can_be_read_out() =>
        WithWindowAsync(async window =>
        {
            await TickAsync(window);

            AutomationPeer list = UIElementAutomationPeer.CreatePeerForElement(window.Apps.List);
            IEnumerable<string> rows = list.GetChildren().OfType<ItemAutomationPeer>().Select(row => row.GetName());
            Assert.Equal(["Anna, CPU 8.0%, Memory 1.0 GB"], rows);
            IEnumerable<MetricChip> chips = window.MetricBar.Children.OfType<Panel>().SelectMany(p => p.Children.OfType<MetricChip>());
            Assert.Equal("CPU, 8.0%, of 8 threads", Ui.NameOf(chips.First()));
        });

    [Fact]
    public Task Without_a_recorder_there_is_a_button_that_starts_it() =>
        WithWindowAsync(async window =>
        {
            recorder.Offline = true;
            await ui.WaitForAsync("the message", () => window.Trouble.IsVisible);
            Assert.Equal("It is gone.", window.TroubleText.Text);
            Assert.Equal("Nothing is being recorded.", window.Footer.Text);
            Assert.Equal(0, starts);

            await Ui.PressAsync(window.StartButton);
            await ui.WaitForAsync("the start", () => starts == 1);
            Assert.False(window.Trouble.IsVisible);
        });

    [Fact]
    public async Task What_the_graph_shows_is_the_same_the_next_time()
    {
        await WithWindowAsync(async window =>
        {
            await Ui.PressAsync((ButtonBase)window.RangeChoice.Children[2]);
            await Ui.PressAsync(window.ZoomButton);
        });

        await WithWindowAsync(window =>
        {
            Assert.Equal((2, true), (window.RangeChoice.Index, window.ZoomButton.IsChecked));
            return Task.CompletedTask;
        });
    }

    private static bool IsForThreads(SwitchButton button) => Ui.NameOf(button) == "Show each processor thread";

    private static List<string> Apps(MainWindow window) => [.. window.Apps.List.Items.Cast<Row>().Select(r => r.Name)];

    private static UIElement VisiblePane(MainWindow window) => window.Panes.Children.Cast<UIElement>().Single(p => p.IsVisible);

    private async Task TickAsync(MainWindow window)
    {
        await ui.WaitForAsync("a request for a tick", () => recorder.IsAskedForTick);
        recorder.SendTick();
        await ui.WaitForAsync("the tick", () => ((string)window.Apps.NameHeader.Content).EndsWith("average)", StringComparison.Ordinal));
    }

    /// <summary>Runs a test with a window that shows something.</summary>
    private Task WithWindowAsync(Func<MainWindow, Task> test) =>
        ui.RunAsync(async () =>
        {
            using var feed = new Feed(recorder, () => starts++);
            var window = new MainWindow(recorder, feed, Look.Load(folder.Path));
            Ui.ShowOutOfSight(window);
            try
            {
                await ui.WaitForAsync("the apps", () => window.Apps.List.Items.Count > 0);
                await test(window);
            }
            finally
            {
                window.Close();
            }
        });
}
