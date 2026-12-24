using System;
using TaskRecorder.Model;

namespace TaskRecorder;

/// <summary>Finds the highest values in the visible time, and when they were.</summary>
/// <param name="table">The table to search.</param>
/// <param name="span">How much of its end is visible, in ms.</param>
public sealed class Highest(UsageTable table, long span)
{
    private const long Minute = 60_000;

    /// <summary>With steps this long a single second does not show in the average any more.</summary>
    private const long LongStep = 2000;

    public int FirstStep { get; } = (int)Math.Max(0, table.Steps - span / table.Step);

    /// <summary>The highest value of the whole PC.</summary>
    public string Of(Metric metric) => Search(metric, i =>
        {
            if (!table.Has(i))
            {
                return 0;
            }
            double both = table.Wsl(metric, i) + table.Windows(metric, i) + (metric == Metric.Memory ? table.Cache(i) : 0);
            return table.Step > LongStep && metric != Metric.Memory ? Math.Max(both, table.Peak(metric, i)) : both;
        });

    public string Of(Metric metric, Group group) => Search(metric, i => group.At(metric, i));

    public string DiskBusy() => Search(Metric.Cpu, i => table.HasBusy(i) ? table.Busy(i) : 0);

    private string Search(Metric metric, Func<int, double> value)
    {
        const double All = 10_000; // 100 %; the two sides are not measured at the very same moment
        double highest = 0;
        int at = -1;
        for (int i = FirstStep; i < table.Steps; i++)
        {
            double x = value(i);
            if (x > highest)
            {
                highest = x;
                at = i;
            }
        }
        if (at < 0)
        {
            return "–";
        }
        string amount = Format.Amount(metric, metric == Metric.Cpu ? Math.Min(highest, All) : highest);
        return $"{amount} at {Format.Stamp(table.EndOf(at), table.Step < Minute)}";
    }
}
