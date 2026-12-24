using System;
using System.IO;
using System.Runtime.Serialization;
using System.Runtime.Serialization.Json;

namespace TaskRecorder;

/// <summary>How the window was left, for the next time.</summary>
[DataContract]
public sealed class Look
{
    private string path = "";

    /// <summary>Whether the scale of the graph fits the lines, or always goes to 100 %.</summary>
    [DataMember(Name = "zoom")]
    public bool Zoom { get; set; }

    [DataMember(Name = "threads")]
    public bool Threads { get; set; }

    /// <summary>One bit for each metric whose line is hidden.</summary>
    [DataMember(Name = "hidden")]
    public int Hidden { get; set; }

    [DataMember(Name = "range")]
    public int Range { get; set; }

    [DataMember(Name = "width")]
    public double Width { get; set; }

    [DataMember(Name = "height")]
    public double Height { get; set; }

    public static Look Load(string folder)
    {
        string path = Path.Combine(folder, "window.json");
        Look? look = null;
        try
        {
            using FileStream file = File.OpenRead(path);
            look = (Look)new DataContractJsonSerializer(typeof(Look)).ReadObject(file);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException or SerializationException)
        {
            // The first start, or a broken file: begin afresh.
        }
        look ??= new Look();
        look.path = path;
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
}
