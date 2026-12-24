using System;
using System.Runtime.Serialization;

namespace TaskRecorder.Model;

/// <summary>Something out of the ordinary that the recorder has noticed.</summary>
[DataContract]
public sealed class Incident
{
    [DataMember(Name = "kind")]
    public string Kind { get; set; } = "";

    [DataMember(Name = "start")]
    public long Start { get; set; }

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

    /// <summary>The metric it is about, or null if it is worse than that.</summary>
    public Metric? Color =>
        Kind switch
        {
            "cpu" => Metric.Cpu,
            "wslmem" or "swap" or "grow" => Metric.Memory,
            "disk" => Metric.Disk,
            "net" => Metric.Network,
            _ => null,
        };

    /// <summary>What to sort the list by to see who did it.</summary>
    public Metric SortBy =>
        Kind switch
        {
            "cpu" or "stall" => Metric.Cpu,
            "disk" or "swap" => Metric.Disk,
            "net" => Metric.Network,
            _ => Metric.Memory,
        };

    public string Description
    {
        get
        {
            double round = Math.Round(Value);
            return Kind switch
            {
                "cpu" or "wslmem" => $"{Text} {round}%",
                "disk" or "swap" => $"{Text} {round} MB/s",
                "net" => $"{Text} {round} Mb/s",
                "grow" => $"{Text} {Format.Amount(Metric.Memory, Value * 1024)}",
                "stall" => $"{Text} {round} s",
                _ => Text,
            };
        }
    }
}
