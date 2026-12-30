using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Media;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>A graph with a line per metric, all on the same scale in percent.</summary>
public sealed class UsageGraph : FlowingChart
{
    private const double FooterHeight = 18;
    private const double Smallest = 60;
    private const double Transparent = .17; // the area below a line, so that all five can be seen

    private Pen[] pens = [];

    /// <summary>The steps that <see cref="Percent"/> belongs to.</summary>
    public Series? Data { get; set; }

    /// <summary>The value of each metric in each step. NaN means that nothing is known.</summary>
    public float[][] Percent { get; } = new float[Metrics.Shown][];

    public bool[] Shown { get; } = [.. Metrics.All.Select(_ => true)];

    /// <summary>The percentage at the upper edge.</summary>
    public double Top { get; set; } = 100;

    /// <summary>Texts below the left edge, the middle and the right edge.</summary>
    public string[] Times { get; set; } = ["", "", ""];

    /// <summary>The part that holds the lines.</summary>
    public Rect Plot => new(0, 0, Math.Max(8, ActualWidth), Math.Max(8, ActualHeight - FooterHeight));

    private bool Fits => Data != null && ActualWidth >= Smallest && ActualHeight >= Smallest;

    public double XOf(double time) => Plot.Right + (time - Edge) * Plot.Width / Span;

    public int StepAt(double x)
    {
        if (Data == null)
        {
            return 0;
        }
        double time = Edge + (x - Plot.Right) * Span / Plot.Width;
        return (int)Math.Max(0, Math.Min(Data.Steps - 1, Math.Floor((time - Data.From) / Data.Step)));
    }

    public override void Refresh()
    {
        if (!Fits)
        {
            return;
        }
        BeginLines(Plot.Width);
        DrawLines();
        InvalidateVisual();
    }

    protected override void OnRender(DrawingContext drawingContext)
    {
        if (!Fits)
        {
            return;
        }
        const int Quarters = 4;
        Rect plot = Plot;
        double pixels = Painting.PixelsPerUnit(this);
        drawingContext.DrawRectangle(Palette.Well, null, plot);
        for (int q = 1; q < Quarters; q++)
        {
            double y = Math.Round((plot.Top + plot.Height * q / Quarters) * pixels) / pixels;
            drawingContext.DrawRectangle(Palette.GridLine, null, new Rect(plot.Left, y, plot.Width, 1));
        }
        for (int q = 0; q < Quarters; q += 2)
        {
            FormattedText label = Painting.Text(this, Format.Percent(Top * (Quarters - q) / Quarters), 11, Palette.Faint);
            drawingContext.DrawText(label, new Point(plot.Left + 5, plot.Top + plot.Height * q / Quarters + 1));
        }
        for (int i = 0; i < Times.Length; i++)
        {
            FormattedText label = Painting.Text(this, Times[i], 11.5, Palette.Dim);
            drawingContext.DrawText(label, new Point(plot.Left + (plot.Width - label.Width) * i / (Times.Length - 1), plot.Bottom + 2));
        }
    }

    private void DrawLines()
    {
        var visible = new RectangleGeometry(Plot);
        visible.Freeze();
        Frame.Clip = visible;
        using DrawingContext context = Lines.RenderOpen();
        if (pens.Length == 0 || pens[0].Thickness != Appearance.LineWidth)
        {
            pens = [.. Metrics.All.Select(m => Palette.Pen(Palette.Of(m), Appearance.LineWidth))];
        }
        int[] metrics = [.. Enumerable.Range(0, Percent.Length).Where(m => Shown[m]).Reverse()]; // CPU on top
        List<Point>[][] lines = [.. metrics.Select(m => Stretches(Percent[m]).ToArray())];
        if (Appearance.Filled) // all of them before the first line, or they would tint the lines
        {
            for (int i = 0; i < metrics.Length; i++)
            {
                Brush area = Palette.Tint((Metric)metrics[i], Transparent);
                context.DrawGeometry(area, null, Painting.Line(lines[i], Appearance.Style, Plot.Bottom));
            }
        }
        for (int i = 0; i < metrics.Length; i++)
        {
            context.DrawGeometry(null, pens[metrics[i]], Painting.Line(lines[i], Appearance.Style, bottom: null));
        }
    }

    /// <summary>
    /// The points of a line. It has gaps where nothing is known for a while.
    /// Steps that are too close together become one point: their average, or the
    /// highest where that stands out, so that no short spike is lost.
    /// </summary>
    private IEnumerable<List<Point>> Stretches(float[] values)
    {
        const double Closest = 3.8; // pixels
        const long LongestHole = 3000; // ms
        const double Standout = .04; // of the scale
        double inset = Math.Max(1, Appearance.LineWidth / 2); // or the line would be cut at the edges
        Series data = Data!;
        Rect plot = Plot;
        int join = Math.Max(1, (int)Math.Ceiling(Closest / (data.Step * PixelsPerMs)));
        long first = data.From / data.Step; // so that the same steps stay together while time goes on
        long hole = 0;
        var points = new List<Point>();
        for (int i = 0, next; i < data.Steps; i = next)
        {
            long bundle = (first + i) / join;
            double sum = 0;
            double highest = -1;
            int count = 0;
            int highestAt = i;
            for (next = i; next < data.Steps && (first + next) / join == bundle; next++)
            {
                float value = values[next];
                if (float.IsNaN(value))
                {
                    continue;
                }
                sum += value;
                count++;
                if (value > highest)
                {
                    highest = value;
                    highestAt = next;
                }
            }
            if (count == 0)
            {
                hole += (next - i) * data.Step;
                if (hole > Math.Max(LongestHole, 2 * join * data.Step) && points.Count > 0)
                {
                    yield return points;
                    points = [];
                }
                continue;
            }
            hole = 0;
            double average = sum / count;
            bool spike = highest - average > Top * Standout;
            double time = data.From + data.Step * (spike ? highestAt + .5 : (i + next) / 2.0);
            double part = Math.Max(0, Math.Min(1, (spike ? highest : average) / Top));
            points.Add(new Point(plot.Right + (time - DrawnAt) * PixelsPerMs, plot.Bottom - inset - part * (plot.Height - 2 * inset)));
        }
        if (points.Count > 0)
        {
            yield return points;
        }
    }
}
