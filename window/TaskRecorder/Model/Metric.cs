using System;
using System.Collections.Generic;

namespace TaskRecorder.Model;

/// <summary>What is measured. The numbers are positions in <see cref="Group.Values"/>.</summary>
public enum Metric
{
    Cpu,
    Memory,
    Disk,
    Network,
    Gpu,

    /// <summary>The number of processes.</summary>
    Count,
    Swap,
}

public static class Metrics
{
    /// <summary>The number of metrics that have a line in the graph and a column in the list.</summary>
    public const int Shown = 5;

    public static readonly IReadOnlyList<Metric> All = [Metric.Cpu, Metric.Memory, Metric.Disk, Metric.Network, Metric.Gpu];

    public static string Name(this Metric metric) =>
        metric switch
        {
            Metric.Cpu => "CPU",
            Metric.Memory => "Memory",
            Metric.Disk => "Disk",
            Metric.Network => "Network",
            Metric.Gpu => "GPU",
            _ => throw new ArgumentOutOfRangeException(nameof(metric)),
        };
}
