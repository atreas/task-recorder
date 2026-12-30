using System;
using System.Windows;
using System.Windows.Media;
using System.Windows.Threading;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>
/// A chart whose lines follow the present. They are drawn once per update and
/// kept as a picture, which is slid to the left in between. That costs far less
/// than drawing curves again for every small shift.
/// </summary>
public abstract class FlowingChart : FrameworkElement
{
    private readonly DispatcherTimer mover = new(DispatcherPriority.Render);
    private readonly TranslateTransform shift = new();
    private double drawnAt; // the time that was at the right edge when the lines were drawn
    private double pixelsPerMs;

    protected FlowingChart()
    {
        Lines.Transform = shift;
        Frame.Children.Add(Lines);
        AddVisualChild(Frame);
        mover.Tick += (_, _) => Move();
        IsVisibleChanged += (_, _) =>
        {
            if (!IsVisible)
            {
                Halt();
            }
        };
    }

    /// <summary>The time from the left edge to the right, in ms.</summary>
    public long Span { get; set; } = 60_000;

    /// <summary>How far the right edge stays behind the present, in ms.</summary>
    public long Lag { get; set; }

    /// <summary>Whether time goes on. If not, the right edge is at <see cref="StillAt"/>.</summary>
    public bool Flowing { get; set; }

    public double StillAt { get; set; }

    /// <summary>How the lines look.</summary>
    public Appearance Appearance { get; set; } = new();

    /// <summary>The time at the right edge.</summary>
    public double Edge => Flowing ? Painting.Now() - Lag : StillAt;

    /// <summary>The time that was at the right edge when the lines were last drawn.</summary>
    protected double DrawnAt => drawnAt;

    protected double PixelsPerMs => pixelsPerMs;

    /// <summary>How far the lines have moved since they were drawn.</summary>
    protected double Shifted => -shift.X;

    /// <summary>Clips <see cref="Lines"/>.</summary>
    protected ContainerVisual Frame { get; } = new();

    protected DrawingVisual Lines { get; } = new();

    protected override int VisualChildrenCount => 1;

    protected override Visual GetVisualChild(int index) => Frame;

    /// <summary>Draws everything again. Has to be called after a property has changed.</summary>
    public abstract void Refresh();

    /// <summary>Lets the lines rest until the next <see cref="Refresh"/>.</summary>
    public void Halt() => mover.Stop();

    protected override void OnRenderSizeChanged(SizeChangedInfo sizeInfo) => Refresh();

    protected override void OnDpiChanged(DpiScale oldDpi, DpiScale newDpi) => Refresh();

    protected override void OnPropertyChanged(DependencyPropertyChangedEventArgs e)
    {
        base.OnPropertyChanged(e);
        if (e.Property == Magnifier.ScaleProperty)
        {
            Refresh();
        }
    }

    /// <summary>
    /// Slides the lines by whole pixels. In between, the picture would have to be
    /// resampled, and its lines would get sharp and blurred in turns.
    /// </summary>
    protected virtual void Move()
    {
        double pixels = Painting.PixelsPerUnit(this);
        shift.X = Math.Round((drawnAt - Edge) * pixelsPerMs * pixels) / pixels;
    }

    /// <summary>
    /// Has to be called right before the lines are drawn. From then on they move
    /// as often as they get a pixel further. WPF's own animations would draw at
    /// the full rate of the screen however slow they are.
    /// </summary>
    protected void BeginLines(double width)
    {
        const double Fastest = 33; // ms
        const double Slowest = 1000;
        drawnAt = Edge;
        pixelsPerMs = width / Span;
        shift.X = 0;
        CacheLines();
        if (!Flowing)
        {
            mover.Stop();
            return;
        }
        double every = 1 / (pixelsPerMs * Painting.PixelsPerUnit(this));
        var interval = TimeSpan.FromMilliseconds(Math.Max(Fastest, Math.Min(Slowest, every)));
        if (mover.Interval != interval)
        {
            mover.Interval = interval;
        }
        mover.Start();
    }

    private void CacheLines()
    {
        double scale = Painting.PixelsPerUnit(this);
        if (Lines.CacheMode is not BitmapCache cache || cache.RenderAtScale != scale)
        {
            Lines.CacheMode = new BitmapCache(scale);
        }
    }
}
