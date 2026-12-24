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
    [DataMember(Name = "cpus")]
    public int Threads { get; set; }

    [DataMember(Name = "ram")]
    public int Memory { get; set; }

    [DataMember(Name = "wslRam")]
    public int WslMemory { get; set; }

    [DataMember(Name = "swapTotal")]
    public int SwapTotal { get; set; }

    /// <summary>The network speed that counts as 100 %, in kbit/s.</summary>
    [DataMember(Name = "netTop")]
    public int NetworkFull { get; set; }

    /// <summary>Whether network traffic is known for each Windows app.</summary>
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

    public bool Has(int step) => step >= 0 && step < Steps && windows[(int)Metric.Memory][step] >= 0;

    /// <summary>Whether an agent in WSL reported in a step.</summary>
    public bool HasWsl(int step) => swap[step] >= 0;

    public bool HasBusy(int step) => step >= 0 && step < Steps && busy[step] >= 0;

    public double Wsl(Metric metric, int step) => Math.Max(0, wsl[(int)metric][step]);

    public double Windows(Metric metric, int step) => Math.Max(0, windows[(int)metric][step]);

    /// <summary>The highest second within a step.</summary>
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
                return amount / 100;
            case Metric.Memory:
                return Memory > 0 ? 100 * amount / Memory : 0;
            case Metric.Network:
                return NetworkFull > 0 ? 100 * amount / NetworkFull : 0;
            default:
                double moved = Wsl(Metric.Disk, step) + Windows(Metric.Disk, step);
                double part =
                    wholePc ? 1
                    : moved <= 0 ? 0
                    : Math.Min(1, amount / moved);
                return Busy(step) / 100 * part;
        }
    }

    /// <summary>Has to be called once after reading it.</summary>
    public UsageTable Prepare()
    {
        Hold(groups ?? []);
        groups = null;
        MeasureCover(Has);
        return this;
    }

    /// <summary>Takes in a tick. False if the span has to be read again.</summary>
    public bool Merge(UsageTable tick)
    {
        tick.Hold(tick.groups ?? []);
        tick.groups = null;
        if (tick.Last <= Last)
        {
            return true;
        }
        if (!Introduce(tick))
        {
            return false;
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
        (Memory, Threads, NetworkFull, Traced) = (tick.Memory, tick.Threads, tick.NetworkFull, tick.Traced);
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
            From = newest.From,
            Step = newest.Step,
            Steps = 1,
            Last = newest.Last,
            Threads = newest.Threads,
            Memory = newest.Memory,
            WslMemory = newest.WslMemory,
            SwapTotal = newest.SwapTotal,
            Traced = newest.Traced,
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
