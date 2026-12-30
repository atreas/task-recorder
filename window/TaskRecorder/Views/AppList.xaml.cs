using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows.Controls;
using System.Windows.Input;
using TaskRecorder.Controls;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Views;

/// <summary>The left half: what uses the PC, sorted and filtered.</summary>
public partial class AppList : UserControl
{
    /// <summary>
    /// What gets the strongest shade in a column, unless something uses even
    /// more: 15 % CPU, 8 GB, 20 MB/s, 8 Mb/s and 30 % GPU.
    /// </summary>
    private static readonly double[] StrongestShade = [1500, 8192, 20_480, 8000, 3000];

    private readonly RowList rows;
    private readonly IReadOnlyList<GridViewColumnHeader> headers; // by metric
    private readonly SteadyOrder<Group> order = new();
    private string? chosen;

    public AppList()
    {
        InitializeComponent();
        rows = new RowList(List);
        rows.Selected += (_, row) => Chosen?.Invoke(this, row.Key);
        RowMenu.AddTo(List, key => TargetOf?.Invoke(key));
        List.PreviewMouseLeftButtonDown += LetGoOfChosen;
        List.SizeChanged += (_, _) => FitNameColumn();

        headers = [CpuHeader, MemoryHeader, DiskHeader, NetworkHeader, GpuHeader];
        foreach (Metric metric in Metrics.All)
        {
            headers[(int)metric].Click += (_, _) => SortAsked?.Invoke(this, metric);
        }
        Modes.Offer(["By owner", "By program", "By process"]);
        Modes.Chosen += (_, _) => ModeChosen?.Invoke(this, (GroupMode)Modes.Index);
        FilterBox.TextChanged += (_, _) => OnFilterChanged();
        ClearButton.Click += (_, _) => FilterBox.Text = "";
    }

    /// <summary>The user has chosen the row with this key, or none.</summary>
    public event EventHandler<string?>? Chosen;

    public event EventHandler<GroupMode>? ModeChosen;

    public event EventHandler<Metric>? SortAsked;

    public event EventHandler? FilterChanged;

    /// <summary>Returns what the row with a key stands for, for its menu.</summary>
    public Func<string, Target>? TargetOf { get; set; }

    public GroupFilter Filter { get; private set; } = new("");

    /// <summary>The key of the first row, or null if there is none.</summary>
    public string? First => rows.Count > 0 ? rows[0].Key : null;

    public void Show(Scene scene)
    {
        Moment moment = scene.Moment;
        Modes.Index = (int)scene.Choice.Mode;
        chosen = scene.Choice.Row;
        ShowHeaders(scene);
        IReadOnlyList<Group> groups = moment.IsKnown ? Arrange(scene) : [];
        double[] highest =
        [
            .. Metrics.All.Select(m =>
                groups.Where(g => g.Key != Group.CacheKey).Select(g => g.At(m, moment.Step)).Append(StrongestShade[(int)m]).Max()
            ),
        ];
        bool processes = moment.Table.Mode == GroupMode.Process;
        rows.Fill(groups, chosen, (row, group) =>
        {
            int count = (int)Math.Round(group.At(Metric.Count, moment.Step));
            row.Name = group.Name ?? "";
            row.About = group.About + (!processes && count > 1 ? $", {count} processes" : "");
            row.WindowsFile = group.WindowsFile;
            row.Icon = ProgramIcons.For(group, processes);
            row.ShowNumbers(group, moment.Step, highest);
        });
        EmptyText.SetVisible(groups.Count == 0);
        EmptyText.Text =
            !moment.IsKnown ? "Nothing was recorded at this moment."
            : Filter.Empty ? "Nothing is running here."
            : $"No app matches “{Filter.Text}”.";
    }

    public void ScrollToTop() => rows.ScrollTo(0);

    /// <summary>Returns false if there is no filter.</summary>
    public bool ClearFilter()
    {
        bool any = FilterBox.Text.Length > 0;
        FilterBox.Text = "";
        return any;
    }

    // ---- the keyboard, if the focus is somewhere else

    /// <summary>Goes on typing the filter. Returns false if its box has the focus.</summary>
    public bool Type(string text)
    {
        if (FilterBox.IsKeyboardFocused)
        {
            return false;
        }
        SetFilter(FilterBox.Text + text);
        return true;
    }

    /// <summary>Deletes the last letter. Returns false if there is none, or if the box has the focus.</summary>
    public bool DeleteLetter()
    {
        if (FilterBox.IsKeyboardFocused || FilterBox.Text.Length == 0)
        {
            return false;
        }
        SetFilter(FilterBox.Text.Substring(0, FilterBox.Text.Length - 1));
        return true;
    }

    /// <summary>Chooses a row that is further down, or up. Returns false if there are none.</summary>
    public bool Move(int by)
    {
        if (rows.Count == 0)
        {
            return false;
        }
        int at = rows.Find(chosen);
        int next = at < 0 ? 0 : Math.Max(0, Math.Min(rows.Count - 1, at + by));
        Chosen?.Invoke(this, rows[next].Key);
        rows.ScrollTo(rows.Find(chosen));
        return true;
    }

    private void SetFilter(string text)
    {
        FilterBox.Focus();
        FilterBox.Text = text;
        FilterBox.CaretIndex = text.Length;
    }

    private void OnFilterChanged()
    {
        Filter = new GroupFilter(FilterBox.Text);
        FilterHint.SetVisible(FilterBox.Text.Length == 0);
        ClearButton.SetVisible(FilterBox.Text.Length > 0);
        FilterChanged?.Invoke(this, EventArgs.Empty);
    }

    /// <summary>A second click on the chosen row lets go of it.</summary>
    private void LetGoOfChosen(object sender, MouseButtonEventArgs e)
    {
        if (e.OriginalSource.FindRow() is { } row && row.Key == chosen)
        {
            Chosen?.Invoke(this, null);
            e.Handled = true;
        }
    }

    private IReadOnlyList<Group> Arrange(Scene scene)
    {
        (Moment moment, Selection choice) = (scene.Moment, scene.Choice);
        IEnumerable<Group> groups = moment.Apps.All.Where(g => choice.Includes(g) && g.Active(moment.Step) && Filter.Matches(g));
        return order.Arrange(
            groups.HighestFirst(choice.SortBy, moment.Step),
            about: (choice.SortBy, choice.Side, moment.Table.Mode, Filter.Text, moment.IsAverage),
            live: moment.IsAverage
        );
    }

    private void ShowHeaders(Scene scene)
    {
        Moment moment = scene.Moment;
        string when =
            moment.IsAverage ? " (5 s average)"
            : moment.IsNow ? ""
            : $", at {moment.Stamp}" + (moment.IsKnown ? "" : " (not recording)");
        SetHeader(NameHeader, moment.Table.Mode.Heading() + when, bright: !moment.IsNow);
        foreach (Metric metric in Metrics.All)
        {
            bool sorted = metric == scene.Choice.SortBy;
            SetHeader(headers[(int)metric], metric.Name() + (sorted ? " ▾" : ""), bright: sorted);
        }
    }

    private static void SetHeader(GridViewColumnHeader header, string text, bool bright)
    {
        header.Content = text;
        header.Foreground = bright ? Palette.Ink : Palette.Dim;
    }

    /// <summary>The names get the width that the numbers leave.</summary>
    private void FitNameColumn()
    {
        const double Least = 140;
        GridViewColumnCollection columns = ((GridView)List.View).Columns;
        double others = columns.Skip(1).Sum(c => c.ActualWidth) + (double)FindResource("ScrollBarWidth") + 2;
        columns[0].Width = Math.Max(Least, List.ActualWidth - others);
    }
}
