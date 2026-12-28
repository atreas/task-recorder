using System;
using System.Runtime.Serialization;

namespace TaskRecorder.Model;

/// <summary>Something out of the ordinary that the recorder has noticed.</summary>
[DataContract]
public sealed record Incident
{
    [DataMember(Name = "kind")]
    public string Kind { get; set; } = "";

    [DataMember(Name = "start")]
    public long Start { get; set; }

    /// <summary>0 while it goes on.</summary>
    [DataMember(Name = "end")]
    public long End { get; set; }

    /// <summary>When it was at its worst, or 0.</summary>
    [DataMember(Name = "peak")]
    public long Peak { get; set; }

    [DataMember(Name = "value")]
    public double Value { get; set; }

    /// <summary>The key of the group that did most of it.</summary>
    [DataMember(Name = "who")]
    public string? Who { get; set; }

    [DataMember(Name = "name")]
    public string? Name { get; set; }

    [DataMember(Name = "text")]
    public string Text { get; set; } = "";

    /// <summary>
    /// The moment to look at in a table with steps of this length. That is the
    /// peak, unless it is so close to the beginning or the end that only the step
    /// next to it shows what was going on.
    /// </summary>
    public long MomentIn(long step)
    {
        long peak = Peak != 0 ? Peak : Start;
        long from = (peak - 1) / step * step;
        bool LastsAllThrough(long begin) => begin >= Start && begin + step <= End;
        return LastsAllThrough(from) ? peak
            : LastsAllThrough(from + step) ? from + (2 * step)
            : LastsAllThrough(from - step) ? from
            : peak;
    }

    /// <summary>The metric it is about, or null if it is worse than that.</summary>
    public Metric? About =>
        Kind switch
        {
            "cpu" => Metric.Cpu,
            "wslmem" or "swap" or "grow" => Metric.Memory,
            "disk" => Metric.Disk,
            "net" => Metric.Network,
            "gpu" => Metric.Gpu,
            _ => null,
        };

    /// <summary>What to sort the list by to see who did it.</summary>
    public Metric SortBy =>
        Kind switch
        {
            "cpu" or "stall" => Metric.Cpu,
            "disk" or "swap" => Metric.Disk,
            "net" => Metric.Network,
            "gpu" => Metric.Gpu,
            _ => Metric.Memory,
        };

    public string Description
    {
        get
        {
            double round = Math.Round(Value);
            return Kind switch
            {
                "cpu" or "gpu" or "wslmem" => $"{Text} {round}%",
                "disk" or "swap" => $"{Text} {round} MB/s",
                "net" => $"{Text} {round} Mb/s",
                "grow" => $"{Text} {Format.Amount(Metric.Memory, Value * 1024)}",
                "stall" => $"{Text} {round} s",
                _ => Text,
            };
        }
    }
}
