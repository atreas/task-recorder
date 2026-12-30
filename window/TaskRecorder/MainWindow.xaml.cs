using System;
using System.Linq;
using System.Threading.Tasks;
using System.Windows;
using System.Windows.Input;
using TaskRecorder.Connection;
using TaskRecorder.Dialogs;
using TaskRecorder.Model;
using TaskRecorder.Views;

namespace TaskRecorder;

/// <summary>
/// The list of apps on the left, and one of them or the whole PC on the right.
/// Whatever the user does changes <see cref="choice"/> or <see cref="look"/>
/// and ends in <see cref="Update"/>: the feed gets what is missing for that, and
/// all parts of the window show the result.
/// </summary>
public partial class MainWindow : Window
{
    private readonly IRecorder recorder;
    private readonly Feed feed;
    private readonly Look look;
    private readonly Selection choice = new();
    private bool chooseFirst; // as soon as the list is filtered

    public MainWindow(IRecorder recorder, Feed feed, Look look)
    {
        (this.recorder, this.feed, this.look) = (recorder, feed, look);
        InitializeComponent();
        Native.UseDarkTitleBar(this);
        PrepareLayout();
        ListenToChoices();
        ListenToApps();
        ListenToDetails();
        ListenToUpdates();
        PreviewTextInput += OnTextInput;
        PreviewKeyDown += OnKeyDown;
        StateChanged += OnStateChanged;
        feed.Loaded += (_, _) => Show(onlyTime: false);
        feed.Updated += (_, _) => Show(onlyTime: true);
        ShowSwitches();
        Loaded += (_, _) => Update();
    }

    private TimeRange Range => TimeRange.All[look.Range];

    private void OnStateChanged(object sender, EventArgs e)
    {
        if (WindowState == WindowState.Minimized)
        {
            feed.Pause();
            Graph.Halt();
        }
        else
        {
            feed.Resume();
        }
    }

    // ---- showing it

    /// <summary>Has to be called whenever the user wants to see something else.</summary>
    private void Update()
    {
        if (!GraphSplit.Shows(Graph))
        {
            choice.FollowPresent(); // the way back is on the graph
        }
        string? group = choice.Row is { } row && Group.StandsForProcesses(row) ? row : null;
        string? process = group == null ? null : choice.DetailedProcess;
        feed.Ask(new Question(Range, choice.Mode, choice.End, group, process, look.Threads));
        Show(onlyTime: false);
    }

    /// <param name="onlyTime">Whether nothing has changed but the time.</param>
    private void Show(bool onlyTime)
    {
        if (feed.IsCurrent)
        {
            ShowNumbers(onlyTime);
        }
        ShowState(); // last, because it removes the message about an error in the lines above
    }

    private void ShowNumbers(bool onlyTime)
    {
        var scene = new Scene(feed, choice, look);
        if (ListSplit.Shows(ListCard))
        {
            Apps.Show(scene);
        }
        if (chooseFirst)
        {
            chooseFirst = false;
            Apps.ScrollToTop();
            choice.Choose(Apps.Filter.Empty ? null : Apps.First);
            Update();
            return;
        }
        Incidents.Show(scene);
        Header.Show(scene);
        MetricBar.Show(scene);
        if (GraphSplit.Shows(Graph))
        {
            Graph.Show(scene, onlyTime);
        }
        if (GraphSplit.Shows(Panes))
        {
            ShowPane(scene);
        }
        ShowTitle(scene);
    }

    /// <summary>Shows what belongs below the graph. The keyboard focus stays in there.</summary>
    private void ShowPane(Scene scene)
    {
        bool focused = Panes.IsKeyboardFocusWithin;
        FrameworkElement pane = scene.Row switch
        {
            null => SystemPane,
            { HasList: true } => MembersPane,
            _ => ProcessPane,
        };
        foreach (UIElement each in Panes.Children)
        {
            each.SetVisible(each == pane);
        }
        if (focused && !pane.IsKeyboardFocusWithin)
        {
            pane.MoveFocus(new TraversalRequest(FocusNavigationDirection.First));
        }
        if (scene.Row is not { } row)
        {
            SystemPane.Show(scene);
        }
        else if (row.HasList)
        {
            MembersPane.Show(scene);
        }
        else
        {
            ProcessPane.Show(scene, row);
        }
    }

    /// <summary>Shows what is switched on, even if there are no numbers yet.</summary>
    private void ShowSwitches()
    {
        ZoomButton.IsChecked = look.Zoom;
        MetricBar.Show(look);
    }

    private void ShowState()
    {
        SettingsButton.IsEnabled = feed.Status != null;
        StartButton.SetVisible(feed.State == RecorderState.Stopped);
        ShowUpdate();
        Complain(feed.Trouble ?? "");
        Footer.Text =
            feed.State == RecorderState.Starting ? "Starting the recorder…"
            : feed.State == RecorderState.Stopped ? "Nothing is being recorded."
            : !feed.IsCurrent || feed.Status == null ? "Loading…"
            : StatusLine.Text(feed.Status, choice.Time == null ? feed.Now?.Own : null);
    }

    /// <summary>Says that something is wrong, or "" if nothing is.</summary>
    public void Complain(string text)
    {
        Trouble.SetVisible(text.Length > 0);
        TroubleText.Announce(text);
    }

    // ---- choosing what to show

    private void ListenToChoices()
    {
        SideChoice.Offer(Sides.All.Select(Sides.Name));
        SideChoice.Chosen += (_, _) =>
        {
            choice.Side = Sides.All[SideChoice.Index];
            if (feed.Table?.Find(choice.Row) is { } row && !choice.Includes(row))
            {
                choice.Choose(null);
            }
            Update();
        };
        RangeChoice.Offer(TimeRange.All.Select(r => r.Name));
        RangeChoice.Index = look.Range;
        RangeChoice.Chosen += (_, _) =>
            Change(() =>
            {
                look.Range = RangeChoice.Index;
                LookAround(parts: 2);
            });
        ZoomButton.Switched += (_, _) => Change(() => look.Zoom = !look.Zoom);
        SettingsButton.Click += (_, _) => OpenSettings();
        StartButton.Click += (_, _) => feed.StartRecorder();
        Incidents.AllClicked += (_, _) => OpenIncidents();
        Incidents.Chosen += (_, incident) => JumpTo(incident);
        Incidents.Cleared += async (_, until) => await ClearIncidentsAsync(until);
    }

    private void ListenToApps()
    {
        Apps.Chosen += (_, key) => Choose(key);
        Apps.FilterChanged += (_, _) => ChooseFirst();
        Apps.ModeChosen += (_, mode) =>
        {
            choice.Mode = mode;
            choice.Choose(null);
            chooseFirst = true;
            Update();
        };
        Apps.SortAsked += (_, metric) =>
        {
            choice.SortBy = metric;
            Update();
            Apps.ScrollToTop();
        };
        Apps.TargetOf = key => TargetOf(key, feed.Table!.Mode);
    }

    private void ListenToDetails()
    {
        Header.ShowAllClicked += (_, _) => LetGo();
        Header.StopClicked += (_, _) =>
        {
            if (choice.DetailedProcess is { } process)
            {
                TargetOf(process, GroupMode.Process).Stop();
            }
            else if (choice.Row is { } row)
            {
                TargetOf(row, choice.Mode).Stop();
            }
        };
        MetricBar.Switched += (_, metric) => Change(() => look.Toggle(metric));
        MetricBar.ThreadsSwitched += (_, _) => Change(() => look.Threads = !look.Threads);
        Graph.Picked += (_, step) => LookAt(step);
        MembersPane.Opened += (_, key) => Open(key);
        MembersPane.TargetOf = key => TargetOf(key, GroupMode.Process);
        Graph.MomentBar.NowClicked += (_, _) => FollowPresent();
        ProcessPane.BackClicked += (_, _) => Open(null);
    }

    private void Change(Action change)
    {
        change();
        look.Save();
        ShowSwitches();
        Update();
    }

    private void Choose(string? row)
    {
        choice.Choose(row);
        Update();
    }

    /// <summary>Shows the details of a process in the chosen row, or all of them again.</summary>
    private void Open(string? process)
    {
        choice.Process = process;
        Update();
    }

    /// <summary>Goes along with the filter: the first app that matches is the chosen one.</summary>
    private void ChooseFirst()
    {
        chooseFirst = true;
        Show(onlyTime: false);
    }

    /// <summary>Goes back to the whole PC. A filter has to go too, or it would choose again.</summary>
    private void LetGo()
    {
        if (!Apps.ClearFilter())
        {
            Choose(null);
        }
    }

    // ---- choosing the moment

    private void FollowPresent()
    {
        choice.FollowPresent();
        Update();
    }

    private void LookAt(int step)
    {
        UsageTable table = feed.Table!;
        choice.Time = table.EndOf(step);
        choice.End ??= table.To; // the picture stands still while the user looks back
        Update();
    }

    /// <summary>Puts the chosen moment into the visible time, one of so many parts from its end.</summary>
    private void LookAround(int parts)
    {
        if (choice.Time is long time)
        {
            choice.End = Math.Min(Format.ToUnixMs(DateTime.UtcNow), time + Range.Length / parts);
        }
    }

    /// <summary>Shows when something happened, and who did most of it.</summary>
    private void JumpTo(Incident incident)
    {
        if (!GraphSplit.Shows(Graph))
        {
            GraphSplit.Share = GraphSplit.UsualShare;
        }
        Apps.ClearFilter();
        chooseFirst = false;
        RangeChoice.Index = look.Range = Math.Min(look.Range, TimeRange.Detailed);
        SideChoice.Index = 0;
        choice.Side = null;
        choice.Mode = GroupMode.Owner;
        choice.SortBy = incident.SortBy;
        choice.Time = incident.MomentIn(Range.Step);
        LookAround(parts: 3);
        Choose(string.IsNullOrEmpty(incident.Who) ? null : incident.Who);
    }

    // ---- the keyboard

    /// <summary>Typing anywhere goes into the filter, and brings the list back for that.</summary>
    private void OnTextInput(object sender, TextCompositionEventArgs e)
    {
        if (!look.Compact && !string.IsNullOrWhiteSpace(e.Text) && !char.IsControl(e.Text[0]))
        {
            BringListBack();
            e.Handled = Apps.Type(e.Text);
        }
    }

    private void OnKeyDown(object sender, KeyEventArgs e)
    {
        const int Page = 12; // rows
        if (Keyboard.Modifiers != ModifierKeys.None)
        {
            // On many keyboards, + needs Shift.
            e.Handled = (Keyboard.Modifiers & ~ModifierKeys.Shift) == ModifierKeys.Control && Magnify(e.Key);
            return;
        }
        e.Handled = e.Key switch
        {
            Key.F5 => ReadAgain(),
            Key.F11 => SwitchCompact(),
            Key.Escape => look.Compact ? StepOutOfCompact() : StepBack(),
            Key.Back => !look.Compact && Apps.DeleteLetter(),
            Key.Down => MoveChoice(1),
            Key.Up => MoveChoice(-1),
            Key.PageDown => MoveChoice(Page),
            Key.PageUp => MoveChoice(-Page),
            _ => false,
        };
    }

    private bool ReadAgain()
    {
        feed.Refresh();
        return true;
    }

    /// <summary>Undoes the last thing that was chosen.</summary>
    private bool StepBack()
    {
        if (Apps.ClearFilter())
        {
            return true;
        }
        if (choice.Process != null)
        {
            choice.Process = null;
        }
        else if (choice.Row != null)
        {
            choice.Choose(null);
        }
        else if (choice.Time != null)
        {
            choice.FollowPresent();
        }
        else
        {
            return false;
        }
        Update();
        return true;
    }

    /// <summary>The arrow keys choose an app, unless they do something else where the focus is.</summary>
    private bool MoveChoice(int by) =>
        ListSplit.Shows(ListCard)
        && !Graph.IsKeyboardFocusWithin
        && !Panes.IsKeyboardFocusWithin
        && !ListSplit.IsBarFocused
        && !GraphSplit.IsBarFocused
        && Apps.Move(by);

    // ---- dialogs

    private void OpenIncidents()
    {
        var dialog = new IncidentsDialog(feed.Status?.Incidents ?? []) { Owner = this };
        dialog.ShowDialog();
        if (dialog.Chosen is { } incident)
        {
            JumpTo(incident);
        }
    }

    private async Task ClearIncidentsAsync(long until)
    {
        try
        {
            await recorder.ClearIncidentsAsync(until);
        }
        catch (RecorderException)
        {
            // What could not be cleared is still there, and the feed says if the recorder is gone.
        }
        feed.Refresh();
    }

    private void OpenSettings()
    {
        new SettingsDialog(feed.Status!, recorder, look, ShowAppearance) { Owner = this }.ShowDialog();
        feed.Refresh();
    }

    private Target TargetOf(string key, GroupMode mode) => new(recorder, this, key, mode);

    // ---- a new version

    private void ListenToUpdates() => UpdateButton.Click += async (_, _) => await UpdateAsync();

    /// <summary>The version that is installed once this window is closed, or null.</summary>
    private string? Waiting => feed.Status?.Waiting is { Length: > 0 } version ? version : null;

    private void ShowUpdate()
    {
        bool waiting = Waiting != null && !look.Compact;
        News.SetVisible(waiting);
        if (waiting && UpdateButton.IsEnabled)
        {
            NewsText.Announce($"Version {Waiting} is ready. It is installed when you close this window.");
        }
    }

    private async Task UpdateAsync()
    {
        UpdateButton.IsEnabled = false;
        NewsText.Announce("Updating. This window will close and open again…");
        try
        {
            await recorder.UpdateAsync();
            return; // the setup program is about to close this window
        }
        catch (RecorderOfflineException)
        {
            return; // it was so fast that the recorder has gone already
        }
        catch (RecorderException e)
        {
            new NoticeDialog("The update did not work", e.Message) { Owner = this }.ShowDialog();
        }
        UpdateButton.IsEnabled = true;
        ShowUpdate();
    }
}
