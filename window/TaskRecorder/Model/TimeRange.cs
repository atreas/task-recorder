using System.Collections.Generic;

namespace TaskRecorder.Model;

/// <summary>How much time the graph shows, and in how many steps.</summary>
/// <param name="step">In ms.</param>
/// <param name="lag">How far, in ms, the lines stay behind while they flow. They end a little in the
/// past, so that what is drawn never has to change. 0 if they do not flow.</param>
public sealed class TimeRange(string name, long step, int steps, long lag)
{
    public static readonly IReadOnlyList<TimeRange> All =
    [
        new("1 min", 1000, 60, 2600),
        new("15 min", 2000, 450, 12_000),
        new("1 hour", 12_000, 300, 0),
        new("6 hours", 60_000, 360, 0),
        new("24 hours", 240_000, 360, 0),
        new("7 days", 1_800_000, 336, 0),
    ];

    public static readonly TimeRange LastMinute = All[0];

    /// <summary>The longest range that still shows single spikes.</summary>
    public const int Detailed = 2;

    public string Name { get; } = name;

    public long Step { get; } = step;

    public long Lag { get; } = lag;

    public int Steps { get; } = steps;

    public long Length { get; } = step * steps;

    /// <summary>The steps to read: what is behind the lag, and a few to slide in, come on top.</summary>
    public int StepsToRead { get; } = steps + (lag > 0 ? (int)(lag / step) + 4 : 0);
}
