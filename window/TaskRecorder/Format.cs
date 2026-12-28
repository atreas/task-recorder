using System;
using System.Globalization;
using TaskRecorder.Model;

namespace TaskRecorder;

/// <summary>Turns numbers into text. The window is in English everywhere, so numbers are too.</summary>
public static class Format
{
    private const double LeastMegabytes = 100; // KB; less is shown in KB

    private static readonly DateTime Epoch = new(1970, 1, 1, 0, 0, 0, DateTimeKind.Utc);

    private static string Number(double value, string format) => value.ToString(format, CultureInfo.InvariantCulture);

    /// <summary>An amount in the units of <see cref="Group"/>.</summary>
    public static string Amount(Metric metric, double value) =>
        metric switch
        {
            Metric.Cpu or Metric.Gpu => Number(value / 100, value < 995 ? "0.0" : "0") + "%",
            Metric.Memory or Metric.Swap => value < 1000 ? Number(value, "0") + " MB" : Number(value / 1024, "0.0") + " GB",
            Metric.Disk => value < LeastMegabytes ? Number(value, "0") + " KB/s" : Megabytes(value) + " MB/s",
            Metric.Network => value < 1000 ? Number(value, "0") + " kb/s"
            : value < 1e6 ? Number(value / 1000, value < 10_000 ? "0.0" : "0") + " Mb/s"
            : Number(value / 1e6, "0.##") + " Gb/s",
            _ => Count((long)value),
        };

    /// <summary>"reads 18, writes 6.0 MB/s", from KB/s, in the unit that suits the larger one.</summary>
    public static string ReadAndWritten(double read, double written) =>
        Math.Max(read, written) < LeastMegabytes
            ? $"reads {Number(read, "0")}, writes {Number(written, "0")} KB/s"
            : $"reads {Megabytes(read)}, writes {Megabytes(written)} MB/s";

    private static string Megabytes(double kilobytes) => Number(kilobytes / 1024, kilobytes < 10_240 ? "0.0" : "0");

    public static string Percent(double value) =>
        Number(
            value,
            value >= 10 || value == 0 ? "0"
                : value >= 1 ? "0.#"
                : "0.##"
        ) + "%";

    public static string Count(long value) => value.ToString("N0", CultureInfo.InvariantCulture);

    public static string Fixed(double value, int digits) => value.ToString("F" + digits, CultureInfo.InvariantCulture);

    /// <summary>"3.2 of 16 GB", from MB.</summary>
    public static string PartOf(double part, double whole) => $"{Number(part / 1024, "0.0")} of {Number(whole / 1024, "0")} GB";

    public static string Duration(double seconds)
    {
        TimeSpan t = TimeSpan.FromSeconds(Math.Max(0, seconds));
        return t.TotalDays >= 1 ? $"{(int)t.TotalDays} d {t.Hours} h"
            : t.TotalHours >= 1 ? $"{t.Hours} h {t.Minutes} min"
            : t.TotalMinutes >= 1 ? $"{t.Minutes} min {t.Seconds} s"
            : $"{t.Seconds} s";
    }

    public static string Shorten(string? text, int length) =>
        text == null ? ""
        : text.Length <= length ? text
        : text.Substring(0, length) + "…";

    /// <summary>"permission was not granted" → "Permission was not granted."</summary>
    public static string Sentence(string text) =>
        text.Length == 0
            ? text
            : char.ToUpperInvariant(text[0]) + text.Substring(1) + (char.IsPunctuation(text[text.Length - 1]) ? "" : ".");

    // ---- times

    public static long ToUnixMs(DateTime utc) => (long)(utc - Epoch).TotalMilliseconds;

    public static double UnixMs(DateTime utc) => (utc - Epoch).TotalMilliseconds;

    public static DateTime ToLocal(long ms) => Epoch.AddMilliseconds(ms).ToLocalTime();

    public static string Clock(long ms, bool seconds) => ToLocal(ms).ToString(seconds ? "HH:mm:ss" : "HH:mm", CultureInfo.InvariantCulture);

    public static string DayAndClock(long ms) => ToLocal(ms).ToString("ddd d MMM HH:mm", CultureInfo.InvariantCulture);

    /// <summary>The time, with the day if it is not today.</summary>
    public static string Stamp(long ms, bool seconds)
    {
        DateTime t = ToLocal(ms);
        string day = t.Date == DateTime.Today ? "" : t.ToString("ddd d MMM, ", CultureInfo.InvariantCulture);
        return day + Clock(ms, seconds);
    }
}
