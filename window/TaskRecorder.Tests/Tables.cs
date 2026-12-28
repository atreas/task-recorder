using System;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Runtime.Serialization.Json;
using System.Text;
using TaskRecorder.Model;

namespace TaskRecorder.Tests;

/// <summary>Makes tables the way the recorder sends them.</summary>
internal static class Tables
{
    public const string Anna = "@win|p:anna";
    public const string Ben = "@win|p:ben";
    public const string Cache = Group.CacheKey;

    private const string Metrics = "null,null,null,null,null"; // of a row that has no more than CPU and memory

    public static T Read<T>(string json) =>
        (T)new DataContractJsonSerializer(typeof(T)).ReadObject(new MemoryStream(Encoding.UTF8.GetBytes(json)));

    /// <summary>A table in which one app uses all the CPU, and 1000 MB of memory.</summary>
    /// <param name="from">Its start, in ms.</param>
    /// <param name="step">The length of its steps, in ms.</param>
    /// <param name="cpu">The CPU use in each step, or -1 if nothing was recorded.</param>
    /// <param name="key">The app.</param>
    /// <param name="name">Its name, or null if it was sent before.</param>
    public static UsageTable Table(long from, long step, float[] cpu, string key = Anna, string? name = "Anna") =>
        WithRows(from, step, cpu, Row(key, name, cpu));

    /// <summary>A table with these rows.</summary>
    public static UsageTable WithRows(long from, long step, float[] cpu, params string[] rows)
    {
        string values = List(cpu);
        string memory = Memory(cpu);
        string nothing = List([.. cpu.Select(_ => -1f)]);
        return Read<UsageTable>(
            $$"""
            {{{Span(from, step, cpu)}},"threads":8,"memory":16000,"netFull":100000,
             "win":[{{values}},{{memory}},{{nothing}},{{nothing}},{{nothing}}],"wsl":[{{nothing}},{{nothing}},{{nothing}},{{nothing}},{{nothing}}],
             "peak":[{{values}},{{memory}},{{nothing}},{{nothing}},{{nothing}}],"cache":{{nothing}},"swap":{{nothing}},"busy":{{nothing}},
             "groups":[{{string.Join(",", rows)}}]}
            """
        );
    }

    /// <summary>A row for <see cref="WithRows"/>.</summary>
    public static string Row(string key, string? name, float[] cpu, float memory = 1000, string side = Group.Windows) =>
        $$"""{"key":"{{key}}",{{Known(name, side)}}"values":[{{List([.. cpu.Select(c => Math.Max(0, c))])}},{{Memory(cpu, memory)}},{{Metrics}}]}""";

    public static UsageTable Tick(long end, float cpu, string key = Anna, string? name = null) => Table(end - 1000, 1000, [cpu], key, name);

    /// <summary>The processes of an app. Each has the next process ID, starting with 1.</summary>
    public static MemberTable Members(long from, long step, float[] cpu, params string[] names) =>
        Read<MemberTable>(
            $$"""
            {{{Span(from, step, cpu)}},"total":{{names.Length}},"processes":[{{string.Join(
                ",",
                names.Select((name, i) => Process(name, i + 1, cpu))
            )}}]}
            """
        );

    /// <summary>The key of a process in <see cref="Members"/>.</summary>
    public static string KeyOf(int pid) => $"@win|{pid}|1";

    private static string Process(string name, int pid, float[] cpu) => $$"""
        {"key":"{{KeyOf(pid)}}",{{Known(name, Group.Windows)}}"pid":{{pid}},"start":1,"command":"{{name}} --run","live":true,
         "values":[{{List([.. cpu.Select(c => Math.Max(0, c))])}},{{Memory(cpu)}},{{Metrics}}]}
        """;

    private static string Known(string? name, string side) => name == null ? "" : $"\"name\":\"{name}\",\"side\":\"{side}\",";

    private static string Span(long from, long step, float[] cpu)
    {
        int newest = Array.FindLastIndex(cpu, c => c >= 0);
        return $"\"from\":{from},\"step\":{step},\"steps\":{cpu.Length},\"last\":{(newest < 0 ? 0 : from + step * (newest + 1))}";
    }

    private static string Memory(float[] cpu, float memory = 1000) => List([.. cpu.Select(c => c < 0 ? -1f : memory)]);

    private static string List(float[] values) =>
        "[" + string.Join(",", values.Select(v => v.ToString(CultureInfo.InvariantCulture))) + "]";
}
