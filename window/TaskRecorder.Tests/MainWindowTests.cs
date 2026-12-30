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
using TaskRecorder.Views;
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

            Assert.True(window.Graph.MomentBar.IsVisible);
            Assert.StartsWith("Everything at ", window.Header.NameText.Text, StringComparison.Ordinal);
            var value = (IValueProvider)UIElementAutomationPeer.CreatePeerForElement(cursor).GetPattern(PatternInterface.Value);
            Assert.StartsWith(window.Graph.MomentBar.StampText.Text + ", CPU 8.0%, Anna 8.0%", value.Value, StringComparison.Ordinal);

            window.UpdateLayout();
            await Ui.PressAsync(window.Graph.MomentBar.NowButton);
            Assert.Equal("Everything", window.Header.NameText.Text);
            Assert.False(window.Graph.MomentBar.IsVisible);
        });

    [Fact]
    public Task The_way_back_lies_on_the_graph_and_gets_the_clicks() =>
        WithWindowAsync(window =>
        {
            GraphCursor cursor = window.Graph.Children.OfType<GraphCursor>().Single();
            double height = window.Graph.ActualHeight;
            Ui.Press(Key.Left, cursor);
            window.UpdateLayout();
            Assert.Equal(height, window.Graph.ActualHeight); // nothing moves

            Button button = window.Graph.MomentBar.NowButton;
            Point middle = button.TranslatePoint(new Point(button.ActualWidth / 2, button.ActualHeight / 2), window.Graph);
            Assert.True(button.IsAncestorOf((DependencyObject)window.Graph.InputHitTest(middle)));
            Assert.Same(cursor, window.Graph.InputHitTest(new Point(middle.X, middle.Y + 60)));
            return Task.CompletedTask;
        });

    [Fact]
    public Task Without_the_graph_nobody_looks_back()
    {
        recorder.Status.Incidents =
        [
            new Incident
            {
                Kind = "cpu",
                Start = recorder.Last - 60 * 60_000,
                Text = "CPU at",
            },
        ];
        return WithWindowAsync(async window =>
        {
            Ui.Press(Key.Left, window.Graph.Children.OfType<GraphCursor>().Single());
            Assert.StartsWith("Everything at ", window.Header.NameText.Text, StringComparison.Ordinal);

            Thumb bar = window.GraphSplit.Children.OfType<Thumb>().Single();
            bar.RaiseEvent(new DragStartedEventArgs(0, 0));
            bar.RaiseEvent(new DragDeltaEventArgs(0, -2000));
            bar.RaiseEvent(new DragCompletedEventArgs(0, -2000, canceled: false));
            Assert.False(window.Graph.IsVisible);
            await ui.WaitForAsync("the present", () => window.Header.NameText.Text == "Everything");

            await Ui.PressAsync(window.Incidents.Buttons.Children.OfType<IncidentButton>().Single());
            Assert.True(window.Graph.IsVisible);
            await ui.WaitForAsync("that time", () => window.Graph.MomentBar.IsVisible);
        });
    }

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

    // ---- its parts and its size

    [Fact]
    public Task Typing_brings_back_a_hidden_list() =>
        WithWindowAsync(window =>
        {
            Thumb bar = window.ListSplit.Children.OfType<Thumb>().Single();
            bar.RaiseEvent(new DragStartedEventArgs(0, 0));
            bar.RaiseEvent(new DragDeltaEventArgs(-600, 0));
            bar.RaiseEvent(new DragCompletedEventArgs(-600, 0, canceled: false));
            Assert.False(window.Apps.IsVisible);
            Assert.Equal(0, Look.Load(folder.Path).ListShare);

            Ui.Type("ann", window.MetricBar);

            Assert.True(window.Apps.IsVisible);
            Assert.Equal(["Anna"], Apps(window));
            Assert.Null(Look.Load(folder.Path).ListShare); // the usual one
            return Task.CompletedTask;
        });

    [Fact]
    public async Task The_compact_window_only_has_the_numbers_and_the_graph()
    {
        await WithWindowAsync(async window =>
        {
            Size whole = window.RenderSize;
            await Ui.PressAsync(window.CompactButton);
            window.UpdateLayout();

            UIElement[] gone = [window.Toolbar, window.Incidents, window.Header, window.ListCard, window.Panes, window.Footer];
            Assert.All(gone, part => Assert.False(part.IsVisible));
            Assert.True(window.MetricBar.IsVisible && window.Graph.IsVisible);
            Assert.True(window.ActualWidth < whole.Width && window.ActualHeight < whole.Height);

            Ui.Press(Key.Left, window.Graph.Children.OfType<GraphCursor>().Single());
            Assert.True(window.Graph.MomentBar.IsVisible);
            Ui.Press(Key.Escape, window); // back to the present
            await ui.WaitForAsync("the present", () => !window.Graph.MomentBar.IsVisible);
            Assert.False(window.Toolbar.IsVisible);

            Ui.Press(Key.Escape, window); // back to the whole window
            window.UpdateLayout();
            Assert.All(gone, part => Assert.True(part.IsVisible));
            Assert.Equal(whole, window.RenderSize);

            Ui.Press(Key.F11, window);
        });

        await WithWindowAsync(window =>
        {
            Assert.False(window.Toolbar.IsVisible); // it is still compact the next time
            Ui.Press(Key.F11, window);
            Assert.Equal(3, Apps(window).Count);
            return Task.CompletedTask;
        });
    }

    [Fact]
    public Task The_mouse_wheel_makes_everything_larger() =>
        WithWindowAsync(window =>
        {
            double Scale() => ((ScaleTransform)window.Page.LayoutTransform).ScaleX;
            double least = window.MinWidth;
            window.Turn(120);
            Assert.Equal(1.1, Scale());
            Assert.True(window.MinWidth > least);
            window.Turn(60); // half a notch
            Assert.Equal(1.1, Scale());
            window.Turn(60);
            Assert.Equal(1.25, Scale());
            window.Turn(-120);
            Assert.Equal(1.1, Scale());
            Assert.Equal(1.1, Look.Load(folder.Path).Appearance.Scale);

            Assert.True(window.Magnify(Key.D0));
            Assert.Equal(1, Scale());
            Assert.False(window.Magnify(Key.C));
            return Task.CompletedTask;
        });

    // ---- the menu of a row

    [Fact]
    public Task A_row_has_the_actions_of_a_task_manager() =>
        WithWindowAsync(window =>
        {
            Row row = Row(window, "Anna");
            Assert.Equal(["Stop…", "–", "Set priority", "Set affinity…"], Entries(MenuOf(window, row)));

            (row.WindowsFile, row.Command) = (@"C:\Apps\anna.exe", "anna.exe --run");
            Assert.Equal(
                ["Stop…", "–", "Set priority", "Set affinity…", "–", "Open file location", "Search online", "Copy command", "Properties"],
                Entries(MenuOf(window, row))
            );

            Assert.Empty(MenuOf(window, Row(window, "Cache")).Items); // that is not a process
            return Task.CompletedTask;
        });

    [Fact]
    public Task The_menu_knows_the_priority_and_changes_it() =>
        WithWindowAsync(async window =>
        {
            var requests = new List<TuneRequest>();
            recorder.Tune = request =>
            {
                requests.Add(request);
                return new TuneAnswer { Count = 1, Priority = "below" };
            };
            MenuItem priority = MenuOf(window, Row(window, "Anna")).Items.OfType<MenuItem>().ElementAt(1);
            MenuItem[] choices = [.. priority.Items.Cast<MenuItem>()];
            Assert.Equal(["High", "Above normal", "Normal", "Below normal", "Low"], choices.Select(c => c.Header));

            priority.RaiseEvent(new RoutedEventArgs(MenuItem.SubmenuOpenedEvent));
            await ui.WaitForAsync("the mark", () => choices.Any(c => c.IsChecked));
            Assert.Equal("Below normal", choices.Single(c => c.IsChecked).Header);
            Assert.Null(requests.Single().Priority); // it only asked

            choices[4].RaiseEvent(new RoutedEventArgs(MenuItem.ClickEvent));
            await ui.WaitForAsync("the change", () => requests.Count == 2);
            Assert.Equal((Tables.Anna, "owner", "low"), (requests[1].Group, requests[1].Mode, requests[1].Priority));
        });

    // ---- a new version

    [Fact]
    public Task A_new_version_can_be_installed_at_once()
    {
        recorder.Status.Waiting = "9.9.9";
        return WithWindowAsync(async window =>
        {
            Assert.True(window.News.IsVisible);
            Assert.Equal("Version 9.9.9 is ready. It is installed when you close this window.", window.NewsText.Text);

            await Ui.PressAsync(window.UpdateButton);

            Assert.Contains("update", recorder.Asked);
            Assert.False(window.UpdateButton.IsEnabled);
        });
    }

    [Fact]
    public Task The_compact_window_says_in_its_title_that_there_is_a_new_version()
    {
        recorder.Status.Waiting = "9.9.9";
        return WithWindowAsync(window =>
        {
            Ui.Press(Key.F11, window);
            Assert.False(window.News.IsVisible);
            Assert.EndsWith(" (version 9.9.9 is ready)", window.Title, StringComparison.Ordinal);
            Ui.Press(Key.F11, window);
            Assert.DoesNotContain("9.9.9", window.Title, StringComparison.Ordinal);
            return Task.CompletedTask;
        });
    }

    [Fact]
    public Task The_compact_window_leaves_the_filter_alone() =>
        WithWindowAsync(window =>
        {
            Ui.Type("ann", window);
            Ui.Press(Key.F11, window);
            Ui.Press(Key.Back, window);
            Ui.Press(Key.F11, window);
            Assert.Equal("ann", window.Apps.FilterBox.Text);
            return Task.CompletedTask;
        });

    [Fact]
    public Task What_no_monitor_shows_is_not_on_the_screen() =>
        ui.RunAsync(() =>
        {
            Rect screen = SystemParameters.WorkArea;
            Assert.True(Native.IsOnMonitor(new Rect(screen.Left + 10, screen.Top + 10, 100, 20), 1));
            Assert.False(Native.IsOnMonitor(new Rect(-20_000, -20_000, 100, 20), 1));
            return Task.CompletedTask;
        });

    private static Row Row(MainWindow window, string name) => window.Apps.List.Items.Cast<Row>().Single(r => r.Name == name);

    private ContextMenu MenuOf(MainWindow window, Row row)
    {
        var menu = new ContextMenu();
        RowMenu.Fill(menu, row, key => new Target(recorder, window, key, GroupMode.Owner));
        return menu;
    }

    private static IEnumerable<string> Entries(ContextMenu menu) =>
        menu.Items.Cast<Control>().Select(c => c is MenuItem item ? (string)item.Header : "–");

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
                await ui.WaitForAsync("the first numbers", () => window.Header.NameText.Text.Length > 0);
                await test(window);
            }
            finally
            {
                window.Close();
            }
        });
}
