using System;
using System.Collections.Generic;
using System.Linq;
using System.Runtime.Serialization;

namespace TaskRecorder.Model;

/// <summary>
/// A span of time in equal steps. New ticks are merged into it, so that a
/// refresh costs one tick and not the whole span.
/// </summary>
[DataContract]
public abstract class Series
{
    private const long Second = 1000;
    private const long Minute = 60 * Second;

    /// <summary>Unix time in ms, like all times here.</summary>
    [DataMember(Name = "from")]
    public long From { get; set; }

    [DataMember(Name = "step")]
    public long Step { get; set; }

    [DataMember(Name = "steps")]
    public int Steps { get; set; }

    /// <summary>The end of the newest tick in it, or 0 if there is none.</summary>
    [DataMember(Name = "last")]
    public long Last { get; set; }

    /// <summary>The ms of data in each step.</summary>
    private double[] covered = [];

    public long To => From + Step * Steps;

    /// <summary>Whether its times should be shown with seconds.</summary>
    public bool ToTheSecond => Step < Minute;

    public long EndOf(int step) => From + Step * (step + 1);

    /// <summary>The step that ends at a time, or the nearest there is.</summary>
    public int StepBefore(long time) => (int)Math.Max(0, Math.Min(Steps - 1, (time - From - 1) / Step));

    protected void MeasureCover(Func<int, bool> has)
    {
        covered = new double[Steps];
        for (int i = 0; i < Steps; i++)
        {
            if (has(i))
            {
                covered[i] = Math.Max(1, Math.Min(Step, Last - (From + Step * i)));
            }
        }
    }

    /// <summary>
    /// Whether a tick goes on where the series ends. It does not if others are
    /// missing in between, or if the clock was set back.
    /// </summary>
    protected bool ContinuesWith(Series tick) => Last == 0 || (tick.Last > Last && Reaches(tick.Last - tick.Step));

    /// <summary>Whether it goes on until a time, but for a hole that is too small to be seen.</summary>
    protected bool Reaches(long time)
    {
        const long Late = 500; // a tick is about a second long
        return time <= Last + Math.Max(Late, Step);
    }

    /// <summary>Whether the next tick can go on where the series ends.</summary>
    public bool IsFresh(long now) => Reaches(now - Second);

    /// <summary>
    /// Moves the span on so that it holds a tick, and returns the share that the
    /// tick gets in every step it touches.
    /// </summary>
    protected IReadOnlyList<(int Step, float Share)> MakeRoom(long end, long length, Action<int> slide)
    {
        end = Align(end);
        long beyond = (end - From + Step - 1) / Step - Steps;
        if (beyond > 0)
        {
            From += beyond * Step;
            int gone = (int)Math.Min(beyond, Steps);
            Slide(covered, gone, 0);
            slide(gone);
        }
        return ShareOut(Begin(end, length), end);
    }

    /// <summary>
    /// With one step per second every tick gets a step of its own. For that the
    /// steps are shifted to where the ticks are; otherwise each value would be
    /// smeared over two of them.
    /// </summary>
    private long Align(long end)
    {
        const long Tolerance = 200;
        if (Step != Second)
        {
            return end;
        }
        long nearest = From + (long)Math.Round((end - From) / (double)Second) * Second;
        if (Math.Abs(end - nearest) <= Tolerance)
        {
            return nearest;
        }
        From += end - nearest;
        return end;
    }

    private long Begin(long end, long length)
    {
        if (Step != Second)
        {
            return end - length;
        }
        long begin = end - Math.Max(1, (long)Math.Round(length / (double)Second)) * Second;
        for (long i = Math.Max(0, (begin - From) / Second); i < Steps; i++)
        {
            covered[i] = 0;
        }
        return begin;
    }

    private List<(int, float)> ShareOut(long begin, long end)
    {
        var shares = new List<(int, float)>();
        for (int i = (int)Math.Max(0, (begin - From) / Step); i < Steps && From + i * Step < end; i++)
        {
            double overlap = Math.Min(end, From + (i + 1) * Step) - Math.Max(begin, From + i * Step);
            if (overlap > 0)
            {
                covered[i] += overlap;
                shares.Add((i, (float)(overlap / covered[i])));
            }
        }
        return shares;
    }

    protected static void Slide<T>(T[]? values, int by, T blank)
    {
        if (values == null)
        {
            return;
        }
        Array.Copy(values, by, values, 0, values.Length - by);
        for (int i = values.Length - by; i < values.Length; i++)
        {
            values[i] = blank;
        }
    }

    /// <summary>Mixes a value into the average of a step. Less than 0 means there is none.</summary>
    protected static void Mix(float[] values, int step, float value, float share)
    {
        if (value >= 0)
        {
            values[step] = values[step] < 0 ? value : values[step] + (value - values[step]) * share;
        }
    }
}

/// <summary>A series with a row per group.</summary>
[DataContract]
public abstract class GroupSeries<T> : Series
    where T : Group, new()
{
    private List<T> all = [];
    private Dictionary<string, T> byKey = [];

    public IReadOnlyList<T> All => all;

    public T? Find(string? key) => key != null && byKey.TryGetValue(key, out T group) ? group : null;

    protected void Hold(IEnumerable<T> groups)
    {
        all = [.. groups];
        byKey = all.ToDictionary(g => g.Key);
    }

    /// <summary>
    /// Learns the names of the groups in a tick, and tells the tick the ones that
    /// it came without. False if neither knows one.
    /// </summary>
    protected bool Introduce(GroupSeries<T> tick)
    {
        foreach (T other in tick.all)
        {
            if (byKey.TryGetValue(other.Key, out T group))
            {
                if (other.Name != null)
                {
                    group.Learn(other);
                }
                else
                {
                    other.Learn(group);
                }
                continue;
            }
            if (other.Name == null)
            {
                return false;
            }
            group = Group.WithoutNumbers(other);
            byKey[group.Key] = group;
            all.Add(group);
        }
        return true;
    }

    protected void SlideGroups(int by)
    {
        foreach (T group in all)
        {
            foreach (float[]? values in group.Values)
            {
                Slide(values, by, 0f);
            }
        }
    }

    /// <summary>Mixes the only step of a tick into one of ours. Who is not in the tick used nothing.</summary>
    protected void MixGroups(GroupSeries<T> tick, int step, float share)
    {
        foreach (T group in all)
        {
            T? now = tick.Find(group.Key);
            for (int m = 0; m < group.Values.Length; m++)
            {
                float value = (float)(now?.At((Metric)m, 0) ?? 0);
                if (group.Values[m] == null && value == 0)
                {
                    continue;
                }
                float[] values = group.Values[m] ??= new float[Steps];
                values[step] += (value - values[step]) * share;
            }
        }
    }

    /// <summary>The average of several ticks, each counted by its length.</summary>
    protected static List<T> Average(IReadOnlyList<GroupSeries<T>> ticks)
    {
        var averages = new Dictionary<string, T>();
        double total = ticks.Sum(t => (double)t.Step);
        foreach (GroupSeries<T> tick in ticks.Reverse()) // the newest names win
        {
            foreach (T group in tick.all)
            {
                if (!averages.TryGetValue(group.Key, out T average))
                {
                    average = Group.WithoutNumbers(group);
                    averages[group.Key] = average;
                }
                for (int m = 0; m < group.Values.Length; m++)
                {
                    if (group.Values[m] is { } values)
                    {
                        (average.Values[m] ??= new float[1])[0] += (float)(values[0] * tick.Step / total);
                    }
                }
            }
        }
        return [.. averages.Values];
    }
}
