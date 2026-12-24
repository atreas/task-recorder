using System;
using System.ComponentModel;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;
using TaskRecorder.Controls;
using TaskRecorder.Dialogs;
using TaskRecorder.Model;

namespace TaskRecorder;

/// <summary>
/// The list of apps on the left, and one of them or the whole PC on the right.
/// This file holds what the user can choose; the others show it: the list
/// (MainWindow.List.cs), the graph (MainWindow.Graph.cs) and what is below the
/// graph (MainWindow.Details.cs).
/// </summary>
public partial class MainWindow : Window
{
    private static readonly string[] SideNames = ["Everything", "WSL", "Windows"];
    private static readonly string?[] SideKeys = [null, Group.Wsl, Group.Windows];

    private readonly RecorderClient client;
    private readonly Feed feed;
    private readonly Look look;

    private Metric sortBy = Metric.Memory;
    private long? chosenTime; // null follows the present
    private string? group; // the chosen row
    private string? process; // the chosen process in it

    public MainWindow(RecorderClient client, Feed feed)
    {
        this.client = client;
        this.feed = feed;
        look = Look.Load(client.Folder);
        look.Range = Math.Max(0, Math.Min(TimeRange.All.Count - 1, look.Range));
        feed.Range = TimeRange.All[look.Range];
        feed.Threads = look.Threads;
        InitializeComponent();
        cursor = new GraphCursor(Graph);
        Native.UseDarkTitleBar(this);
        RestoreSize();
        BuildChoices();
        BuildList();
        BuildGraph();
        BuildDetails();
        FollowFeed();

        PreviewTextInput += OnTyped;
        PreviewKeyDown += OnKey;
        StateChanged += OnStateChanged;
        Loaded += (_, _) => Reload();
    }

    private string? Side => SideKeys[Sides.Index];

    /// <summary>The process whose details are shown. Sorted by process, every row is one.</summary>
    private string? DetailedProcess => process ?? (feed.Mode == GroupMode.Process ? group : null);

    protected override void OnClosing(CancelEventArgs e)
    {
        base.OnClosing(e);
        feed.Pause();
        if (WindowState == WindowState.Normal)
        {
            (look.Width, look.Height) = (Width, Height);
            look.Save();
        }
    }

    private void RestoreSize()
    {
        const double Spare = 20;
        Rect screen = SystemParameters.WorkArea;
        Width = Math.Min(look.Width >= MinWidth ? look.Width : Width, screen.Width - Spare);
        Height = Math.Min(look.Height >= MinHeight ? look.Height : Height, screen.Height - Spare);
    }

    private void OnStateChanged(object sender, EventArgs e)
    {
        if (WindowState != WindowState.Minimized)
        {
            Reload();
            return;
        }
        feed.Pause();
        Graph.Halt();
        ThreadGrid.Halt();
    }

    // ---- choosing what to show

    private void BuildChoices()
    {
        Sides.Offer(SideNames);
        Sides.Chosen += (_, _) =>
        {
            if (group != null && !IsOnSide(FindGroup(group)))
            {
                Choose(null);
            }
            else
            {
                ShowAll();
            }
        };
        Ranges.Offer(TimeRange.All.Select(r => r.Name));
        Ranges.Index = look.Range;
        Ranges.Chosen += (_, _) =>
        {
            look.Range = Ranges.Index;
            look.Save();
            feed.Range = TimeRange.All[look.Range];
            LookAround(parts: 2);
            Reload();
        };
        Modes.Offer(["By owner", "By program", "By process"]);
        Modes.Chosen += (_, _) =>
        {
            feed.Mode = (GroupMode)Modes.Index;
            ForgetChoice();
            Reload();
        };
        ZoomButton.IsChecked = look.Zoom;
        ZoomButton.Click += (_, _) =>
        {
            look.Zoom = ZoomButton.IsChecked == true;
            look.Save();
            ShowAll();
        };
        ShowAllButton.Click += (_, _) => LetGo();
        FilterBox.TextChanged += (_, _) => OnFilterChanged();
        ClearButton.Click += (_, _) => FilterBox.Text = "";
        SettingsButton.Click += async (_, _) => await OpenSettingsAsync();
        AllIncidentsButton.Click += (_, _) => OpenIncidents();
    }

    private void Choose(string? key)
    {
        group = key;
        process = null;
        feed.Choose(key);
        feed.Process = DetailedProcess;
        ShowAll();
    }

    private void ChooseProcess(string? key)
    {
        process = key;
        feed.Process = DetailedProcess;
        ShowAll();
    }

    private void ForgetChoice()
    {
        group = process = null;
        feed.Choose(null);
        FilterBox.Text = "";
    }

    /// <summary>Goes back to the whole PC. A filter has to go too, or it would choose again.</summary>
    private void LetGo()
    {
        if (FilterBox.Text.Length > 0)
        {
            FilterBox.Text = "";
        }
        else
        {
            Choose(null);
        }
    }

    private void OnFilterChanged()
    {
        bool empty = FilterBox.Text.Length == 0;
        SetVisible(FilterHint, empty);
        SetVisible(ClearButton, !empty);
        if (feed.Table == null)
        {
            return;
        }
        group = process = null;
        ShowList(new Moment(feed, chosenTime));
        Choose(string.IsNullOrWhiteSpace(FilterBox.Text) ? null : groups.FirstOrDefault()?.Key);
        if (groups.Count > 0)
        {
            GroupList.ScrollIntoView(groups[0]);
        }
    }

    // ---- the keyboard

    /// <summary>Typing anywhere goes into the filter.</summary>
    private void OnTyped(object sender, TextCompositionEventArgs e)
    {
        if (FilterBox.IsKeyboardFocused || string.IsNullOrWhiteSpace(e.Text) || char.IsControl(e.Text[0]))
        {
            return;
        }
        SetFilter(FilterBox.Text + e.Text);
        e.Handled = true;
    }

    private void SetFilter(string text)
    {
        FilterBox.Focus();
        FilterBox.Text = text;
        FilterBox.CaretIndex = text.Length;
    }

    private void OnKey(object sender, KeyEventArgs e)
    {
        const int Page = 12;
        e.Handled = e.Key switch
        {
            Key.F5 => Reload(),
            Key.Escape => StepBack(),
            Key.Back => DeleteFromFilter(),
            Key.Down => MoveChoice(1),
            Key.Up => MoveChoice(-1),
            Key.PageDown => MoveChoice(Page),
            Key.PageUp => MoveChoice(-Page),
            _ => false,
        };
    }

    private bool StepBack()
    {
        if (FilterBox.Text.Length > 0)
        {
            FilterBox.Text = "";
        }
        else if (process != null)
        {
            ChooseProcess(null);
        }
        else if (group != null)
        {
            Choose(null);
        }
        else if (chosenTime != null)
        {
            FollowPresent();
        }
        else
        {
            return false;
        }
        return true;
    }

    private bool DeleteFromFilter()
    {
        if (FilterBox.IsKeyboardFocused || FilterBox.Text.Length == 0)
        {
            return false;
        }
        SetFilter(FilterBox.Text.Substring(0, FilterBox.Text.Length - 1));
        return true;
    }

    private bool MoveChoice(int by)
    {
        if (cursor.IsKeyboardFocused || ProcessList.IsKeyboardFocusWithin || groups.Count == 0)
        {
            return false;
        }
        int current = Row.Find(groups, group);
        int next = current < 0 ? 0 : Math.Max(0, Math.Min(groups.Count - 1, current + by));
        Choose(groups[next].Key);
        GroupList.ScrollIntoView(groups[next]);
        return true;
    }

    // ---- choosing the moment

    private void FollowPresent()
    {
        chosenTime = feed.End = null;
        Reload();
    }

    private void LookAt(int step)
    {
        if (feed.Table is not { } table)
        {
            return;
        }
        bool wasLive = chosenTime == null;
        chosenTime = table.EndOf(step);
        feed.End ??= table.To;
        if (wasLive)
        {
            feed.Freeze(); // the picture stands still while the user looks back
        }
        ShowAll();
    }

    /// <summary>Puts the chosen moment into the visible time, one of so many parts from its end.</summary>
    private void LookAround(int parts)
    {
        if (chosenTime is long time)
        {
            feed.End = Math.Min(Format.ToUnixMs(DateTime.UtcNow), time + feed.Range.Length / parts);
        }
    }

    private void JumpTo(Incident incident)
    {
        if (look.Range > TimeRange.Detailed)
        {
            Ranges.Index = look.Range = TimeRange.Detailed;
            feed.Range = TimeRange.All[TimeRange.Detailed];
        }
        chosenTime = incident.Peak != 0 ? incident.Peak : incident.Start;
        LookAround(parts: 3);
        sortBy = incident.SortBy;
        Sides.Index = 0;
        Modes.Index = 0;
        feed.Mode = GroupMode.Owner;
        ForgetChoice();
        if (!string.IsNullOrEmpty(incident.Who))
        {
            group = incident.Who;
            feed.Choose(group);
        }
        Reload();
    }

    // ---- showing it

    /// <summary>Reads everything again.</summary>
    private bool Reload()
    {
        stoppedAt = null;
        feed.Restart();
        return true;
    }

    private void FollowFeed()
    {
        feed.Loaded += (_, _) => ShowAll();
        feed.Ticked += (_, _) =>
        {
            if (look.Threads && feed.Tick is { } tick)
            {
                ThreadGrid.Add(tick.Last, tick.Step, feed.Now?.Threads);
            }
            Show(ticked: true);
        };
        feed.StatusChanged += (_, _) => ShowStatus();
        feed.Trouble += (_, text) => Complain(text);
        feed.Starting += (_, _) => Footer.Text = "Starting the recorder…";
    }

    private void Complain(string text)
    {
        TroubleText.Text = text;
        SetVisible(Trouble, text.Length > 0);
    }

    private void ShowAll() => Show(ticked: false);

    /// <param name="ticked">Whether only time has gone on.</param>
    private void Show(bool ticked)
    {
        if (feed.Table == null)
        {
            return;
        }
        var moment = new Moment(feed, chosenTime);
        ShowList(moment);
        if (!ticked || IsGraphDue())
        {
            ShowGraph(moment);
        }
        ShowDetails(moment);
        ShowStatus();
    }

    /// <summary>The incidents at the top and the line at the bottom.</summary>
    private void ShowStatus()
    {
        if (feed.Table == null)
        {
            return;
        }
        var moment = new Moment(feed, chosenTime);
        ShowIncidents(moment);
        Footer.Text = StatusLine.Text(feed.Status, moment);
    }

    private const int IncidentsInBar = 6;
    private string incidentsShown = "";

    private void ShowIncidents(Moment moment)
    {
        Incident[] incidents = [.. (feed.Status.Incidents ?? []).OrderByDescending(e => e.Start)];
        string shown = string.Join(
            "|",
            incidents.Take(IncidentsInBar).Select(e => $"{e.Start} {e.Name} {e.Value}").Prepend($"{chosenTime} {incidents.Length}")
        );
        if (shown == incidentsShown)
        {
            return;
        }
        incidentsShown = shown;
        Incidents.Children.Clear();
        Button now = Pill("Now", moment.IsNow);
        now.Click += (_, _) => FollowPresent();
        if (chosenTime != null)
        {
            Pill(moment.Stamp, pressed: true).IsHitTestVisible = false;
        }
        foreach (Incident incident in incidents.Take(IncidentsInBar))
        {
            var button = new IncidentButton(incident);
            button.Click += (_, _) => JumpTo(incident);
            Incidents.Children.Add(button);
        }
        if (incidents.Length == 0)
        {
            var hint = new TextBlock { Text = "Spikes and memory problems will be listed here.", Margin = new Thickness(6, 6, 0, 0) };
            hint.SetResourceReference(StyleProperty, "DimText");
            Incidents.Children.Add(hint);
        }
        const int AlwaysFit = 2;
        SetVisible(AllIncidentsButton, incidents.Length > AlwaysFit);
        AllIncidentsButton.Content = $"All events ({incidents.Length})";
    }

    private Button Pill(string text, bool pressed)
    {
        var button = new Button
        {
            Content = text,
            Margin = new Thickness(0, 0, 6, 4),
            Padding = new Thickness(12, 4, 12, 5),
        };
        if (pressed)
        {
            button.SetResourceReference(StyleProperty, "PrimaryButton");
        }
        Incidents.Children.Add(button);
        return button;
    }

    private static void SetVisible(UIElement element, bool visible) =>
        element.Visibility = visible ? Visibility.Visible : Visibility.Collapsed;

    // ---- dialogs

    private void OpenIncidents()
    {
        var dialog = new IncidentsDialog(feed.Status.Incidents ?? []) { Owner = this };
        if (dialog.ShowDialog() == true && dialog.Chosen is { } incident)
        {
            JumpTo(incident);
        }
    }

    private async Task OpenSettingsAsync()
    {
        var dialog = new SettingsDialog(feed.Status) { Owner = this };
        dialog.ShowDialog();
        try
        {
            if (dialog.TraceNetwork)
            {
                await client.PostAsync<Empty, Empty>("api/trace", new Empty());
                Reload();
            }
            else if (dialog.Change != null)
            {
                await client.PostAsync<SettingsChange, Status>("api/settings", dialog.Change);
                await feed.RefreshStatusAsync();
            }
        }
        catch (OperationCanceledException)
        {
            // The user has chosen something else in the meantime, which reads the status too.
        }
        catch (Exception e) when (e is RecorderOfflineException or InvalidOperationException)
        {
            Complain(e.Message);
        }
    }

    /// <summary>Asks what stopping a row would stop, and does it if the user agrees.</summary>
    private async Task StopAsync(string key, GroupMode mode)
    {
        try
        {
            var question = new StopRequest { Key = key, Mode = mode.Name() };
            StopAnswer answer = await client.PostAsync<StopRequest, StopAnswer>("api/stop", question);
            if (new StopDialog(answer) { Owner = this }.ShowDialog() == true)
            {
                var order = new StopRequest
                {
                    Key = key,
                    Mode = mode.Name(),
                    Really = true,
                    Agreed = [.. answer.Processes.Select(p => p.Key)],
                };
                await client.PostAsync<StopRequest, StopAnswer>("api/stop", order);
            }
        }
        catch (Exception e) when (e is RecorderOfflineException or InvalidOperationException)
        {
            Complain(e.Message);
        }
    }
}
