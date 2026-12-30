using System;
using System.Collections.Generic;
using System.Linq;
using System.Runtime.Serialization;

namespace TaskRecorder;

/// <summary>How the points of a graph are connected.</summary>
public enum LineStyle
{
    Smooth,
    Straight,
    Steps,
}

/// <summary>What the user can change about the looks, in the settings.</summary>
[DataContract]
public sealed record Appearance
{
    public static readonly IReadOnlyList<double> Scales = [.7, .8, .9, 1, 1.1, 1.25, 1.5, 1.75, 2];
    public static readonly IReadOnlyList<double> Widths = [1, 1.5, 2, 3, 4];
    public static readonly IReadOnlyList<LineStyle> Styles = [LineStyle.Smooth, LineStyle.Straight, LineStyle.Steps];

    /// <summary>The size of everything in the window. 1 is normal.</summary>
    [DataMember(Name = "scale")]
    public double Scale { get; init; } = 1;

    /// <summary>Of the lines in the graph.</summary>
    [DataMember(Name = "line")]
    public double LineWidth { get; init; } = 2;

    [DataMember(Name = "style")]
    public LineStyle Style { get; init; }

    /// <summary>Whether the area below each line has its color too.</summary>
    [DataMember(Name = "filled")]
    public bool Filled { get; init; }

    /// <summary>The same, with the usual value for everything that makes no sense or was not in the file.</summary>
    public Appearance Checked() =>
        this with
        {
            Scale = Scales.Contains(Scale) ? Scale : 1,
            LineWidth = Widths.Contains(LineWidth) ? LineWidth : 2,
            Style = Styles.Contains(Style) ? Style : LineStyle.Smooth,
        };

    /// <summary>Everything larger, or smaller, by so many steps.</summary>
    public Appearance Scaled(int steps)
    {
        int now = Scales.ToList().IndexOf(Scale);
        return this with { Scale = Scales[Math.Max(0, Math.Min(Scales.Count - 1, now + steps))] };
    }
}
