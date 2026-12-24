using System;
using System.Collections.Generic;
using System.Linq;
using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

public class SteadyOrderTests
{
    private TimeSpan now = TimeSpan.FromHours(1);

    private static Group[] Rows(string keys) =>
        [
            .. keys.Select(k => new Group
            {
                Key = k.ToString(),
                Name = $"Name of {k}",
                Values =
                [
                    [7f],
                ],
            }),
        ];

    private static string Keys(IEnumerable<Group> rows) => string.Concat(rows.Select(r => r.Key));

    private SteadyOrder<Group> Order() => new(() => now);

    [Fact]
    public void Rows_keep_their_places_until_the_order_is_old()
    {
        SteadyOrder<Group> order = Order();
        Assert.Equal("abc", Keys(order.Arrange(Rows("abc"), "memory", live: true)));

        now += TimeSpan.FromSeconds(1);
        Assert.Equal("abc", Keys(order.Arrange(Rows("cba"), "memory", live: true)));

        now += TimeSpan.FromSeconds(4);
        Assert.Equal("cba", Keys(order.Arrange(Rows("cba"), "memory", live: true)));
    }

    [Fact]
    public void New_rows_wait_at_the_end_and_ended_ones_stay_without_numbers()
    {
        SteadyOrder<Group> order = Order();
        order.Arrange(Rows("abc"), "memory", live: true);

        IReadOnlyList<Group> rows = order.Arrange(Rows("xca"), "memory", live: true);

        Assert.Equal("abcx", Keys(rows));
        Assert.Equal("Name of b", rows[1].Name);
        Assert.Equal([7, 0, 7, 7], rows.Select(r => r.At(Metric.Cpu, 0)));
    }

    [Fact]
    public void Kept_rows_have_the_new_numbers()
    {
        SteadyOrder<Group> order = Order();
        order.Arrange(Rows("ab"), "memory", live: true);
        Group[] fresh = Rows("ba");

        Assert.Same(fresh[1], order.Arrange(fresh, "memory", live: true)[0]);
    }

    [Theory]
    [InlineData("cpu", true)]
    [InlineData("memory", false)]
    public void Another_question_is_answered_at_once(string about, bool live)
    {
        SteadyOrder<Group> order = Order();
        order.Arrange(Rows("ab"), "memory", live: true);

        Assert.Equal("ba", Keys(order.Arrange(Rows("ba"), about, live)));
    }

    [Fact]
    public void The_recent_ticks_last_about_five_seconds()
    {
        var recent = new RecentTicks<UsageTable>();
        for (int i = 1; i <= 9; i++)
        {
            recent.Add(new UsageTable { Step = 1000, Last = i * 1000 });
        }

        Assert.Equal([5000, 6000, 7000, 8000, 9000], recent.All.Select(t => t.Last));
    }

    [Fact]
    public void Ticks_from_before_the_clock_was_set_back_are_gone()
    {
        var recent = new RecentTicks<UsageTable>();
        recent.Add(new UsageTable { Step = 1000, Last = 90_000 });
        recent.Add(new UsageTable { Step = 1000, Last = 10_000 });

        Assert.Equal([10_000], recent.All.Select(t => t.Last));
    }
}
