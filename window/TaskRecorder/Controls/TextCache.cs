using System;
using System.Collections.Generic;
using System.Windows;
using System.Windows.Media;

namespace TaskRecorder.Controls;

/// <summary>
/// Keeps short texts the way they are drawn. Laying out text is by far the most
/// expensive part of a cell, and the list shows the same few hundred texts,
/// such as "0.1%", again and again.
/// </summary>
/// <param name="size">The font size.</param>
/// <param name="color">The color of the text.</param>
internal sealed class TextCache(double size, Brush color)
{
    private const int Most = 1000;

    private readonly Dictionary<string, (Drawing Drawing, Size Size)> texts = [];
    private double pixels;

    /// <summary>
    /// Draws a text with its right edge at x, and in the middle of a height. If
    /// it is wider than allowed, its end is cut off.
    /// </summary>
    public void DrawRight(
        DrawingContext context,
        Visual on,
        string text,
        double x,
        double height,
        double mostWidth = double.PositiveInfinity
    )
    {
        double now = Painting.PixelsPerUnit(on);
        if (now != pixels || texts.Count >= Most)
        {
            texts.Clear();
            pixels = now;
        }
        if (!texts.TryGetValue(text, out (Drawing Drawing, Size Size) known))
        {
            known = LayOut(on, text, null);
            texts[text] = known;
        }
        if (known.Size.Width > mostWidth)
        {
            known = LayOut(on, text, mostWidth);
        }
        // Text is only sharp if it starts at a whole pixel.
        double Whole(double value) => Math.Round(value * pixels) / pixels;
        var place = new TranslateTransform(Whole(x - known.Size.Width), Whole((height - known.Size.Height) / 2));
        place.Freeze();
        context.PushTransform(place);
        context.DrawDrawing(known.Drawing);
        context.Pop();
    }

    private (Drawing Drawing, Size Size) LayOut(Visual on, string text, double? mostWidth)
    {
        FormattedText laidOut = Painting.Text(on, text, size, color);
        if (mostWidth is double width)
        {
            laidOut.MaxTextWidth = width;
            laidOut.MaxLineCount = 1;
            laidOut.Trimming = TextTrimming.CharacterEllipsis;
        }
        var drawing = new DrawingGroup();
        using (DrawingContext context = drawing.Open())
        {
            context.DrawText(laidOut, new Point(0, 0));
        }
        drawing.Freeze();
        return (drawing, new Size(laidOut.Width, laidOut.Height));
    }
}
