using System;
using System.Collections.Generic;
using System.Linq;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder;

/// <summary>
/// What there is to say about the whole PC below the graph, by metric. The
/// lines that matter most come first, because there is not always room for all.
/// </summary>
/// <param name="table">The table that has the chosen moment.</param>
/// <param name="step">The moment in it.</param>
/// <param name="highest">Finds the highest value in the visible time.</param>
/// <param name="now">What is only known about the present, or null while looking back.</param>
public sealed class SystemFacts(UsageTable table, int step, Highest highest, Machine? now)
{
    private readonly bool has = table.Has(step);
    private readonly bool wsl = table.Has(step) && table.WslMemory > 0 && table.HasWsl(step);

    public IReadOnlyList<Fact> For(Metric metric) =>
        metric switch
        {
            Metric.Cpu => [.. Sides(metric), Top(metric), .. Processor()],
            Metric.Memory => [.. Memory(), Top(metric)],
            Metric.Disk => [.. Disks(), .. Sides(metric), Top(metric), new Fact("Busiest", highest.DiskBusy())],
            Metric.Network =>
            [
                .. Adapters(),
                .. Sides(metric),
                Top(metric),
                new Fact("100% means", Format.Amount(metric, table.NetworkFull)),
            ],
            _ => throw new ArgumentOutOfRangeException(nameof(metric)),
        };

    private Fact[] Sides(Metric metric) => [new Fact("Windows", Amount(metric, table.Windows)), new Fact("WSL", Amount(metric, table.Wsl))];

    private string Amount(Metric metric, Func<Metric, int, double> of) => has ? Format.Amount(metric, of(metric, step)) : "–";

    private Fact Top(Metric metric) => new("Highest", highest.Of(metric));

    private IEnumerable<Fact> Processor()
    {
        if (now == null)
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
        yield return new Fact("Windows", Amount(Metric.Memory, table.Windows));
        yield return new Fact(
            "WSL",
            wsl ? Format.PartOf(table.Wsl(Metric.Memory, step), table.WslMemory) : Amount(Metric.Memory, table.Wsl)
        );
        if (wsl)
        {
            yield return new Fact("WSL cache", Format.Amount(Metric.Memory, table.Cache(step)));
            yield return new Fact("WSL swap", Format.PartOf(table.Swap(step), table.SwapTotal));
        }
        if (now != null)
        {
            yield return new Fact("Available", Format.Amount(Metric.Memory, now.Available));
            yield return new Fact("Committed", Format.PartOf(now.Committed, now.CommitLimit));
        }
    }

    private IEnumerable<Fact> Disks()
    {
        if (now == null)
        {
            return table.HasBusy(step) ? [new Fact("Busiest disk", Format.Amount(Metric.Cpu, table.Busy(step)) + " busy")] : [];
        }
        return (now.Disks ?? [])
            .OrderBy(d => d.Name, StringComparer.Ordinal)
            .Select(disk =>
            {
                const int Hardly = 5; // 1/100 %
                string load =
                    disk.Busy < Hardly && disk.Read + disk.Written == 0
                        ? "idle"
                        : $"{Format.Amount(Metric.Cpu, disk.Busy)} busy, {Format.Amount(Metric.Disk, disk.Read)} read, {Format.Amount(Metric.Disk, disk.Written)} written";
                return new Fact(disk.Name + (disk.Ssd ? " SSD" : " disk"), load) { Tip = disk.Model };
            });
    }

    private IEnumerable<Fact> Adapters() =>
        (now?.Adapters ?? []).SelectMany(a =>
            new[]
            {
                new Fact(a.Name + " received", Format.Amount(Metric.Network, a.Received)),
                new Fact(a.Name + " sent", Format.Amount(Metric.Network, a.Sent)),
            }
        );
}
