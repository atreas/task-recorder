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
    public const string Anna = "win|p:anna";
    public const string Ben = "win|p:ben";

    public static T Read<T>(string json) =>
        (T)new DataContractJsonSerializer(typeof(T)).ReadObject(new MemoryStream(Encoding.UTF8.GetBytes(json)));

    /// <summary>A table in which one app uses the same amount of CPU in every step.</summary>
    /// <param name="from">Its start, in ms.</param>
    /// <param name="step">The length of its steps, in ms.</param>
    /// <param name="cpu">The CPU use in each step, or -1 if nothing was recorded.</param>
    /// <param name="key">The app.</param>
    /// <param name="name">Its name, or null if it was sent before.</param>
    public static UsageTable Table(long from, long step, float[] cpu, string key = Anna, string? name = "Anna")
    {
        string values = List(cpu);
        string memory = List([.. cpu.Select(c => c < 0 ? -1f : 1000f)]);
        string nothing = List([.. cpu.Select(_ => -1f)]);
        string known = name == null ? "" : $"\"name\":\"{name}\",\"side\":\"win\",";
        int newest = System.Array.FindLastIndex(cpu, c => c >= 0);
        return Read<UsageTable>(
            $$"""
            {"from":{{from}},"step":{{step}},"n":{{cpu.Length}},"last":{{from + step * (newest + 1)}},"cpus":8,"ram":16000,"netTop":100000,
             "win":[{{values}},{{memory}},{{nothing}},{{nothing}}],"wsl":[{{nothing}},{{nothing}},{{nothing}},{{nothing}}],
             "peak":[{{values}},{{memory}},{{nothing}},{{nothing}}],"cache":{{nothing}},"swap":{{nothing}},"busy":{{nothing}},
             "groups":[{"k":"{{key}}",{{known}}"v":[{{List([.. cpu.Select(c => c < 0 ? 0 : c)])}},{{memory}},null,null,null,null]}]}
            """
        );
    }

    public static UsageTable Tick(long end, float cpu, string key = Anna, string? name = null) => Table(end - 1000, 1000, [cpu], key, name);

    private static string List(float[] values) =>
        "[" + string.Join(",", values.Select(v => v.ToString(CultureInfo.InvariantCulture))) + "]";
}
