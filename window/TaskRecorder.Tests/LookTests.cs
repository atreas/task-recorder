using System;
using System.IO;
using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

public sealed class LookTests : IDisposable
{
    private readonly TemporaryFolder folder = new();

    public void Dispose() => folder.Dispose();

    [Fact]
    public void It_is_the_same_the_next_time()
    {
        Look look = Look.Load(folder.Path);
        (look.Zoom, look.Threads, look.Range, look.Width) = (true, true, 3, 1234.5);
        look.Toggle(Metric.Disk);
        look.Save();

        Look next = Look.Load(folder.Path);

        Assert.Equal((true, true, 3, 1234.5), (next.Zoom, next.Threads, next.Range, next.Width));
        Assert.False(next.Shows(Metric.Disk));
        Assert.True(next.Shows(Metric.Cpu));
    }

    [Theory]
    [InlineData("")]
    [InlineData("null")]
    [InlineData("{\"range\":")]
    [InlineData("{\"range\":-1}")]
    public void A_broken_file_is_as_good_as_none(string content)
    {
        File.WriteAllText(folder.File("window.json"), content);

        Assert.Equal(0, Look.Load(folder.Path).Range);
    }

    [Fact]
    public void A_range_that_does_not_exist_becomes_the_last_one()
    {
        File.WriteAllText(folder.File("window.json"), "{\"range\":99}");

        Assert.Equal(TimeRange.All.Count - 1, Look.Load(folder.Path).Range);
    }

    [Fact]
    public void Hiding_the_last_line_brings_all_of_them_back()
    {
        Look look = Look.Load(folder.Path);
        look.Toggle(Metric.Cpu);
        look.Toggle(Metric.Memory);
        look.Toggle(Metric.Disk);
        look.Toggle(Metric.Gpu);
        Assert.False(look.Shows(Metric.Cpu));
        Assert.True(look.Shows(Metric.Network));

        look.Toggle(Metric.Network);

        Assert.All(Metrics.All, m => Assert.True(look.Shows(m)));
    }
}
