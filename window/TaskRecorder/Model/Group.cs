using System;
using System.Runtime.Serialization;

namespace TaskRecorder.Model;

/// <summary>
/// One row: an app, a program or a process, with a number per metric and step.
/// CPU is in 1/100 % of the whole PC, memory and swap in MB, disk in KB/s and
/// network in kbit/s.
/// </summary>
[DataContract]
public class Group
{
    /// <summary>
    /// The recorder makes up a few rows for what no process explains. Their keys
    /// start with this.
    /// </summary>
    private const string Made = "x|";

    public const string CacheKey = Made + "wslcache";
    public const string GpuOfWslKey = Made + "wslgpu";
    public const string RestOfWindowsKey = Made + "winrest";

    public const string Windows = "win";
    public const string Wsl = "wsl";

    [DataMember(Name = "key")]
    public string Key { get; set; } = "";

    /// <summary>Null in a tick if the recorder has sent the name before.</summary>
    [DataMember(Name = "name")]
    public string? Name { get; set; }

    [DataMember(Name = "about")]
    public string? About { get; set; }

    [DataMember(Name = "side")]
    public string? Side { get; set; }

    [DataMember(Name = "note")]
    public string? Note { get; set; }

    [DataMember(Name = "exe")]
    public string? Exe { get; set; }

    [DataMember(Name = "program")]
    public string? Program { get; set; }

    /// <summary>Whether it can be known what it uses of a metric. What WSL does with the GPU is only known
    /// as a sum, which is a row of its own.</summary>
    public bool Reveals(Metric metric) => metric != Metric.Gpu || Side != Wsl || Key == GpuOfWslKey;

    /// <summary>By metric and step. Null for a metric stands for zeros.</summary>
    [DataMember(Name = "values")]
    public float[]?[] Values { get; set; } = [];

    public bool HasProcesses => StandsForProcesses(Key);

    public bool OnWindows => Side == Windows;

    /// <summary>The program's file, if it is on the Windows side.</summary>
    public string? WindowsFile => OnWindows && !string.IsNullOrEmpty(Exe) ? Exe : null;

    public static bool StandsForProcesses(string key) => !key.StartsWith(Made, StringComparison.Ordinal);

    /// <summary>Makes a row for the same thing in which every number is 0.</summary>
    public static T WithoutNumbers<T>(T row)
        where T : Group, new()
    {
        var blank = new T { Key = row.Key, Values = new float[row.Values.Length][] };
        blank.Learn(row);
        return blank;
    }

    public double At(Metric metric, int step)
    {
        float[]? values = Values[(int)metric];
        return values == null || step < 0 || step >= values.Length ? 0 : values[step];
    }

    /// <summary>Whether it used anything in a step.</summary>
    public bool Active(int step)
    {
        foreach (Metric metric in Metrics.All)
        {
            if (At(metric, step) > 0)
            {
                return true;
            }
        }
        return false;
    }

    /// <summary>Copies everything that does not change from tick to tick.</summary>
    public virtual void Learn(Group other)
    {
        Name = other.Name;
        About = other.About;
        Side = other.Side;
        Note = other.Note;
        Exe = other.Exe;
        Program = other.Program;
    }
}

/// <summary>A process inside a <see cref="Group"/>.</summary>
[DataContract]
public sealed class Member : Group
{
    [DataMember(Name = "pid")]
    public int Pid { get; set; }

    [DataMember(Name = "start")]
    public long Start { get; set; }

    /// <summary>Whether it still runs.</summary>
    [DataMember(Name = "live")]
    public bool Live { get; set; }

    [DataMember(Name = "command")]
    public string? Command { get; set; }

    [DataMember(Name = "folder")]
    public string? Folder { get; set; }

    /// <summary>The programs that led to it.</summary>
    [DataMember(Name = "chain")]
    public string? Chain { get; set; }

    public override void Learn(Group other)
    {
        base.Learn(other);
        if (other is Member member)
        {
            Pid = member.Pid;
            Start = member.Start;
            Command = member.Command;
            Folder = member.Folder;
            Chain = member.Chain;
        }
    }
}
