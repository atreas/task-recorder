using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows.Media;
using TaskRecorder.Model;

namespace TaskRecorder.Theme;

/// <summary>Every color of the window. Styles.xaml uses them too.</summary>
public static class Palette
{
    public static readonly SolidColorBrush Page = Solid(0x14171A);
    public static readonly SolidColorBrush Card = Solid(0x1D2125);
    public static readonly SolidColorBrush Well = Solid(0x15191C);
    public static readonly SolidColorBrush Tip = Solid(0x262C32, 0xF5);
    public static readonly SolidColorBrush Popup = Solid(0x262C32);

    public static readonly SolidColorBrush Ink = Solid(0xECEFF1);
    public static readonly SolidColorBrush Dim = Solid(0xA9B1B8);
    public static readonly SolidColorBrush Faint = Solid(0x8F989F);

    public static readonly SolidColorBrush Line = Solid(0x2B3036);
    public static readonly SolidColorBrush GridLine = Solid(0x262C32);
    public static readonly SolidColorBrush Edge = Solid(0x3A4148);
    public static readonly SolidColorBrush StrongEdge = Solid(0x6A747E);
    public static readonly SolidColorBrush Thumb = Solid(0x4A525A);

    public static readonly SolidColorBrush Hover = Solid(0x2A3138);
    public static readonly SolidColorBrush Selected = Solid(0x2B4A6B);
    public static readonly SolidColorBrush SelectedEdge = Solid(0x4F8CCB);
    public static readonly SolidColorBrush Focus = Solid(0x84B9F3);

    public static readonly SolidColorBrush Paused = Solid(0x4A3A14);
    public static readonly SolidColorBrush PausedEdge = Solid(0xE0A92E);

    public static readonly SolidColorBrush Danger = Solid(0xEB6263);
    public static readonly SolidColorBrush DangerInk = Solid(0xF3A3A3);

    // Chosen so that all five stay apart on one graph, for color-blind eyes
    // too. The tray icon uses the same: see internal/tray/icon.go.
    private static readonly Color[] metrics = [Rgb(0x0280F7), Rgb(0xC14ABB), Rgb(0x1BB685), Rgb(0xF0720A), Rgb(0xE3CF2B)];

    // Behind white numbers. Only the yellow has to be darker for that.
    private static readonly Color[] shades = [.. metrics.Take(4), Rgb(0xA08F12)];

    private static readonly Dictionary<Color, SolidColorBrush> cache = [];

    public static SolidColorBrush Of(Metric metric) => Brush(metrics[(int)metric]);

    /// <summary>The background of a number, more or less transparent.</summary>
    /// <param name="strength">From 0 to 1. It is rounded, so that there are few different brushes.</param>
    public static SolidColorBrush Tint(Metric metric, double strength)
    {
        const int Shades = 24;
        int shade = (int)(Math.Max(0, Math.Min(1, strength)) * Shades);
        Color color = shades[(int)metric];
        color.A = (byte)(shade * 255 / Shades);
        return Brush(color);
    }

    public static SolidColorBrush Brush(Color color)
    {
        if (!cache.TryGetValue(color, out SolidColorBrush brush))
        {
            brush = new SolidColorBrush(color);
            brush.Freeze(); // unchangeable brushes cost WPF much less
            cache[color] = brush;
        }
        return brush;
    }

    public static Pen Pen(Brush brush, double width)
    {
        var pen = new Pen(brush, width)
        {
            LineJoin = PenLineJoin.Round,
            StartLineCap = PenLineCap.Round,
            EndLineCap = PenLineCap.Round,
        };
        pen.Freeze();
        return pen;
    }

    private static Color Rgb(int rgb, byte alpha = 0xFF) => Color.FromArgb(alpha, (byte)(rgb >> 16), (byte)(rgb >> 8), (byte)rgb);

    private static SolidColorBrush Solid(int rgb, byte alpha = 0xFF)
    {
        var brush = new SolidColorBrush(Rgb(rgb, alpha));
        brush.Freeze();
        return brush;
    }
}
