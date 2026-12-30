using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Linq;
using System.Windows;
using System.Windows.Controls;
using TaskRecorder.Controls;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Views;

/// <summary>The graph, and above it a small one for each processor thread if the user wants them.</summary>
public sealed class GraphArea : Grid
{
    private readonly RowDefinition threadsRow = new();
    private readonly RowDefinition graphRow = new();
    private readonly ThreadGrid threads = new() { Margin = new Thickness(0, 0, 0, 8), Visibility = Visibility.Collapsed };
    private readonly UsageGraph graph = new();
    private readonly GraphCursor cursor;
    private readonly Stopwatch drawn = new();
    private Scene? scene;
    private (UsageTable Table, double Edge)? stopped; // where the graph was when the user picked a moment

    public GraphArea()
    {
        cursor = new GraphCursor(graph) { Describe = Describe, Below = MomentBar };
        cursor.Picked += (_, step) =>
        {
            if (graph.Flowing)
            {
                stopped = (scene!.Moment.Table, graph.Edge); // the picture stays as it is
            }
            Picked?.Invoke(this, step);
        };
        RowDefinitions.Add(threadsRow);
        RowDefinitions.Add(graphRow);
        SetRow(graph, 1);
        SetRow(cursor, 1);
        SetRow(MomentBar, 1);
        SetZIndex(threads, 1); // the box at its pointer may reach over the graph
        Children.Add(threads);
        Children.Add(graph);
        Children.Add(MomentBar);
        Children.Add(cursor);
    }

    /// <summary>Next to the label of the scale. It takes no room of its own, so nothing moves when it comes and goes.</summary>
    public MomentBar MomentBar { get; } =
        new()
        {
            Margin = new Thickness(42, 4, 0, 0),
            HorizontalAlignment = HorizontalAlignment.Left,
            VerticalAlignment = VerticalAlignment.Top,
            Visibility = Visibility.Collapsed,
        };

    /// <summary>The user has picked a step of the table.</summary>
    public event EventHandler<int>? Picked;

    /// <param name="onlyTime">Whether nothing has changed but the time.</param>
    public void Show(Scene scene, bool onlyTime)
    {
        this.scene = scene;
        ShowThreads(scene);
        if (!onlyTime || IsDue(scene.Moment.Table))
        {
            ShowLines(scene);
        }
        MomentBar.Show(scene.Moment);
        cursor.Show(scene.Moment.IsNow ? null : scene.Moment.TableStep);
    }

    public void Halt()
    {
        graph.Halt();
        threads.Halt();
    }

    /// <summary>The threads get a third of the space while they are shown.</summary>
    private void ShowThreads(Scene scene)
    {
        bool wanted = scene.Look.Threads;
        threads.SetVisible(wanted);
        threadsRow.Height = new GridLength(wanted ? 1 : 0, GridUnitType.Star);
        graphRow.Height = new GridLength(wanted ? 2 : 1, GridUnitType.Star);
        if (threads.Appearance != scene.Look.Appearance)
        {
            threads.Appearance = scene.Look.Appearance;
            threads.Refresh();
        }
        threads.SetLookingBack(!scene.Moment.IsNow);
        if (scene.Threads is { } ticks)
        {
            threads.Show(ticks);
        }
    }

    /// <summary>The graph is drawn when there is a new point, and not for every tick.</summary>
    private bool IsDue(UsageTable table)
    {
        const long LongStep = 12_000;
        const long Often = 4000;
        const long Seldom = 20_000;
        const long Slack = 300; // ticks are not exactly a second apart
        long every = table.Step > LongStep ? Seldom : Math.Min(table.Step, Often);
        return !drawn.IsRunning || drawn.ElapsedMilliseconds > every - Slack;
    }

    private void ShowLines(Scene scene)
    {
        drawn.Restart();
        UsageTable table = scene.Moment.Table;
        graph.Appearance = scene.Look.Appearance;
        graph.Data = table;
        graph.Span = table.Range.Length;
        graph.Lag = table.Range.Lag;
        graph.Flowing = scene.Moment.IsNow && graph.Lag > 0;
        graph.StillAt = stopped is { } then && then.Table == table ? then.Edge : table.To;
        foreach (Metric metric in Metrics.All)
        {
            graph.Shown[(int)metric] = scene.Look.Shows(metric);
            graph.Percent[(int)metric] = [.. Enumerable.Range(0, table.Steps).Select(i => (float)scene.Subject.Percent(metric, i))];
        }
        graph.Top = scene.Look.Zoom ? ZoomedTop() : 100;
        graph.Times = Times(scene.Moment);
        graph.Refresh();
    }

    private double ZoomedTop()
    {
        const float Least = .01f;
        IEnumerable<float> shown = Metrics.All.Where(m => graph.Shown[(int)m]).SelectMany(m => graph.Percent[(int)m]);
        return Math.Min(100, Scale.RoundUp(shown.Where(v => !float.IsNaN(v)).Append(Least).Max()));
    }

    private string[] Times(Moment moment)
    {
        const long Minute = 60_000;
        const long Day = 24 * 60 * Minute;
        if (graph.Flowing && graph.Span == Minute)
        {
            return ["60 seconds ago", "30 seconds", "now"];
        }
        double edge = graph.Edge;
        string At(double parts)
        {
            long time = (long)(edge - graph.Span * parts);
            return graph.Span > Day ? Format.DayAndClock(time) : Format.Clock(time, seconds: graph.Span < 10 * Minute);
        }
        return [At(1), At(.5), moment.IsNow ? "now" : At(0)];
    }

    /// <summary>What the box at the pointer says: every line's value, and for the whole PC who had most of it.</summary>
    private IReadOnlyList<TipLine> Describe(int step)
    {
        if (scene is not { } now || !now.Subject.Knows(step))
        {
            return [];
        }
        var lines = new List<TipLine>();
        Metric[] shown = [.. Metrics.All.Where(now.Look.Shows)];
        int users = shown.Length > 2 ? 1 : 3;
        foreach (Metric metric in shown)
        {
            if (!now.Moment.Table.Measured(metric, step))
            {
                continue;
            }
            double percent = now.Subject.Percent(metric, step);
            string part = metric is Metric.Cpu or Metric.Gpu || double.IsNaN(percent) ? "" : $"  ({Format.Percent(percent)})";
            lines.Add(new TipLine(Palette.Of(metric), metric.Name(), Format.Amount(metric, now.Subject.At(metric, step)) + part));
            if (now.Row == null)
            {
                lines.AddRange(
                    now.Moment.Table.All.Where(g => now.Choice.Includes(g) && g.Key != Group.CacheKey && g.At(metric, step) > 0)
                        .OrderByDescending(g => g.At(metric, step))
                        .Take(users)
                        .Select(g => new TipLine(null, g.Name ?? "", Format.Amount(metric, g.At(metric, step))))
                );
            }
        }
        return lines;
    }
}
