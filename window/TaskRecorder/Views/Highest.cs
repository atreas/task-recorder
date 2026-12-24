using System;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>Says when the most was used in the visible time, and how much that was.</summary>
public static class Highest
{
    /// <summary>What stands for a number that is not known.</summary>
    public const string Unknown = "–";

    public static string Of(Subject subject, Metric metric, UsageTable table) => Find(metric, i => subject.Peak(metric, i), table);

    public static string DiskBusy(UsageTable table) => Find(Metric.Cpu, table.Busy, table);

    private static string Find(Metric unit, Func<int, double> value, UsageTable table)
    {
        double highest = 0;
        int at = -1;
        for (int i = table.FirstVisible; i < table.Steps; i++)
        {
            double x = value(i);
            if (x > highest)
            {
                (highest, at) = (x, i);
            }
        }
        return at < 0 ? Unknown : $"{Format.Amount(unit, highest)} at {Format.Stamp(table.EndOf(at), table.ToTheSecond)}";
    }
}
