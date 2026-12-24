using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Input;
using System.Windows.Media;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>
/// A small graph for each thread of the processor, always of the last 60
/// seconds and of the whole PC. None of it is in the history: it starts empty
/// and fills up while it is open.
/// </summary>
public sealed class ThreadGrid : FlowingChart
{
    private const double ColumnGap = 6;
    private const double RowGap = 4;
    private const double HeaderHeight = 16;
    private const long LongestHole = 3000; // ms

    private static readonly Pen Line = Palette.Pen(Palette.Of(Metric.Cpu), 1.4);
    private static readonly Brush Area = Palette.Tint(Metric.Cpu, .25);
    private static readonly Pen BoxEdge = Palette.Pen(Palette.StrongEdge, 1);

    /// <summary>The load of every thread in a tick, in percent.</summary>
    private readonly struct Tick(long end, long length, int[] loads)
    {
        public long End { get; } = end;

        public long Start { get; } = end - length;

        public double Middle => (Start + End) / 2.0;

        public int[] Loads { get; } = loads;
    }

    private readonly List<Tick> ticks = [];
    private readonly DrawingVisual tip = new();
    private int count;
    private int? over;
    private bool lookingBack;

    public ThreadGrid()
    {
        Lag = 2600;
        Flowing = true;
        AddVisualChild(tip);
        AutomationProperties.SetName(this, "Load of each processor thread over the last 60 seconds");
    }

    protected override int VisualChildrenCount => 2;

    private int Columns =>
        count switch
        {
            <= 4 => Math.Max(1, count),
            <= 8 => 4,
            <= 32 => 8,
            _ => 16,
        };

    private bool Fits => count > 0 && ActualWidth >= 200 && ActualHeight >= 36;

    /// <summary>Empties the graphs, before they are shown.</summary>
    public void Clear(int threads)
    {
        ticks.Clear();
        count = threads;
        Halt();
        Refresh();
    }

    /// <summary>Whether the rest of the window shows the past, of which there is nothing here.</summary>
    public void SetLookingBack(bool value)
    {
        if (lookingBack == value)
        {
            return;
        }
        lookingBack = value;
        StillAt = Painting.Now() - Lag;
        Flowing = !value;
        Frame.Opacity = value ? .3 : 1;
        Refresh();
    }

    public void Add(long end, long length, int[]? loads)
    {
        const long Spare = 10_000;
        if (loads is not { Length: > 0 } || (ticks.Count > 0 && ticks[ticks.Count - 1].End >= end))
        {
            return;
        }
        ticks.Add(new Tick(end, length, loads));
        ticks.RemoveAll(t => t.End < end - Span - Spare);
        count = loads.Length;
        Refresh();
    }

    protected override Visual GetVisualChild(int index) => index == 0 ? base.GetVisualChild(0) : tip;

    protected override HitTestResult HitTestCore(PointHitTestParameters hitTestParameters) =>
        new PointHitTestResult(this, hitTestParameters.HitPoint);

    protected override void OnRenderSizeChanged(SizeChangedInfo sizeInfo) => Refresh();

    protected override void OnMouseMove(MouseEventArgs e) => HoverAt(e.GetPosition(this));

    protected override void OnMouseLeave(MouseEventArgs e) => HoverAt(new Point(-1, -1));

    public void HoverAt(Point point)
    {
        int? found = null;
        for (int i = 0; Fits && i < count; i++)
        {
            if (Cell(i).Contains(point))
            {
                found = i;
            }
        }
        if (found != over)
        {
            over = found;
            DrawTip();
        }
    }

    /// <summary>
    /// The picture of each graph reaches into the gap on its right, and that is
    /// what slides into view. Once the gap is used up, the lines are drawn again.
    /// </summary>
    protected override void Move()
    {
        base.Move();
        if (Shifted > ColumnGap - 1 && Fits)
        {
            DrawLines();
        }
    }

    private void Refresh()
    {
        if (!Fits)
        {
            return;
        }
        DrawLines();
        InvalidateVisual();
        DrawTip();
    }

    private Rect Cell(int i)
    {
        int columns = Columns;
        int rows = (count + columns - 1) / columns;
        (int column, int row) = (i % columns, i / columns);
        double pixels = Painting.PixelsPerUnit(this);
        double Whole(double v) => Math.Round(v * pixels) / pixels;
        double width = (ActualWidth + ColumnGap) / columns;
        double height = (ActualHeight - HeaderHeight + RowGap) / rows;
        double left = Whole(column * width);
        double top = Whole(HeaderHeight + row * height);
        return new Rect(
            left,
            top,
            Math.Max(1, Whole((column + 1) * width) - ColumnGap - left),
            Math.Max(1, Whole(HeaderHeight + (row + 1) * height) - RowGap - top)
        );
    }

    protected override void OnRender(DrawingContext drawingContext)
    {
        if (!Fits)
        {
            return;
        }
        string header = lookingBack
            ? "Threads are only shown live, they are not in the history. Press “Now” to go back."
            : "Each thread of the whole PC, last 60 seconds";
        drawingContext.DrawText(Painting.Text(this, header, 11, Palette.Dim), new Point(0, 0));
        for (int i = 0; i < count; i++)
        {
            Rect cell = Cell(i);
            drawingContext.DrawRectangle(Palette.Well, null, cell);
            if (cell.Height >= 14 && cell.Width >= 34)
            {
                drawingContext.DrawText(Painting.Text(this, Format.Count(i), 9.5, Palette.StrongEdge), new Point(cell.Left + 3, cell.Top));
            }
        }
    }

    private void DrawLines()
    {
        BeginLines(Cell(0).Width);
        Rect[] cells = [.. Enumerable.Range(0, count).Select(Cell)];
        var visible = new GeometryGroup { FillRule = FillRule.Nonzero };
        foreach (Rect cell in cells)
        {
            visible.Children.Add(new RectangleGeometry(cell));
        }
        visible.Freeze();
        Frame.Clip = visible;
        using DrawingContext context = Lines.RenderOpen();
        for (int i = 0; i < count; i++)
        {
            Rect cell = cells[i];
            context.PushClip(new RectangleGeometry(new Rect(cell.Left, cell.Top, cell.Width + ColumnGap, cell.Height)));
            foreach (List<Point> stretch in Stretches(i, cell))
            {
                if (stretch.Count > 1)
                {
                    context.DrawGeometry(Area, Line, Curve(stretch, cell.Bottom));
                }
            }
            context.Pop();
        }
    }

    private static StreamGeometry Curve(List<Point> points, double bottom)
    {
        var geometry = new StreamGeometry();
        using (StreamGeometryContext context = geometry.Open())
        {
            context.BeginFigure(new Point(points[0].X, bottom), isFilled: true, isClosed: false);
            context.LineTo(points[0], isStroked: false, isSmoothJoin: false);
            context.PolyBezierTo(Painting.Smooth(points), isStroked: true, isSmoothJoin: true);
            context.LineTo(new Point(points[points.Count - 1].X, bottom), isStroked: false, isSmoothJoin: false);
        }
        geometry.Freeze();
        return geometry;
    }

    /// <summary>The points of a thread's line. Ticks closer than 3 pixels become one point.</summary>
    private IEnumerable<List<Point>> Stretches(int thread, Rect cell)
    {
        const double Closest = 3; // pixels
        const double Inset = .7; // half the line, so that it is not cut at the edges
        const long Second = 1000;
        long bundleLength = Second * Math.Max(1, (long)Math.Ceiling(Closest / (Second * PixelsPerMs)));
        var points = new List<Point>();
        var bundle = new List<Tick>();
        void Finish()
        {
            if (bundle.Count > 0)
            {
                double x = cell.Right + (bundle.Average(t => t.Middle) - DrawnAt) * PixelsPerMs;
                points.Add(new Point(x, cell.Bottom - Inset - bundle.Average(t => t.Loads[thread]) / 100 * (cell.Height - 2 * Inset)));
                bundle.Clear();
            }
        }
        foreach (Tick tick in ticks.Where(t => thread < t.Loads.Length))
        {
            if (bundle.Count > 0 && bundle[0].End / bundleLength != tick.End / bundleLength)
            {
                Tick last = bundle[bundle.Count - 1];
                Finish();
                if (tick.Start - last.End > LongestHole)
                {
                    yield return points;
                    points = [];
                }
            }
            bundle.Add(tick);
        }
        Finish();
        yield return points;
    }

    private void DrawTip()
    {
        using DrawingContext context = tip.RenderOpen();
        if (over is not int thread || thread >= count || lookingBack || ticks.Count == 0)
        {
            return;
        }
        long newest = ticks[ticks.Count - 1].End;
        int[] seen = [.. ticks.Where(t => thread < t.Loads.Length && t.End > newest - Span).Select(t => t.Loads[thread])];
        if (seen.Length == 0)
        {
            return;
        }
        const double Height = 40;
        Rect cell = Cell(thread);
        FormattedText title = Painting.Text(this, $"Thread {thread}", 12, Palette.Ink, bold: true);
        FormattedText loads = Painting.Text(this, $"{seen[seen.Length - 1]}% now, highest {seen.Max()}%", 12, Palette.Ink);
        double width = Math.Max(title.Width, loads.Width) + 20;
        double left = Math.Max(0, Math.Min(ActualWidth - width, cell.Left + (cell.Width - width) / 2));
        double top = cell.Bottom + 4;
        context.DrawRectangle(null, BoxEdge, cell);
        context.DrawRoundedRectangle(Palette.Tip, BoxEdge, new Rect(left, top, width, Height), 5, 5);
        context.DrawText(title, new Point(left + 10, top + 3));
        context.DrawText(loads, new Point(left + 10, top + 19));
    }
}
