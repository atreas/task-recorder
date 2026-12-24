using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

public class UsageTableTests
{
    private const long Start = 1_700_000_000_000;

    [Fact]
    public void A_tick_gets_the_next_step_when_steps_are_a_second_long()
    {
        UsageTable table = Tables.Table(Start, 1000, [100, 200, 300]).Prepare();

        Assert.True(table.Merge(Tables.Tick(Start + 4000, cpu: 900)));

        Assert.Equal(Start + 1000, table.From);
        Assert.Equal(3, table.Steps);
        Assert.Equal([200, 300, 900], Cpu(table));
        Assert.Equal(900, table.Windows(Metric.Cpu, 2));
        Assert.Equal(Start + 4000, table.Last);
    }

    [Fact]
    public void Ticks_that_are_a_little_late_do_not_smear_over_two_steps()
    {
        UsageTable table = Tables.Table(Start, 1000, [100, 100]).Prepare();

        table.Merge(Tables.Tick(Start + 3040, cpu: 500));

        Assert.Equal([100, 500], Cpu(table));
    }

    [Fact]
    public void Longer_steps_hold_the_average_of_their_ticks()
    {
        UsageTable table = Tables.Table(Start, 2000, [100, -1]).Prepare();

        table.Merge(Tables.Tick(Start + 3000, cpu: 100));
        table.Merge(Tables.Tick(Start + 4000, cpu: 300));

        Assert.Equal(Start, table.From);
        Assert.Equal(200, table.Find(Tables.Anna)!.At(Metric.Cpu, 1), precision: 3);
        Assert.Equal(300, table.Peak(Metric.Cpu, 1));
    }

    [Fact]
    public void A_tick_that_is_already_in_it_changes_nothing()
    {
        UsageTable table = Tables.Table(Start, 1000, [100, 200]).Prepare();

        Assert.True(table.Merge(Tables.Tick(Start + 2000, cpu: 999)));

        Assert.Equal([100, 200], Cpu(table));
    }

    [Fact]
    public void An_app_that_is_not_in_a_tick_used_nothing()
    {
        UsageTable table = Tables.Table(Start, 1000, [100, 200]).Prepare();

        Assert.True(table.Merge(Tables.Tick(Start + 3000, cpu: 50, Tables.Ben, "Ben")));

        Assert.Equal([200, 0], Cpu(table));
        Assert.Equal(50, table.Find(Tables.Ben)!.At(Metric.Cpu, 1));
        Assert.Equal(0, table.Find(Tables.Ben)!.At(Metric.Cpu, 0));
    }

    [Fact]
    public void Names_are_sent_once_and_remembered()
    {
        UsageTable table = Tables.Table(Start, 1000, [100]).Prepare();
        UsageTable tick = Tables.Tick(Start + 2000, cpu: 1);

        table.Merge(tick);

        Assert.Equal("Anna", tick.Find(Tables.Anna)!.Name);
    }

    [Fact]
    public void An_app_that_nobody_introduced_means_reading_everything_again()
    {
        UsageTable table = Tables.Table(Start, 1000, [100]).Prepare();

        Assert.False(table.Merge(Tables.Tick(Start + 2000, cpu: 1, Tables.Ben, name: null)));
    }

    [Fact]
    public void The_average_counts_an_app_as_idle_while_it_is_missing()
    {
        UsageTable[] ticks = [Tables.Tick(Start, 300, name: "Anna").Prepare(), Tables.Tick(Start + 1000, 60, Tables.Ben, "Ben").Prepare()];

        UsageTable average = UsageTable.Average(ticks);

        Assert.Equal(150, average.Find(Tables.Anna)!.At(Metric.Cpu, 0), precision: 3);
        Assert.Equal(30, average.Find(Tables.Ben)!.At(Metric.Cpu, 0), precision: 3);
        Assert.Equal(180, average.Windows(Metric.Cpu, 0), precision: 3);
    }

    [Fact]
    public void Shares_are_parts_of_what_the_PC_can_do()
    {
        UsageTable table = Tables.Table(Start, 1000, [100]).Prepare();

        Assert.Equal(25, table.Share(Metric.Cpu, 0, 2500, wholePc: false));
        Assert.Equal(50, table.Share(Metric.Memory, 0, 8000, wholePc: false));
        Assert.Equal(10, table.Share(Metric.Network, 0, 10_000, wholePc: false));
    }

    [Fact]
    public void The_step_before_a_time_is_within_the_table()
    {
        UsageTable table = Tables.Table(Start, 1000, [1, 2, 3]).Prepare();

        Assert.Equal(0, table.StepBefore(Start - 50_000));
        Assert.Equal(1, table.StepBefore(table.EndOf(1)));
        Assert.Equal(2, table.StepBefore(Start + 50_000));
    }

    private static double[] Cpu(UsageTable table)
    {
        var values = new double[table.Steps];
        for (int i = 0; i < values.Length; i++)
        {
            values[i] = table.Find(Tables.Anna)!.At(Metric.Cpu, i);
        }
        return values;
    }
}
