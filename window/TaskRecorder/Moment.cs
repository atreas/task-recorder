using TaskRecorder.Model;

namespace TaskRecorder;

/// <summary>
/// Where the numbers of the chosen moment are. While the window follows the
/// present, the whole PC shows the newest tick, as Task Manager does, and apps
/// the average of the last seconds. Otherwise both show a step of the table.
/// </summary>
public sealed class Moment
{
    /// <param name="feed">Must have a table.</param>
    /// <param name="time">The chosen time, or null for now.</param>
    public Moment(Feed feed, long? time)
    {
        Table = feed.Table!;
        IsNow = time == null;
        TableStep = time is long at ? Table.StepBefore(at) : Table.Newest();
        bool ticking = IsNow && feed.Tick != null;
        Pc = ticking ? feed.Tick! : Table;
        Apps = ticking ? feed.Average! : Table;
        Step = ticking ? 0 : TableStep;
        IsKnown = Pc.Has(Step);
        bool averaged = IsNow && feed.AverageMembers != null;
        Members = averaged ? feed.AverageMembers : feed.Members;
        MembersStep = averaged ? 0 : TableStep;
    }

    public bool IsNow { get; }

    /// <summary>Whether anything was recorded then.</summary>
    public bool IsKnown { get; }

    /// <summary>The whole visible time.</summary>
    public UsageTable Table { get; }

    public int TableStep { get; }

    /// <summary>The table for the numbers of the whole PC.</summary>
    public UsageTable Pc { get; }

    /// <summary>The table for the numbers of apps.</summary>
    public UsageTable Apps { get; }

    /// <summary>The step in <see cref="Pc"/> and <see cref="Apps"/>.</summary>
    public int Step { get; }

    /// <summary>The processes of the chosen app, or null if they are not known yet.</summary>
    public MemberTable? Members { get; }

    public int MembersStep { get; }

    /// <summary>Whether times should be shown with seconds.</summary>
    public bool ToTheSecond => Table.Step < 60_000;

    /// <summary>The time it stands for.</summary>
    public string Stamp => Format.Stamp(Table.EndOf(TableStep), ToTheSecond);
}
