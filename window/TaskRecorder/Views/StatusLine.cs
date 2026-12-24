using System;
using System.Collections.Generic;
using System.Linq;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>The line at the bottom: what is being recorded, and what that costs.</summary>
public static class StatusLine
{
    public static string Text(Status status, Cost? cost) => string.Join("   ", Sentences(status, cost));

    private static IEnumerable<string> Sentences(Status status, Cost? cost)
    {
        yield return Recording(status);
        if (cost is { Memory: > 0 })
        {
            yield return $"This tool, window included: {Format.Fixed(cost.Cpu, 1)}% of one core, {Format.Amount(Metric.Memory, cost.Memory)}.";
        }
        yield return History(status);
        if (!status.Traced)
        {
            yield return "Network per Windows app is off; see Alerts and settings.";
        }
    }

    private static string Recording(Status status) =>
        status.Distros is { Length: > 0 } distros
            ? $"Recording Windows and WSL ({string.Join(", ", distros.OrderBy(d => d, StringComparer.Ordinal))})."
        : status.WslUp ? "Recording Windows, connecting to WSL…"
        : "Recording Windows. WSL is not running.";

    private static string History(Status status)
    {
        const double Megabyte = 1 << 20;
        const int Limit = 500; // see internal/history
        string since = status.Oldest > 0 ? $", since {Format.DayAndClock(status.Oldest)}" : "";
        return $"History: {Format.Fixed(status.Bytes / Megabyte, 1)} of {Limit} MB{since}.";
    }
}
