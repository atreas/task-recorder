using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using TaskRecorder.Controls;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder;

public partial class MainWindow
{
    private readonly GraphCursor cursor;
    private readonly ToggleButton threadsButton = new() { FontSize = 11, HorizontalAlignment = HorizontalAlignment.Right };
    private IReadOnlyList<MetricChip> chips = [];
    private double? stoppedAt; // the time that was at the right edge when the graph was stopped
    private DateTime drawn;

    private void BuildGraph()
    {
        cursor.Describe = DescribeStep;
        cursor.Known = step => feed.Table?.Has(step) ?? false;
        cursor.Picked += (_, step) =>
        {
            if (chosenTime == null)
            {
                stoppedAt = Graph.Flowing ? Format.UnixMs(DateTime.UtcNow) - Graph.Lag : null;
            }
            LookAt(step);
        };
        CursorHost.Child = cursor;

        chips = [.. Metrics.All.Select(m => new MetricChip(m, shown: (look.Hidden & (1 << (int)m)) == 0))];
        foreach (MetricChip chip in chips)
        {
            Graph.Shown[(int)chip.Metric] = chip.IsChecked == true;
            chip.Click += (_, _) => OnChipClicked();
            Chips.Children.Add(chip.Metric == Metric.Cpu ? WithThreadsButton(chip) : chip);
        }
        Chips.SizeChanged += (_, e) => FitChips(e.NewSize.Width / chips.Count);
        ShowThreads();
    }

    /// <summary>The chip for CPU has a second button in its corner.</summary>
    private Grid WithThreadsButton(MetricChip chip)
    {
        threadsButton.IsChecked = look.Threads;
        threadsButton.Padding = new Thickness(6, 0, 6, 1);
        threadsButton.ToolTip = "Show or hide a small graph for each processor thread";
        AutomationProperties.SetName(threadsButton, "Show each processor thread");
        threadsButton.Click += (_, _) =>
        {
            look.Threads = feed.Threads = threadsButton.IsChecked == true;
            look.Save();
            ShowThreads();
        };
        var both = new Grid();
        both.Children.Add(chip);
        both.Children.Add(threadsButton);
        return both;
    }

    private void FitChips(double width)
    {
        const double Narrow = 172;
        const double VeryNarrow = 140;
        bool narrow = width < Narrow;
        foreach (MetricChip chip in chips)
        {
            chip.SetNarrow(narrow);
        }
        threadsButton.Content = width < VeryNarrow ? "▦" : "Threads";
        threadsButton.VerticalAlignment = narrow ? VerticalAlignment.Top : VerticalAlignment.Bottom;
        threadsButton.Margin = narrow ? new Thickness(0, 5, 12, 0) : new Thickness(0, 0, 12, 5);
    }

    private void OnChipClicked()
    {
        if (chips.All(c => c.IsChecked != true))
        {
            foreach (MetricChip chip in chips)
            {
                chip.IsChecked = true; // hiding the last line brings all of them back
            }
        }
        look.Hidden = 0;
        foreach (MetricChip chip in chips)
        {
            Graph.Shown[(int)chip.Metric] = chip.IsChecked == true;
            look.Hidden |= chip.IsChecked == true ? 0 : 1 << (int)chip.Metric;
        }
        look.Save();
        if (feed.Table != null)
        {
            ShowGraph(new Moment(feed, chosenTime));
        }
    }

    /// <summary>The threads get a third of the graph's space while they are shown.</summary>
    private void ShowThreads()
    {
        ThreadsRow.Height = look.Threads ? new GridLength(1, GridUnitType.Star) : new GridLength(0);
        GraphRow.Height = new GridLength(look.Threads ? 2 : 1, GridUnitType.Star);
        SetVisible(ThreadGrid, look.Threads);
        ThreadGrid.Clear(look.Threads ? Environment.ProcessorCount : 0);
    }

    /// <summary>The graph is drawn when there is a new point, and not for every tick.</summary>
    private bool IsGraphDue()
    {
        const long LongStep = 12_000;
        const long Often = 4000;
        const long Seldom = 20_000;
        const long Slack = 300; // ticks are not exactly a second apart
        long step = feed.Table!.Step;
        long every = step > LongStep ? Seldom : Math.Min(step, Often);
        return (DateTime.UtcNow - drawn).TotalMilliseconds > every - Slack;
    }

    private void ShowGraph(Moment moment)
    {
        drawn = DateTime.UtcNow;
        UsageTable table = moment.Table;
        Graph.Data = table;
        Graph.Percent = Percent(table);
        Graph.Span = feed.Range.Length;
        Graph.Lag = feed.Range.Lag;
        Graph.Flowing = moment.IsNow && Graph.Lag > 0;
        Graph.StillAt = stoppedAt ?? table.To;
        Graph.Top = look.Zoom ? ZoomedTop() : 100;
        Graph.Times = Times(moment);
        Graph.Refresh();
        cursor.InvalidateVisual();
    }

    private double ZoomedTop()
    {
        const float Least = .01f;
        IEnumerable<float> shown = Metrics.All.Where(m => Graph.Shown[(int)m]).SelectMany(m => Graph.Percent[(int)m]);
        return Math.Min(100, Scale.RoundUp(shown.Where(v => !float.IsNaN(v)).Append(Least).Max()));
    }

    private string[] Times(Moment moment)
    {
        const long Minute = 60_000;
        const long Day = 24 * 60 * Minute;
        if (Graph.Flowing && Graph.Span == Minute)
        {
            return ["60 seconds ago", "30 seconds", "now"];
        }
        double edge = Graph.Flowing ? Format.UnixMs(DateTime.UtcNow) - Graph.Lag : Graph.StillAt;
        string At(double parts)
        {
            long time = (long)(edge - Graph.Span * parts);
            return Graph.Span > Day ? Format.DayAndClock(time) : Format.Clock(time, seconds: Graph.Span < 10 * Minute);
        }
        return [At(1), At(.5), moment.IsNow ? "now" : At(0)];
    }

    /// <summary>
    /// A line for each metric: how much of all processors, all memory, the
    /// disk's time and the network's speed is used. NaN where nothing is known.
    /// </summary>
    private float[][] Percent(UsageTable table)
    {
        Group? subject = History();
        bool unknown = group != null && subject == null;
        bool needsWsl = (subject != null ? subject.Side : Side) == Group.Wsl;
        var lines = new float[Metrics.Shown][];
        foreach (Metric metric in Metrics.All)
        {
            float[] line = lines[(int)metric] = new float[table.Steps];
            for (int i = 0; i < line.Length; i++)
            {
                bool known = !unknown && table.Has(i) && (!needsWsl || table.HasWsl(i)) && (metric != Metric.Disk || table.HasBusy(i));
                line[i] = known
                    ? (float)
                        table.Share(metric, i, subject?.At(metric, i) ?? Total(table, metric, i), wholePc: subject == null && Side == null)
                    : float.NaN;
            }
        }
        return lines;
    }

    /// <summary>What the chosen app or process used over the whole visible time.</summary>
    private Group? History() => process != null ? feed.Members?.Find(process) : feed.Table?.Find(group);

    /// <summary>What the whole PC or one side of it used. As in Task Manager, WSL's cache counts as used memory.</summary>
    private double Total(UsageTable table, Metric metric, int step)
    {
        const double AllProcessors = 10_000; // the two sides are not measured at the very same moment
        double total = (Side != Group.Windows ? table.Wsl(metric, step) : 0) + (Side != Group.Wsl ? table.Windows(metric, step) : 0);
        return metric switch
        {
            Metric.Cpu => Math.Min(total, AllProcessors),
            Metric.Memory when Side == null => total + table.Cache(step),
            _ => total,
        };
    }

    /// <summary>What the box at the pointer says: every line's value, and who had most of it.</summary>
    private IReadOnlyList<TipLine> DescribeStep(int step)
    {
        UsageTable table = feed.Table!;
        Group? subject = History();
        if (group != null && subject == null)
        {
            return [];
        }
        var lines = new List<TipLine>();
        Metric[] shown = [.. Metrics.All.Where(m => Graph.Shown[(int)m])];
        int users = shown.Length > 2 ? 1 : 3;
        foreach (Metric metric in shown)
        {
            double amount = subject?.At(metric, step) ?? Total(table, metric, step);
            float percent = step < Graph.Percent[(int)metric].Length ? Graph.Percent[(int)metric][step] : float.NaN;
            string part = metric == Metric.Cpu || float.IsNaN(percent) ? "" : $"  ({Format.Percent(percent)})";
            lines.Add(new TipLine(Palette.Of(metric), metric.Name(), Format.Amount(metric, amount) + part));
            if (subject == null)
            {
                lines.AddRange(
                    table
                        .All.Where(g => IsOnSide(g) && g.Key != Group.CacheKey && g.At(metric, step) > 0)
                        .OrderByDescending(g => g.At(metric, step))
                        .Take(users)
                        .Select(g => new TipLine(null, g.Name ?? "", Format.Amount(metric, g.At(metric, step))))
                );
            }
        }
        return lines;
    }
}
