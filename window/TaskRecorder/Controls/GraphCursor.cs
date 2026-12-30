using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Automation.Peers;
using System.Windows.Input;
using System.Windows.Media;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>A line of the box that follows the pointer.</summary>
/// <param name="color">Null for a line that belongs to the one above.</param>
public sealed class TipLine(Brush? color, string name, string value)
{
    public Brush? Color { get; } = color;

    public string Name { get; } = name;

    public string Value { get; } = value;
}

/// <summary>
/// Lies on top of the graph. A moment is picked by clicking, dragging or with
/// the arrow keys, and the numbers under the pointer are shown.
/// </summary>
public sealed class GraphCursor : FrameworkElement
{
    private const int Page = 20; // steps

    private static readonly Pen BoxEdge = Palette.Pen(Palette.StrongEdge, 1);
    private static readonly Pen FocusEdge = Palette.Pen(Palette.Focus, 2);
    private static readonly Brush HoverLine = Palette.Brush(Color.FromArgb(0x80, 0xFF, 0xFF, 0xFF));

    private readonly UsageGraph graph;
    private int? step;
    private double? hover;

    public GraphCursor(UsageGraph graph)
    {
        this.graph = graph;
        Focusable = true;
        Cursor = Cursors.Hand;
        AutomationProperties.SetName(this, "Graph. Left and right arrow keys pick a moment.");
    }

    public event EventHandler<int>? Picked;

    /// <summary>What to say about a step. Nothing if it is not known.</summary>
    public Func<int, IReadOnlyList<TipLine>> Describe { get; set; } = _ => [];

    /// <summary>
    /// Something in the same place that the box at the pointer may cover, but
    /// that still gets the clicks: pointing at it makes the box disappear.
    /// </summary>
    public FrameworkElement? Below { get; set; }

    private Rect Hole =>
        Below is { IsVisible: true } below
            ? new Rect(
                below.Margin.Left,
                below.Margin.Top,
                Math.Max(0, below.DesiredSize.Width - below.Margin.Left - below.Margin.Right),
                Math.Max(0, below.DesiredSize.Height - below.Margin.Top - below.Margin.Bottom)
            )
            : Rect.Empty;

    /// <param name="picked">The step that is picked, or null for now.</param>
    public void Show(int? picked)
    {
        step = picked;
        InvalidateVisual();
    }

    protected override AutomationPeer OnCreateAutomationPeer() => new PaintedValuePeer(this, Say);

    protected override HitTestResult? HitTestCore(PointHitTestParameters hitTestParameters) =>
        Hole.Contains(hitTestParameters.HitPoint) ? null : new PointHitTestResult(this, hitTestParameters.HitPoint);

    protected override void OnDpiChanged(DpiScale oldDpi, DpiScale newDpi) => InvalidateVisual();

    private string Say()
    {
        if (step is not int picked || graph.Data is not { } data)
        {
            return "Now";
        }
        IEnumerable<string> numbers = Describe(picked).Select(l => $"{l.Name} {l.Value}");
        return string.Join(", ", numbers.Prepend(Format.Stamp(data.EndOf(picked), data.ToTheSecond)));
    }

    private void Pick(int wanted)
    {
        if (graph.Data != null)
        {
            Picked?.Invoke(this, Math.Max(0, Math.Min(wanted, graph.Data.Steps - 1)));
            (UIElementAutomationPeer.FromElement(this) as PaintedValuePeer)?.Changed();
        }
    }

    private void HoverAt(double? x)
    {
        hover = x;
        InvalidateVisual();
    }

    private double XOf(MouseEventArgs e) => Math.Max(0, Math.Min(graph.Plot.Right - 1, e.GetPosition(this).X));

    protected override void OnMouseLeftButtonDown(MouseButtonEventArgs e)
    {
        Focus();
        CaptureMouse();
        Pick(graph.StepAt(XOf(e)));
        e.Handled = true;
    }

    protected override void OnMouseLeftButtonUp(MouseButtonEventArgs e) => ReleaseMouseCapture();

    protected override void OnMouseMove(MouseEventArgs e)
    {
        HoverAt(XOf(e));
        if (IsMouseCaptured && graph.StepAt(XOf(e)) is int under && under != step)
        {
            Pick(under);
        }
    }

    protected override void OnMouseLeave(MouseEventArgs e) => HoverAt(null);

    protected override void OnKeyDown(KeyEventArgs e)
    {
        int by = e.Key switch
        {
            Key.Left => -1,
            Key.Right => 1,
            Key.PageUp => -Page,
            Key.PageDown => Page,
            _ => 0,
        };
        if (by != 0)
        {
            Pick((step ?? graph.StepAt(graph.Plot.Right - 1)) + by);
            e.Handled = true;
        }
    }

    protected override void OnGotKeyboardFocus(KeyboardFocusChangedEventArgs e) => InvalidateVisual();

    protected override void OnLostKeyboardFocus(KeyboardFocusChangedEventArgs e) => InvalidateVisual();

    protected override void OnRender(DrawingContext drawingContext)
    {
        if (graph.Data is not { } data || ActualWidth < 60 || ActualHeight < 60)
        {
            return;
        }
        Rect plot = graph.Plot;
        if (step is int picked)
        {
            double x = graph.XOf(data.From + (picked + .5) * data.Step);
            if (x >= plot.Left && x <= plot.Right)
            {
                DrawLine(drawingContext, Palette.Ink, Math.Max(0, x - 1), 2);
            }
        }
        if (IsKeyboardFocused && InputManager.Current.MostRecentInputDevice is KeyboardDevice)
        {
            drawingContext.DrawRectangle(null, FocusEdge, new Rect(1, 1, Math.Max(0, plot.Width - 2), Math.Max(0, plot.Height - 2)));
        }
        if (hover is double at)
        {
            DrawLine(drawingContext, HoverLine, at, 1);
            int under = graph.StepAt(at);
            IReadOnlyList<TipLine> lines = Describe(under);
            if (lines.Count > 0)
            {
                DrawBox(drawingContext, at, Format.Stamp(data.EndOf(under), data.ToTheSecond), lines);
            }
        }
    }

    /// <summary>A line from the top of the graph to its bottom, but not across what is <see cref="Below"/>.</summary>
    private void DrawLine(DrawingContext context, Brush color, double left, double width)
    {
        Rect hole = Hole;
        double top = left + width > hole.Left && left < hole.Right ? hole.Bottom : graph.Plot.Top;
        context.DrawRectangle(color, null, new Rect(left, top, width, Math.Max(0, graph.Plot.Bottom - top)));
    }

    private void DrawBox(DrawingContext context, double at, string title, IReadOnlyList<TipLine> lines)
    {
        const double MaxWidth = 270;
        const double LineHeight = 18;
        const double Header = 27;
        const double Padding = 10;
        const double Away = 14; // from the pointer
        double width = Math.Min(ActualWidth, MaxWidth);
        double height = Header + 7 + lines.Count * LineHeight;
        double left = at + Away + width > ActualWidth ? Math.Max(0, at - Away - width) : at + Away;
        double top = Math.Max(0, Math.Min(6, ActualHeight - height));
        context.DrawRoundedRectangle(Palette.Tip, BoxEdge, new Rect(left, top, width, height), 5, 5);
        context.DrawText(Painting.Text(this, title, 12.5, Palette.Ink, bold: true), new Point(left + Padding, top + 6));
        for (int i = 0; i < lines.Count; i++)
        {
            TipLine line = lines[i];
            double y = top + Header + i * LineHeight;
            Brush ink = line.Color == null ? Palette.Dim : Palette.Ink;
            if (line.Color != null)
            {
                context.DrawRoundedRectangle(line.Color, null, new Rect(left + Padding, y + 4, 9, 9), 2, 2);
            }
            FormattedText value = Painting.Text(this, line.Value, 12, ink);
            context.DrawText(value, new Point(left + width - Padding - value.Width, y));
            FormattedText name = Painting.Text(this, line.Name, 12, ink);
            name.MaxTextWidth = Math.Max(20, width - 50 - value.Width);
            name.MaxLineCount = 1;
            name.Trimming = TextTrimming.CharacterEllipsis;
            context.DrawText(name, new Point(left + (line.Color == null ? 34 : 25), y));
        }
    }
}
