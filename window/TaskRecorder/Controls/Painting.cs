using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.Windows;
using System.Windows.Media;

namespace TaskRecorder.Controls;

/// <summary>Helpers for the controls that paint themselves.</summary>
internal static class Painting
{
    private static readonly Typeface Normal = new("Segoe UI");
    private static readonly Typeface Bold = new(new FontFamily("Segoe UI"), FontStyles.Normal, FontWeights.SemiBold, FontStretches.Normal);

    private static readonly Stopwatch Watch = Stopwatch.StartNew();
    private static double started;

    public static double PixelsPerUnit(Visual visual) => VisualTreeHelper.GetDpi(visual).DpiScaleX;

    public static FormattedText Text(Visual on, string text, double size, Brush color, bool bold = false) =>
        new(
            text,
            CultureInfo.InvariantCulture,
            FlowDirection.LeftToRight,
            bold ? Bold : Normal,
            size,
            color,
            null,
            TextFormattingMode.Display,
            PixelsPerUnit(on)
        );

    /// <summary>
    /// The Unix time in ms. It is finer than the system clock, whose steps of up
    /// to 16 ms would make lines tremble.
    /// </summary>
    public static double Now()
    {
        const double Tolerance = 60;
        double coarse = Format.UnixMs(DateTime.UtcNow);
        double fine = started + Watch.Elapsed.TotalMilliseconds;
        if (Math.Abs(coarse - fine) > Tolerance) // the first call, or the clock was set
        {
            started += coarse - fine;
            fine = coarse;
        }
        return fine;
    }

    /// <summary>
    /// The points of a curve through <paramref name="p"/> for PolyBezierTo. It
    /// never swings above or below the points, so it shows no value that was not
    /// there (monotone cubic interpolation, Steffen 1990).
    /// </summary>
    public static List<Point> Smooth(IReadOnlyList<Point> p)
    {
        int n = p.Count;
        double[] slope = Slopes(p);
        var curve = new List<Point>(3 * n);
        for (int i = 0; i < n - 1; i++)
        {
            double third = (p[i + 1].X - p[i].X) / 3;
            curve.Add(new Point(p[i].X + third, p[i].Y + third * slope[i]));
            curve.Add(new Point(p[i + 1].X - third, p[i + 1].Y - third * slope[i + 1]));
            curve.Add(p[i + 1]);
        }
        return curve;
    }

    private static double[] Slopes(IReadOnlyList<Point> p)
    {
        int n = p.Count;
        var slope = new double[n];
        double widthBefore = 0;
        double before = 0;
        for (int i = 0; i < n; i++)
        {
            double width = i < n - 1 ? p[i + 1].X - p[i].X : 0;
            double after = width > 0 ? (p[i + 1].Y - p[i].Y) / width : 0;
            if (i == 0)
            {
                slope[i] = after;
            }
            else if (i == n - 1)
            {
                slope[i] = before;
            }
            else if (before * after > 0) // else it is a peak or a dip, which is flat
            {
                double weighted = Math.Abs((before * width + after * widthBefore) / (widthBefore + width));
                slope[i] = Math.Sign(before) * Math.Min(2 * Math.Min(Math.Abs(before), Math.Abs(after)), weighted);
            }
            widthBefore = width;
            before = after;
        }
        return slope;
    }
}
