using System;
using System.Collections.Generic;
using System.Collections.ObjectModel;
using System.IO;
using System.Linq;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;
using System.Windows.Media;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder;

public partial class MainWindow
{
    /// <summary>
    /// What gets the strongest shade in a column, unless something uses even
    /// more: 15 % CPU, 8 GB, 20 MB/s and 8 Mb/s.
    /// </summary>
    private static readonly double[] StrongestShade = [1500, 8192, 20_480, 8000];

    private readonly ObservableCollection<Row> groups = [];
    private readonly SteadyOrder<Group> groupOrder = new();
    private bool showing; // the program changes the selection, not the user

    private IReadOnlyList<GridViewColumnHeader> NumberHeaders => [CpuHeader, MemoryHeader, DiskHeader, NetworkHeader];

    private void BuildList()
    {
        GroupList.ItemsSource = groups;
        foreach (Metric metric in Metrics.All)
        {
            NumberHeaders[(int)metric].Click += (_, _) => SortBy(metric);
        }
        GroupList.SizeChanged += (_, _) => FitNameColumn();
        GroupList.SelectionChanged += (_, _) =>
        {
            if (!showing && GroupList.SelectedItem is Row row)
            {
                Choose(row.Key);
            }
        };
        GroupList.PreviewMouseLeftButtonDown += (_, e) =>
        {
            if (RowAt(e) is Row row && row.Key == group)
            {
                Choose(null); // a second click lets go
                e.Handled = true;
            }
        };
        GroupList.MouseRightButtonUp += (_, e) => OpenMenu(GroupList, RowAt(e), feed.Mode);
    }

    private void SortBy(Metric metric)
    {
        sortBy = metric;
        ShowAll();
        if (groups.Count > 0)
        {
            GroupList.ScrollIntoView(groups[0]);
        }
    }

    /// <summary>The names get the width that the numbers leave.</summary>
    private void FitNameColumn()
    {
        const double ScrollBar = 14;
        const double Least = 160;
        GridViewColumnCollection columns = ((GridView)GroupList.View).Columns;
        columns[0].Width = Math.Max(Least, GroupList.ActualWidth - ScrollBar - columns.Skip(1).Sum(c => c.ActualWidth));
    }

    private bool IsOnSide(Group? one) => one != null && (Side == null || one.Side == Side);

    private Group? FindGroup(string key) => (chosenTime == null ? feed.Tick?.Find(key) : null) ?? feed.Table?.Find(key);

    private void ShowList(Moment moment)
    {
        ShowHeaders(moment);
        var filter = new GroupFilter(FilterBox.Text);
        IReadOnlyList<Group> shown = moment.IsKnown ? Sorted(moment, filter) : [];
        double[] highest =
        [
            .. Metrics.All.Select(m =>
                shown.Where(g => g.Key != Group.CacheKey).Select(g => g.At(m, moment.Step)).Append(StrongestShade[(int)m]).Max()
            ),
        ];
        showing = true;
        Row.Fill(groups, shown, (row, one) =>
        {
            int count = (int)Math.Round(one.At(Metric.Count, moment.Step));
            row.Name = one.Name ?? "";
            row.About = one.About + (feed.Mode != GroupMode.Process && count > 1 ? $", {count} processes" : "");
            row.Spoken = $"{row.Name}, {row.About}";
            row.Exe = ProcessFacts.ProgramFile(one);
            row.Icon = ProgramIcons.For(one, isProcess: feed.Mode == GroupMode.Process);
            row.ShowNumbers(one, moment.Step, highest);
        });
        GroupList.SelectedIndex = Row.Find(groups, group);
        showing = false;
        SetVisible(EmptyText, groups.Count == 0);
        EmptyText.Text =
            !moment.IsKnown ? "Nothing was recorded at this moment."
            : filter.Empty ? "Nothing is running here."
            : $"No app matches “{filter.Text}”.";
    }

    private IReadOnlyList<Group> Sorted(Moment moment, GroupFilter filter)
    {
        IEnumerable<Group> matching = moment.Apps.All.Where(g => IsOnSide(g) && g.Active(moment.Step) && filter.Matches(g));
        return groupOrder.Arrange(Highest(matching, moment.Step), $"{sortBy}|{Side}|{feed.Mode}|{filter.Text}", moment.IsNow);
    }

    /// <summary>The highest first. What is equal always stays in the same order.</summary>
    private IEnumerable<T> Highest<T>(IEnumerable<T> all, int step)
        where T : Group =>
        all.OrderByDescending(g => g.At(sortBy, step))
            .ThenByDescending(g => g.At(Metric.Memory, step))
            .ThenBy(g => g.Key, StringComparer.Ordinal);

    private void ShowHeaders(Moment moment)
    {
        string when = moment.IsNow ? " (5 s average)" : $", at {moment.Stamp}{(moment.IsKnown ? "" : " (not recording)")}";
        SetHeader(NameHeader, feed.Mode.Heading() + when, bright: !moment.IsNow);
        foreach (Metric metric in Metrics.All)
        {
            bool sorted = metric == sortBy;
            SetHeader(NumberHeaders[(int)metric], metric.Name() + (sorted ? " ▾" : ""), bright: sorted);
        }
    }

    private static void SetHeader(GridViewColumnHeader header, string text, bool bright)
    {
        header.Content = text;
        header.Foreground = bright ? Palette.Ink : Palette.Dim;
    }

    private static Row? RowAt(MouseButtonEventArgs e)
    {
        var at = e.OriginalSource as DependencyObject;
        while (at is not (null or ListBoxItem))
        {
            at = at is Visual ? VisualTreeHelper.GetParent(at) : LogicalTreeHelper.GetParent(at);
        }
        return (at as ListBoxItem)?.DataContext as Row;
    }

    private void OpenMenu(UIElement target, Row? row, GroupMode mode)
    {
        if (row == null)
        {
            return;
        }
        var menu = new ContextMenu { PlacementTarget = target };
        void Add(string text, Action action)
        {
            var item = new MenuItem { Header = text };
            item.Click += (_, _) => action();
            menu.Items.Add(item);
        }
        if (new Group { Key = row.Key }.HasProcesses)
        {
            string key = row.Key;
            Add("Stop…", () => _ = StopAsync(key, mode));
        }
        if (row.Exe is string exe && File.Exists(exe))
        {
            Add("Open file location", () => Native.ShowInExplorer(exe));
        }
        if (row.Command is { Length: > 0 } command)
        {
            Add("Copy command", () => Native.Copy(command));
        }
        menu.IsOpen = menu.Items.Count > 0;
    }
}
