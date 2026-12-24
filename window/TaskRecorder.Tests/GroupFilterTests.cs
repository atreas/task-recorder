using TaskRecorder.Model;
using Xunit;

namespace TaskRecorder.Tests;

public class GroupFilterTests
{
    private static readonly Group Session = new()
    {
        Name = "Fix the checkout total",
        About = "Claude session in shop, WSL",
        Program = "Node",
        Exe = @"C:\Program Files\nodejs\node.exe",
    };

    [Theory]
    [InlineData("", true)]
    [InlineData("  ", true)]
    [InlineData("check", true)]
    [InlineData("CHECK fix", true)]
    [InlineData("shop", true)]
    [InlineData("node.exe", true)]
    [InlineData("check mail", false)]
    [InlineData("wsl", false)] // every other row would match
    [InlineData("program files", false)] // and here all of them
    public void Every_word_has_to_be_somewhere(string text, bool matches) => Assert.Equal(matches, new GroupFilter(text).Matches(Session));

    [Fact]
    public void Apps_without_any_details_can_be_found() =>
        Assert.True(new GroupFilter("mail").Matches(new Group { Name = "Mail", About = "Windows" }));
}
