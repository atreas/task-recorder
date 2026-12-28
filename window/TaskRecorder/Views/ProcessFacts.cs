using System;
using System.Collections.Generic;
using System.Linq;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>What there is to say about one process, or about a row without processes.</summary>
public static class ProcessFacts
{
    /// <summary>What it used: at the chosen moment, on average while it ran, and at most.</summary>
    public static IReadOnlyList<Fact> Usage(Moment moment, RowSubject row)
    {
        UsageTable table = moment.Table;
        int[] ran = [.. Enumerable.Range(table.FirstVisible, table.Steps - table.FirstVisible).Where(row.Ran)];
        return
        [
            new Fact("", moment.IsAverage ? "Last 5 s" : "Then", "Average", "Highest"),
            .. Metrics.All.Select(metric => new Fact(
                metric.Name(),
                row.KnowsThen(metric) ? Format.Amount(metric, row.Then(metric)) : Highest.Unknown,
                Average(row, metric, ran.Where(i => row.Reveals(metric) && table.Measured(metric, i))),
                Highest.Of(row, metric, table)
            )),
        ];
    }

    private static string Average(RowSubject row, Metric metric, IEnumerable<int> steps)
    {
        double[] values = [.. steps.Select(i => row.At(metric, i))];
        return values.Length > 0 ? Format.Amount(metric, values.Average()) : Highest.Unknown;
    }

    public static IReadOnlyList<Fact> About(Scene scene, RowSubject row)
    {
        IEnumerable<Fact> facts = row.Process is { } process ? About(process, scene.Now?.Process) : About(row.Group);
        double swapped = row.Then(Metric.Swap);
        return
        [
            .. facts.Where(f => f.Cells[1].Length > 0),
            .. swapped > 0 ? [new Fact("In swap", Format.Amount(Metric.Memory, swapped))] : (Fact[])[],
        ];
    }

    /// <summary>A row that does not stand for processes, such as WSL's cache, says what it is.</summary>
    private static IEnumerable<Fact> About(Group? group) => [new Fact("What it is", group?.Note ?? "")];

    /// <param name="now">What only the running process can tell, which may still be about another one.</param>
    private static IEnumerable<Fact> About(Member process, RunningProcess? now)
    {
        const double PerSecond = 1000;
        double age = (Format.ToUnixMs(DateTime.UtcNow) - process.Start) / PerSecond;
        RunningProcess? running = now?.Key == process.Key ? now : null;
        yield return new Fact(
            "Started",
            Format.Stamp(process.Start, seconds: true) + (process.Live ? $", {Format.Duration(age)} ago" : ". It has ended.")
        );
        yield return new Fact("Started by", string.IsNullOrEmpty(process.Chain) ? running?.Parent ?? "" : process.Chain!);
        if (running is { Children: > 0 })
        {
            string children = running.Children == 1 ? "1 process that is" : Format.Count(running.Children) + " processes that are";
            yield return new Fact("It started", children + " still running");
        }
        yield return new Fact("Folder", process.Folder ?? "");
        yield return new Fact("Program", process.WindowsFile ?? "");
        if (running is { CpuSeconds: > 0 })
        {
            yield return new Fact("CPU time", Format.Duration(running.CpuSeconds) + " since it started");
        }
        if (running is { Moved: > 0 })
        {
            yield return new Fact("Read and written", Format.Amount(Metric.Memory, running.Moved) + " since it started");
        }
        if (running is { Threads: > 0 })
        {
            string handles = running.Handles > 0 ? $", {Format.Count(running.Handles)} handles" : "";
            yield return new Fact("Threads", Format.Count(running.Threads) + handles);
        }
    }
}
