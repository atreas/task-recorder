using System.Collections.Generic;
using TaskRecorder.Connection;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>
/// Everything that the parts of the window need to show themselves. There is a
/// new one for every change, so they never have to look for what is different.
/// </summary>
public sealed class Scene
{
    /// <param name="feed">Must have a table.</param>
    public Scene(Feed feed, Selection choice, Look look)
    {
        (Choice, Look, Status) = (choice, look, feed.Status);
        Moment = new Moment(feed, choice.Time);
        (Now, Threads) = Moment.IsNow ? (feed.Now, feed.Threads) : (null, null);
        Row = choice.Row == null ? null : new RowSubject(Moment, choice);
        Subject = Row ?? (Subject)new PcSubject(Moment, choice.Side);
    }

    public Selection Choice { get; }

    public Look Look { get; }

    public Status? Status { get; }

    public Moment Moment { get; }

    /// <summary>What is only known about the present, or null while looking back.</summary>
    public Present? Now { get; }

    /// <summary>What each thread of the processor did in the last minute. Null until it is known, and while looking back.</summary>
    public IReadOnlyList<ThreadTick>? Threads { get; }

    /// <summary>What the right half is about.</summary>
    public Subject Subject { get; }

    /// <summary>The same if it is a row of the list, or null.</summary>
    public RowSubject? Row { get; }
}
