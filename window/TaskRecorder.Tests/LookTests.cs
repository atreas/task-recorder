using System;
using System.IO;
using System.Windows;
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

    [Fact]
    public void So_are_the_sizes_and_the_appearance()
    {
        var place = new Rect(-900, 20, 640, 330);
        var appearance = new Appearance
        {
            Scale = 1.25,
            LineWidth = 3,
            Style = LineStyle.Steps,
            Filled = true,
        };
        Look look = Look.Load(folder.Path);
        (look.ListShare, look.GraphShare, look.Compact, look.OnTop) = (0, .7, true, true);
        (look.CompactPlace, look.Appearance) = (place, appearance);
        look.Save();

        Look next = Look.Load(folder.Path);

        Assert.Equal((0.0, .7, true, true), (next.ListShare, next.GraphShare, next.Compact, next.OnTop));
        Assert.Equal((place, appearance), (next.CompactPlace, next.Appearance));
    }

    [Theory]
    [InlineData("{\"range\":1}")] // of an older version
    [InlineData("{\"appearance\":{}}")]
    [InlineData("{\"appearance\":{\"scale\":70,\"line\":-1,\"style\":9}}")]
    public void An_appearance_that_makes_no_sense_becomes_the_usual_one(string content)
    {
        File.WriteAllText(folder.File("window.json"), content);

        Assert.Equal(new Appearance(), Look.Load(folder.Path).Appearance);
    }

    [Theory]
    [InlineData(1, 1.1)]
    [InlineData(-1, .9)]
    [InlineData(99, 2)]
    [InlineData(-99, .7)]
    public void The_scale_goes_in_steps_up_to_its_limits(int steps, double scale) =>
        Assert.Equal(scale, new Appearance().Scaled(steps).Scale);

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
