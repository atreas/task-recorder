using System;
using System.Collections.Generic;
using System.Linq;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>
/// What there is to say about the whole PC, or one side of it, by metric. The
/// lines that matter most come first, because there is not always room for all.
/// </summary>
public sealed class SystemFacts(Scene scene)
{
    private readonly UsageTable table = scene.Moment.Pc;
    private readonly int step = scene.Moment.Step;
    private readonly bool known = scene.Moment.IsKnown;

    public IReadOnlyList<Fact> For(Metric metric) =>
        metric switch
        {
            Metric.Cpu => [.. Sides(metric), Top(metric), .. Processor()],
            Metric.Memory => [.. Memory(), Top(metric)],
            Metric.Disk => [.. Disks(), .. Sides(metric), Top(metric), new Fact("Busiest", Highest.DiskBusy(scene.Moment.Table))],
            Metric.Network =>
            [
                .. Adapters(),
                .. Sides(metric),
                Top(metric),
                new Fact("100% means", Format.Amount(metric, table.NetworkFull)),
            ],
            Metric.Gpu => [.. Sides(metric), Top(metric)],
            _ => throw new ArgumentOutOfRangeException(nameof(metric)),
        };

    private Fact[] Sides(Metric metric) => [new Fact("Windows", Amount(Group.Windows, metric)), new Fact("WSL", Amount(Group.Wsl, metric))];

    private string Amount(string side, Metric metric) =>
        known && table.Measured(metric, step) ? Format.Amount(metric, table.Total(side, metric, step)) : Highest.Unknown;

    private Fact Top(Metric metric) => new("Highest", Highest.Of(scene.Subject, metric, scene.Moment.Table));

    private IEnumerable<Fact> Processor()
    {
        if (scene.Now?.Machine is not { } now)
        {
            yield break;
        }
        if (now.Megahertz > 0)
        {
            yield return new Fact("Speed", Format.Fixed(now.Megahertz / 1000.0, 2) + " GHz");
        }
        yield return new Fact("Processes in Windows", Format.Count(now.Processes));
        yield return new Fact("Threads", Format.Count(now.Threads));
        yield return new Fact("Running for", Format.Duration(now.UpSeconds));
        yield return new Fact("Handles", Format.Count(now.Handles));
    }

    private IEnumerable<Fact> Memory()
    {
        bool wsl = known && table.WslMemory > 0 && table.HasWsl(step);
        yield return new Fact("Windows", Amount(Group.Windows, Metric.Memory));
        yield return new Fact(
            "WSL",
            wsl ? Format.PartOf(table.Wsl(Metric.Memory, step), table.WslMemory) : Amount(Group.Wsl, Metric.Memory)
        );
        if (wsl)
        {
            yield return new Fact("WSL cache", Format.Amount(Metric.Memory, table.Cache(step)));
            yield return new Fact("WSL swap", Format.PartOf(table.Swap(step), table.SwapTotal));
        }
        if (scene.Now?.Machine is { } now)
        {
            yield return new Fact("Available", Format.Amount(Metric.Memory, now.Available));
            yield return new Fact("Committed", Format.PartOf(now.Committed, now.CommitLimit));
        }
    }

    private IEnumerable<Fact> Disks()
    {
        if (scene.Now?.Machine is not { } now)
        {
            return table.HasBusy(step) ? [new Fact("Busiest disk", Format.Amount(Metric.Cpu, table.Busy(step)) + " busy")] : [];
        }
        return (now.Disks ?? [])
            .OrderBy(d => d.Name, StringComparer.Ordinal)
            .Select(disk => new Fact(disk.Name + (disk.Ssd ? " SSD" : " disk"), Load(disk)) { Tip = disk.Model });
    }

    private static string Load(Disk disk)
    {
        const int Hardly = 5; // 1/100 %
        return disk.Busy < Hardly && disk.Read + disk.Written == 0
            ? "idle"
            : $"{Format.Amount(Metric.Cpu, disk.Busy)} busy, {Format.ReadAndWritten(disk.Read, disk.Written)}";
    }

    /// <summary>What there is to say about each graphics card.</summary>
    public IEnumerable<Fact> Gpus()
    {
        const int Own = 1024; // MB; with less it shares the memory of the PC
        foreach (Gpu gpu in scene.Now?.Machine?.Gpus ?? [])
        {
            yield return new Fact(gpu.Name, Format.Amount(Metric.Gpu, gpu.Busy) + " busy");
            yield return new Fact(
                "Its memory",
                gpu.Installed >= Own ? Format.PartOf(gpu.Memory, gpu.Installed) : Format.Amount(Metric.Memory, gpu.Memory)
            );
        }
    }

    private IEnumerable<Fact> Adapters() =>
        (scene.Now?.Machine?.Adapters ?? []).SelectMany(a =>
            new[]
            {
                new Fact(a.Name + " received", Format.Amount(Metric.Network, a.Received)),
                new Fact(a.Name + " sent", Format.Amount(Metric.Network, a.Sent)),
            }
        );
}
