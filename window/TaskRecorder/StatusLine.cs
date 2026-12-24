using System;
using System.Linq;
using TaskRecorder.Model;

namespace TaskRecorder;

/// <summary>The line at the bottom: what is being recorded, and what that costs.</summary>
public static class StatusLine
{
    /// <summary>The end of the key of the group that this program is in. See internal/process.</summary>
    private const string OwnKey = "|a:recorder";

    public static string Text(Status status, Moment moment) =>
        string.Join("   ", new[] { Recording(status), Cost(moment), History(status), Permission(status) }.Where(s => s.Length > 0));

    private static string Recording(Status status) =>
        status.Distros is { Length: > 0 } distros
            ? $"Recording Windows and WSL ({string.Join(", ", distros.OrderBy(d => d, StringComparer.Ordinal))})."
        : status.WslUp ? "Recording Windows, connecting to WSL…"
        : "Recording Windows. WSL is not running.";

    private static string Cost(Moment moment)
    {
        const double Whole = 10_000; // CPU is in 1/100 %
        Group[] own = [.. moment.Apps.All.Where(g => g.Key.EndsWith(OwnKey, StringComparison.Ordinal))];
        double cpu = own.Sum(g => g.At(Metric.Cpu, moment.Step)) / Whole * moment.Table.Threads * 100;
        double memory = own.Sum(g => g.At(Metric.Memory, moment.Step));
        return memory > 0
            ? $"This tool, window included: {Format.Fixed(cpu, 1)}% of one core, {Format.Amount(Metric.Memory, memory)}."
            : "";
    }

    private static string History(Status status)
    {
        const double Megabyte = 1 << 20;
        const int Limit = 500; // see internal/history
        string since = status.Oldest > 0 ? $", since {Format.DayAndClock(status.Oldest)}" : "";
        return $"History: {Format.Fixed(status.Bytes / Megabyte, 1)} of {Limit} MB{since}.";
    }

    private static string Permission(Status status) => status.Traced ? "" : "Network per Windows app is off; see Alerts and settings.";
}
