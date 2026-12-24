using System;
using System.Collections.Generic;
using System.Linq;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder;

/// <summary>What there is to say about one process, or about a row without processes.</summary>
public static class ProcessFacts
{
    /// <summary>What it used: at the chosen moment, on average, and at most.</summary>
    /// <param name="moment">The chosen moment.</param>
    /// <param name="then">The numbers of that moment, and their step.</param>
    /// <param name="past">The numbers of the whole visible time.</param>
    /// <param name="highest">Finds the highest value in that time.</param>
    public static IReadOnlyList<Fact> Usage(Moment moment, (Group? Group, int Step) then, Group? past, Highest highest)
    {
        List<Fact> facts = [new Fact("", moment.IsNow ? "Last 5 s" : "Then", "Average", "Highest")];
        bool process = past is Member;
        int[] steps =
            past == null
                ? []
                :
                [
                    .. Enumerable
                        .Range(highest.FirstStep, moment.Table.Steps - highest.FirstStep)
                        .Where(i => moment.Table.Has(i) && (!process || past.At(Metric.Memory, i) > 0)),
                ]; // only while it was running
        foreach (Metric metric in Metrics.All)
        {
            facts.Add(
                new Fact(
                    metric.Name(),
                    then.Group == null || !moment.IsKnown ? "–" : Format.Amount(metric, then.Group.At(metric, then.Step)),
                    steps.Length == 0 ? "–" : Format.Amount(metric, steps.Average(i => past!.At(metric, i))),
                    past == null ? "–" : highest.Of(metric, past)
                )
            );
        }
        return facts;
    }

    /// <param name="member">The process.</param>
    /// <param name="swapped">Its memory in swap, in MB.</param>
    /// <param name="running">What only the running process can tell, if it is known.</param>
    public static IReadOnlyList<Fact> About(Member member, double swapped, RunningProcess? running)
    {
        const double PerSecond = 1000;
        double age = (Format.ToUnixMs(DateTime.UtcNow) - member.Start) / PerSecond;
        var facts = new List<Fact>
        {
            new("Started", Format.Stamp(member.Start, seconds: true) + (member.Live ? $", {Format.Duration(age)} ago" : ". It has ended.")),
            new("Started by", (string.IsNullOrEmpty(member.Chain) ? running?.Parent : member.Chain) ?? ""),
        };
        if (running is { Children: > 0 })
        {
            facts.Add(
                new Fact(
                    "It started",
                    running.Children + (running.Children == 1 ? " process that is" : " processes that are") + " still running"
                )
            );
        }
        facts.Add(new Fact("Folder", member.Folder ?? ""));
        facts.Add(new Fact("Program", ProgramFile(member) ?? ""));
        if (running is { CpuSeconds: > 0 })
        {
            facts.Add(new Fact("CPU time", Format.Duration(running.CpuSeconds) + " since it started"));
        }
        if (running is { Moved: > 0 })
        {
            facts.Add(new Fact("Read and written", Format.Amount(Metric.Memory, running.Moved) + " since it started"));
        }
        if (running is { Threads: > 0 })
        {
            facts.Add(new Fact("Threads", $"{Format.Count(running.Threads)}, {Format.Count(running.Handles)} handles"));
        }
        facts.AddRange(Swapped(swapped));
        return [.. facts.Where(f => f.Cells[1].Length > 0)];
    }

    /// <summary>About a row that does not stand for processes, such as WSL's cache.</summary>
    public static IReadOnlyList<Fact> About(Group? group, double swapped) =>
        string.IsNullOrEmpty(group?.Note) ? [.. Swapped(swapped)] : [new Fact("What it is", group!.Note!), .. Swapped(swapped)];

    /// <summary>The program's file, if it is on the Windows side.</summary>
    public static string? ProgramFile(Group group) => group.OnWindows && !string.IsNullOrEmpty(group.Exe) ? group.Exe : null;

    private static IEnumerable<Fact> Swapped(double megabytes) =>
        megabytes > 0 ? [new Fact("In swap", Format.Amount(Metric.Memory, megabytes))] : [];
}
