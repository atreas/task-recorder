using System;
using System.Collections.Generic;
using System.Linq;
using System.Runtime.Serialization;

namespace TaskRecorder.Model;

/// <summary>
/// What the whole PC used, and every app on it. The machine-wide numbers have
/// -1 where nothing was recorded.
/// </summary>
[DataContract]
public sealed class UsageTable : GroupSeries<Group>
{
    /// <summary>The time that it was read for. It can hold a little more.</summary>
    public TimeRange Range { get; set; } = TimeRange.LastMinute;

    /// <summary>What its rows are.</summary>
    public GroupMode Mode { get; set; }

    [DataMember(Name = "threads")]
    public int Threads { get; set; }

    [DataMember(Name = "memory")]
    public int Memory { get; set; }

    [DataMember(Name = "wslMemory")]
    public int WslMemory { get; set; }

    [DataMember(Name = "swapTotal")]
    public int SwapTotal { get; set; }

    /// <summary>The network speed that counts as 100 %, in kbit/s.</summary>
    [DataMember(Name = "netFull")]
    public int NetworkFull { get; set; }

    /// <summary>Whether network traffic is known for any Windows app.</summary>
    [DataMember(Name = "traced")]
    public bool Traced { get; set; }

    [DataMember(Name = "wsl")]
    private float[][] wsl = [];

    [DataMember(Name = "win")]
    private float[][] windows = [];

    [DataMember(Name = "peak")]
    private float[][] peak = [];

    [DataMember(Name = "cache")]
    private float[] cache = [];

    [DataMember(Name = "swap")]
    private float[] swap = [];

    [DataMember(Name = "busy")]
    private float[] busy = [];

    [DataMember(Name = "groups")]
    private Group[]? groups;

    [OnDeserialized]
    private void Prepare(StreamingContext context)
    {
        Hold(groups ?? []);
        groups = null;
        MeasureCover(Has);
    }

    /// <summary>The first step that the graph shows.</summary>
    public int FirstVisible => Math.Max(0, Steps - Range.Steps);

    public bool Has(int step) => step >= 0 && step < Steps && windows[(int)Metric.Memory][step] >= 0;

    /// <summary>Whether an agent in WSL reported in a step.</summary>
    public bool HasWsl(int step) => swap[step] >= 0;

    public bool HasBusy(int step) => step >= 0 && step < Steps && busy[step] >= 0;

    /// <summary>Whether a metric was measured in a step of which something is known. The GPU is missing on
    /// some PCs, and in history from before version 1.2.</summary>
    public bool Measured(Metric metric, int step) => metric != Metric.Gpu || windows[(int)metric][step] >= 0;

    public double Wsl(Metric metric, int step) => Math.Max(0, wsl[(int)metric][step]);

    public double Windows(Metric metric, int step) => Math.Max(0, windows[(int)metric][step]);

    /// <summary>What one side used, or both together.</summary>
    /// <param name="side">One of the sides in <see cref="Group"/>, or null for the whole PC. That
    /// includes WSL's cache, which is used memory in Task Manager too.</param>
    public double Total(string? side, Metric metric, int step) =>
        side switch
        {
            Group.Windows => Windows(metric, step),
            Group.Wsl => Wsl(metric, step),
            _ => Windows(metric, step) + Wsl(metric, step) + (metric == Metric.Memory ? Cache(step) : 0),
        };

    /// <summary>The highest second of the whole PC within a step.</summary>
    public double Peak(Metric metric, int step) => Math.Max(0, peak[(int)metric][step]);

    /// <summary>Memory that WSL holds without using it.</summary>
    public double Cache(int step) => Math.Max(0, cache[step]);

    public double Swap(int step) => Math.Max(0, swap[step]);

    /// <summary>The share of time that the busiest disk worked, in 1/100 %.</summary>
    public double Busy(int step) => Math.Max(0, busy[step]);

    /// <summary>The newest step that is complete.</summary>
    public int Newest()
    {
        for (int i = Steps - 1; i >= 0; i--)
        {
            if (Has(i))
            {
                // WSL reports a moment after Windows. Until it does, take the step before.
                return i > 0 && !HasWsl(i) && HasWsl(i - 1) ? i - 1 : i;
            }
        }
        return Steps - 1;
    }

    /// <summary>What <paramref name="amount"/> is of all that this PC can do, in percent.</summary>
    /// <param name="wholePc">Whether it is everything. Anything else gets the part of the disk's busy
    /// time that it moved the data for.</param>
    public double Share(Metric metric, int step, double amount, bool wholePc)
    {
        switch (metric)
        {
            case Metric.Cpu:
            case Metric.Gpu:
                return amount / 100;
            case Metric.Memory:
                return Memory > 0 ? 100 * amount / Memory : 0;
            case Metric.Network:
                return NetworkFull > 0 ? 100 * amount / NetworkFull : 0;
            default:
                double moved = Total(null, Metric.Disk, step);
                double part =
                    wholePc ? 1
                    : moved <= 0 ? 0
                    : Math.Min(1, amount / moved);
                return Busy(step) / 100 * part;
        }
    }

    /// <summary>Takes in a tick. False if the span has to be read again.</summary>
    public bool Merge(UsageTable tick)
    {
        bool known = tick.Last == Last;
        if ((!known && !ContinuesWith(tick)) || !Introduce(tick))
        {
            return false;
        }
        if (known)
        {
            return true;
        }
        foreach ((int step, float share) in MakeRoom(tick.Last, tick.Step, SlideAll))
        {
            for (int m = 0; m < Metrics.Shown; m++)
            {
                Mix(wsl[m], step, tick.wsl[m][0], share);
                Mix(windows[m], step, tick.windows[m][0], share);
                peak[m][step] = Math.Max(peak[m][step], tick.peak[m][0]);
            }
            Mix(cache, step, tick.cache[0], share);
            Mix(swap, step, tick.swap[0], share);
            Mix(busy, step, tick.busy[0], share);
            MixGroups(tick, step, share);
        }
        Last = tick.Last;
        (Memory, Threads, NetworkFull) = (tick.Memory, tick.Threads, tick.NetworkFull);
        Traced |= tick.Traced; // there is not traffic in every second
        if (tick.WslMemory > 0)
        {
            (WslMemory, SwapTotal) = (tick.WslMemory, tick.SwapTotal);
        }
        return true;
    }

    private void SlideAll(int by)
    {
        const float Nothing = -1;
        foreach (float[] values in wsl.Concat(windows).Concat(peak).Concat([cache, swap, busy]))
        {
            Slide(values, by, Nothing);
        }
        SlideGroups(by);
    }

    public static UsageTable Average(IReadOnlyList<UsageTable> ticks)
    {
        UsageTable newest = ticks[ticks.Count - 1];
        float[] Mean(Func<UsageTable, float> value)
        {
            double sum = 0;
            double length = 0;
            foreach (UsageTable tick in ticks)
            {
                float x = value(tick);
                if (x >= 0)
                {
                    sum += x * tick.Step;
                    length += tick.Step;
                }
            }
            return [length > 0 ? (float)(sum / length) : -1];
        }
        float[][] Means(Func<UsageTable, float[][]> values) => [.. Metrics.All.Select(m => Mean(t => values(t)[(int)m][0]))];

        var average = new UsageTable
        {
            Range = newest.Range,
            Mode = newest.Mode,
            From = newest.From,
            Step = newest.Step,
            Steps = 1,
            Last = newest.Last,
            Threads = newest.Threads,
            Memory = newest.Memory,
            WslMemory = newest.WslMemory,
            SwapTotal = newest.SwapTotal,
            Traced = ticks.Any(t => t.Traced),
            NetworkFull = newest.NetworkFull,
            wsl = Means(t => t.wsl),
            windows = Means(t => t.windows),
            peak = Means(t => t.peak),
            cache = Mean(t => t.cache[0]),
            swap = Mean(t => t.swap[0]),
            busy = Mean(t => t.busy[0]),
        };
        average.Hold(GroupSeries<Group>.Average(ticks));
        return average;
    }
}
