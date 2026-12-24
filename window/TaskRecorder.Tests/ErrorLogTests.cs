using System;
using System.IO;
using Xunit;

namespace TaskRecorder.Tests;

public sealed class ErrorLogTests : IDisposable
{
    private readonly TemporaryFolder folder = new();

    public void Dispose() => folder.Dispose();

    [Fact]
    public void An_error_that_comes_back_every_second_is_written_once()
    {
        var log = new ErrorLog(folder.Path);
        log.Write(new NotSupportedException("one"));
        log.Write(new NotSupportedException("one"));
        log.Write(new NotSupportedException("two"));

        Assert.Equal(2, File.ReadAllLines(log.File).Length);
    }

    [Fact]
    public void It_does_not_grow_for_ever()
    {
        var log = new ErrorLog(folder.Path);
        File.WriteAllText(log.File, new string('x', 2_000_000));

        log.Write(new NotSupportedException());

        Assert.InRange(new FileInfo(log.File).Length, 1, 1000);
        Assert.True(File.Exists(log.File + ".old"));
    }
}
