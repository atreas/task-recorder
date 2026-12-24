using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>What the user has chosen to see. What is kept for the next time is in <see cref="Look"/>.</summary>
public sealed class Selection
{
    /// <summary>One of the sides in <see cref="Group"/>, or null for the whole PC.</summary>
    public string? Side { get; set; }

    public GroupMode Mode { get; set; }

    public Metric SortBy { get; set; } = Metric.Memory;

    /// <summary>The moment that the user looks back at, or null for now.</summary>
    public long? Time { get; set; }

    /// <summary>The end of the visible time while looking back.</summary>
    public long? End { get; set; }

    /// <summary>The key of the chosen row.</summary>
    public string? Row { get; private set; }

    /// <summary>The key of a process in it that was chosen too.</summary>
    public string? Process { get; set; }

    /// <summary>The process whose details are shown. When the rows are processes, that is the chosen one.</summary>
    public string? DetailedProcess => Process ?? (Mode == GroupMode.Process ? Row : null);

    public void Choose(string? row) => (Row, Process) = (row, null);

    public void FollowPresent() => Time = End = null;

    /// <summary>Whether a row is on the chosen side.</summary>
    public bool Includes(Group group) => Side == null || group.Side == Side;
}
