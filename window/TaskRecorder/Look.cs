using System;
using System.IO;
using System.Runtime.Serialization;
using System.Runtime.Serialization.Json;
using System.Windows;
using TaskRecorder.Model;

namespace TaskRecorder;

/// <summary>How the window looks. It is the same the next time.</summary>
[DataContract]
public sealed class Look
{
    private string path = "";

    /// <summary>Whether the scale of the graph fits the lines. Otherwise it always goes to 100 %.</summary>
    [DataMember(Name = "zoom")]
    public bool Zoom { get; set; }

    [DataMember(Name = "threads")]
    public bool Threads { get; set; }

    /// <summary>One bit for each metric whose line is hidden.</summary>
    [DataMember(Name = "hidden")]
    public int Hidden { get; private set; }

    /// <summary>The position in <see cref="TimeRange.All"/>.</summary>
    [DataMember(Name = "range")]
    public int Range { get; set; }

    [DataMember(Name = "width")]
    public double Width { get; set; }

    [DataMember(Name = "height")]
    public double Height { get; set; }

    [DataMember(Name = "maximized")]
    public bool Maximized { get; set; }

    /// <summary>The part of the window that the list gets, from 0 to 1, or null for the usual one.</summary>
    [DataMember(Name = "listShare")]
    public double? ListShare { get; set; }

    /// <summary>The part that the graph gets from what is next to the list.</summary>
    [DataMember(Name = "graphShare")]
    public double? GraphShare { get; set; }

    /// <summary>Whether there is only the graph, in a small window.</summary>
    [DataMember(Name = "compact")]
    public bool Compact { get; set; }

    /// <summary>Whether that small window stays in front of all others.</summary>
    [DataMember(Name = "onTop")]
    public bool OnTop { get; set; }

    /// <summary>Where the small window was, or null.</summary>
    [DataMember(Name = "compactPlace")]
    public Rect? CompactPlace { get; set; }

    [DataMember(Name = "appearance")]
    public Appearance Appearance { get; set; } = new();

    public static Look Load(string folder)
    {
        string path = Path.Combine(folder, "window.json");
        Look? look = null;
        try
        {
            using FileStream file = File.OpenRead(path);
            look = (Look?)new DataContractJsonSerializer(typeof(Look)).ReadObject(file);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException or SerializationException)
        {
            // The first start, or a broken file: begin afresh.
        }
        look ??= new Look();
        look.path = path;
        look.Appearance = (look.Appearance ?? new Appearance()).Checked(); // not in files of older versions
        look.Range = Math.Max(0, Math.Min(TimeRange.All.Count - 1, look.Range));
        return look;
    }

    public void Save()
    {
        try
        {
            using FileStream file = File.Create(path);
            new DataContractJsonSerializer(typeof(Look)).WriteObject(file, this);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            // Then the window starts with its usual look the next time.
        }
    }

    public bool Shows(Metric metric) => (Hidden & (1 << (int)metric)) == 0;

    /// <summary>Hides or shows a line of the graph. Hiding the last one brings all of them back.</summary>
    public void Toggle(Metric metric)
    {
        const int All = (1 << Metrics.Shown) - 1;
        Hidden ^= 1 << (int)metric;
        if ((Hidden & All) == All)
        {
            Hidden = 0;
        }
    }
}
