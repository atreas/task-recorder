using System;
using System.Collections.Generic;
using System.Linq;
using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

public class SteadyOrderTests
{
    private DateTime now = new(2030, 1, 1, 0, 0, 0, DateTimeKind.Utc);

    private static Group[] Rows(string keys) => [.. keys.Select(k => new Group { Key = k.ToString() })];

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
    public void New_rows_wait_at_the_end_and_ended_ones_stay()
    {
        SteadyOrder<Group> order = Order();
        order.Arrange(Rows("abc"), "memory", live: true);

        Assert.Equal("abcx", Keys(order.Arrange(Rows("xca"), "memory", live: true)));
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
            recent.Add(new UsageTable { Step = 1020, Last = i });
        }

        Assert.Equal([5, 6, 7, 8, 9], recent.All.Select(t => t.Last));
    }
}
