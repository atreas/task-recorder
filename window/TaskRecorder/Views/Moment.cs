using TaskRecorder.Connection;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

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
        Members = feed.Members;
        IsNow = time == null;
        TableStep = time is long at ? Table.StepBefore(at) : Table.Newest();
        IsAverage = IsNow && feed.Average != null;
        Pc = IsAverage ? feed.Tick! : Table;
        Apps = IsAverage ? feed.Average! : Table;
        Step = IsAverage ? 0 : TableStep;
        IsKnown = Pc.Has(Step);
        bool averaged = IsNow && feed.AverageMembers != null;
        MembersThen = averaged ? feed.AverageMembers : Members;
        MembersStep = averaged ? 0 : TableStep;
    }

    public bool IsNow { get; }

    /// <summary>Whether anything was recorded then.</summary>
    public bool IsKnown { get; }

    /// <summary>Whether the numbers of apps are averages of the last seconds.</summary>
    public bool IsAverage { get; }

    /// <summary>The whole visible time.</summary>
    public UsageTable Table { get; }

    /// <summary>The chosen moment in <see cref="Table"/>.</summary>
    public int TableStep { get; }

    /// <summary>The table for the numbers of the whole PC.</summary>
    public UsageTable Pc { get; }

    /// <summary>The table for the numbers of apps.</summary>
    public UsageTable Apps { get; }

    /// <summary>The chosen moment in <see cref="Pc"/> and <see cref="Apps"/>.</summary>
    public int Step { get; }

    /// <summary>
    /// The processes of the chosen app over the whole visible time, with the same
    /// steps as <see cref="Table"/>. Null if they are not known yet.
    /// </summary>
    public MemberTable? Members { get; }

    /// <summary>The table for the numbers of processes.</summary>
    public MemberTable? MembersThen { get; }

    /// <summary>The chosen moment in <see cref="MembersThen"/>.</summary>
    public int MembersStep { get; }

    /// <summary>The time it stands for.</summary>
    public string Stamp => Format.Stamp(Table.EndOf(TableStep), Table.ToTheSecond);
}
