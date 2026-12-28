using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>The value of each metric, above the graph.</summary>
public sealed class MetricBar : UniformGrid
{
    private readonly IReadOnlyList<MetricChip> chips = [.. Metrics.All.Select(m => new MetricChip(m))];

    /// <summary>It lies in the corner of the chip for CPU.</summary>
    private readonly SwitchButton threads = new()
    {
        FontSize = 11,
        HorizontalAlignment = HorizontalAlignment.Right,
        ToolTip = "Show or hide a small graph for each processor thread",
    };

    public MetricBar()
    {
        Rows = 1;
        AutomationProperties.SetName(threads, "Show each processor thread");
        threads.Switched += (_, _) => ThreadsSwitched?.Invoke(this, EventArgs.Empty);
        foreach (MetricChip chip in chips)
        {
            chip.Switched += (_, _) => Switched?.Invoke(this, chip.Metric);
            var place = new Grid();
            place.Children.Add(chip);
            if (chip.Metric == Metric.Cpu)
            {
                place.Children.Add(threads);
            }
            Children.Add(place);
        }
        SizeChanged += (_, e) => Fit(e.NewSize.Width / chips.Count);
    }

    public event EventHandler<Metric>? Switched;

    public event EventHandler? ThreadsSwitched;

    /// <summary>Shows what is switched on.</summary>
    public void Show(Look look)
    {
        threads.IsChecked = look.Threads;
        foreach (MetricChip chip in chips)
        {
            chip.IsChecked = look.Shows(chip.Metric);
        }
    }

    public void Show(Scene scene)
    {
        bool averaged = scene.Row != null && scene.Moment.IsAverage;
        foreach (MetricChip chip in chips)
        {
            Metric metric = chip.Metric;
            if (scene.Subject.KnowsThen(metric))
            {
                chip.Show(Format.Amount(metric, scene.Subject.Then(metric)), Part(scene, metric), averaged);
            }
            else
            {
                chip.Show(Highest.Unknown, "", averaged);
            }
        }
    }

    /// <summary>How much of the PC that is.</summary>
    private static string Part(Scene scene, Metric metric)
    {
        UsageTable table = scene.Moment.Table;
        double percent = scene.Subject.PercentThen(metric);
        string part = Format.Percent(percent);
        return metric switch
        {
            Metric.Cpu => $"of {table.Threads} threads",
            Metric.Gpu => scene.Now?.Machine?.Gpus?.FirstOrDefault() is { } gpu ? $"of {gpu.Name}" : "",
            Metric.Memory => $"{part} of {Format.Amount(metric, table.Memory)}",
            Metric.Disk => double.IsNaN(percent) ? "" : $"{part} busy",
            _ when IsSecret(scene) => "needs permission",
            _ => $"{part} of {Format.Amount(metric, table.NetworkFull)}",
        };
    }

    /// <summary>Windows only tells administrators which of its apps use the network.</summary>
    private static bool IsSecret(Scene scene)
    {
        bool traced = scene.Moment.Table.Traced || (scene.Moment.IsNow && scene.Status is { Traced: true });
        return !traced && scene.Row is { Side: Group.Windows } row && row.Then(Metric.Network) == 0;
    }

    private void Fit(double width)
    {
        const double Narrow = 172;
        const double Tight = 112;
        bool narrow = width < Narrow;
        bool tight = width < Tight;
        foreach (MetricChip chip in chips)
        {
            chip.SetSize(narrow, tight);
        }
        threads.Content = tight ? "▦" : "Threads";
        threads.Padding = tight ? new Thickness(3, 0, 3, 0) : new Thickness(6, 0, 6, 1);
        threads.VerticalAlignment = narrow ? VerticalAlignment.Top : VerticalAlignment.Bottom;
        threads.Margin = narrow ? new Thickness(0, 5, tight ? 9 : 12, 0) : new Thickness(0, 0, 12, 5);
    }
}
