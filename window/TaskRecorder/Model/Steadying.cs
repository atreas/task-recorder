using System;
using System.Collections.Generic;
using System.Linq;

namespace TaskRecorder.Model;

// Many processes jump from nothing to a lot and back every second. A list that
// followed them would never stand still, so it shows the average of the last
// seconds, and its rows change places only that often.

/// <summary>The newest ticks that together last about <see cref="Length"/>.</summary>
public sealed class RecentTicks<T>
    where T : Series
{
    public const int Length = 5000; // ms
    private const int Slack = 300; // ticks are not exactly a second long

    private readonly List<T> ticks = [];

    public IReadOnlyList<T> All => ticks;

    public void Clear() => ticks.Clear();

    public void Add(T tick)
    {
        ticks.Add(tick);
        long covered = 0;
        int first = ticks.Count;
        while (first > 0 && covered < Length - Slack)
        {
            covered += ticks[--first].Step;
        }
        ticks.RemoveRange(0, first);
    }
}

/// <summary>Keeps rows in their places for a while.</summary>
public sealed class SteadyOrder<T>(Func<DateTime> clock)
    where T : Group
{
    private static readonly TimeSpan Hold = TimeSpan.FromMilliseconds(RecentTicks<UsageTable>.Length - 300);

    private List<T> last = [];
    private string? question;
    private DateTime sorted;

    public SteadyOrder()
        : this(() => DateTime.UtcNow) { }

    /// <summary>
    /// Returns the rows in the order they had before, unless that is old or the
    /// question has changed. Until then a row that has ended keeps its place, and
    /// new ones wait at the end.
    /// </summary>
    /// <param name="rows">In the order they should have.</param>
    /// <param name="about">What decides about the order and the choice of rows.</param>
    /// <param name="live">False while looking back, when nothing moves by itself.</param>
    public IReadOnlyList<T> Arrange(IEnumerable<T> rows, string about, bool live)
    {
        List<T> wanted = [.. rows];
        if (live && about == question && clock() - sorted < Hold)
        {
            Dictionary<string, T> now = wanted.ToDictionary(g => g.Key);
            var before = new HashSet<string>(last.Select(g => g.Key));
            last =
            [
                .. last.Select(g => now.TryGetValue(g.Key, out T current) ? current : g),
                .. wanted.Where(g => !before.Contains(g.Key)),
            ];
            return last;
        }
        question = about;
        sorted = clock();
        return last = wanted;
    }
}
