using System;
using TaskRecorder.Dialogs;
using TaskRecorder.Model;
using TaskRecorder.Theme;
using Xunit;

namespace TaskRecorder.Tests;

public class FormatTests
{
    [Theory]
    [InlineData(Metric.Cpu, 5, "0.1%")]
    [InlineData(Metric.Cpu, 994, "9.9%")]
    [InlineData(Metric.Cpu, 6400, "64%")]
    [InlineData(Metric.Memory, 999, "999 MB")]
    [InlineData(Metric.Memory, 1536, "1.5 GB")]
    [InlineData(Metric.Disk, 99, "99 KB/s")]
    [InlineData(Metric.Disk, 1024, "1.0 MB/s")]
    [InlineData(Metric.Disk, 20480, "20 MB/s")]
    [InlineData(Metric.Network, 999, "999 kb/s")]
    [InlineData(Metric.Network, 6300, "6.3 Mb/s")]
    [InlineData(Metric.Network, 2_500_000, "2.5 Gb/s")]
    [InlineData(Metric.Gpu, 6400, "64%")]
    public void Amounts_have_units_that_fit(Metric metric, double amount, string text) => Assert.Equal(text, Format.Amount(metric, amount));

    [Theory]
    [InlineData(0, 46, "reads 0, writes 46 KB/s")]
    [InlineData(18_432, 6_144, "reads 18, writes 6.0 MB/s")]
    [InlineData(156, 27_430, "reads 0.2, writes 27 MB/s")]
    public void Reading_and_writing_share_a_unit(double read, double written, string text) =>
        Assert.Equal(text, Format.ReadAndWritten(read, written));

    [Theory]
    [InlineData(0, "0%")]
    [InlineData(.163, "0.16%")]
    [InlineData(6.28, "6.3%")]
    [InlineData(72.4, "72%")]
    public void Small_percentages_are_more_exact(double percent, string text) => Assert.Equal(text, Format.Percent(percent));

    [Theory]
    [InlineData(-5, "0 s")]
    [InlineData(59, "59 s")]
    [InlineData(61, "1 min 1 s")]
    [InlineData(7260, "2 h 1 min")]
    [InlineData(90_000, "1 d 1 h")]
    public void Durations_have_two_units_at_most(double seconds, string text) => Assert.Equal(text, Format.Duration(seconds));

    [Fact]
    public void Times_of_other_days_say_which()
    {
        DateTime noon = DateTime.Today.AddHours(12);

        Assert.Equal("12:00", Format.Stamp(Format.ToUnixMs(noon.ToUniversalTime()), seconds: false));
        Assert.EndsWith(
            ", 12:00:00",
            Format.Stamp(Format.ToUnixMs(noon.AddDays(-3).ToUniversalTime()), seconds: true),
            StringComparison.Ordinal
        );
    }

    [Theory]
    [InlineData(.2, .2)]
    [InlineData(.21, .4)]
    [InlineData(6.3, 8)]
    [InlineData(41, 50)]
    [InlineData(100, 100)]
    public void Scales_end_at_round_numbers(double value, double end) => Assert.Equal(end, Scale.RoundUp(value), precision: 9);

    [Theory]
    [InlineData("2.5", 2.5)]
    [InlineData("2,5", 2.5)]
    [InlineData(" 1000 ", 1000d)]
    [InlineData("0.125", .125)]
    [InlineData("1,000", null)]
    [InlineData("1.000", null)]
    [InlineData("10,000,000", null)]
    [InlineData("0", null)]
    [InlineData("-3", null)]
    [InlineData("lots", null)]
    [InlineData("", null)]
    public void Only_clear_numbers_are_accepted(string text, double? number) => Assert.Equal(number, SettingsDialog.Number(text));

    [Theory]
    [InlineData("permission was not granted", "Permission was not granted.")]
    [InlineData("It works!", "It works!")]
    [InlineData("", "")]
    public void Messages_are_sentences(string text, string sentence) => Assert.Equal(sentence, Format.Sentence(text));

    [Theory]
    [InlineData("photo studio", "Ph")]
    [InlineData("_x", "X")]
    [InlineData("…", "?")]
    public void Tiles_show_initials(string name, string letters) => Assert.Equal(letters, LetterTile.Letters(name));
}
