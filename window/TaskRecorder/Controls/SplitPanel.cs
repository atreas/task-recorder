using System;
using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using System.Windows.Input;

namespace TaskRecorder.Controls;

/// <summary>
/// Two parts with a bar in between. Moving the bar resizes them, and a part that
/// gets too small for its content disappears. It comes back by moving the bar
/// away from the edge again, or by clicking on it.
/// </summary>
public sealed class SplitPanel : Panel
{
    private const double BarWidth = 10;

    private readonly Thumb bar = new();
    private double share = .5;
    private UIElement? only;
    private Orientation orientation;
    private bool moved; // since the button was pressed

    public SplitPanel()
    {
        Orientation = Orientation.Horizontal;
        SetZIndex(bar, 1);
        Children.Add(bar); // the parts come after it
        bar.DragStarted += (_, _) => moved = false;
        bar.DragDelta += (_, e) => Drag(IsRow ? e.HorizontalChange : e.VerticalChange);
        bar.DragCompleted += (_, _) =>
        {
            if (!moved && Share is 0 or 1)
            {
                Share = UsualShare;
            }
            Changed?.Invoke(this, EventArgs.Empty);
        };
        bar.MouseDoubleClick += (_, _) => Move(UsualShare);
        bar.KeyDown += OnBarKeyDown;
    }

    /// <summary>The user has given the parts another size, or let one of them disappear or come back.</summary>
    public event EventHandler? Changed;

    /// <summary>Horizontal puts the parts next to each other.</summary>
    public Orientation Orientation
    {
        get => orientation;
        set
        {
            orientation = value;
            bar.SetResourceReference(StyleProperty, IsRow ? "ColumnBar" : "RowBar");
        }
    }

    public double LeastFirst { get; set; }

    public double LeastSecond { get; set; }

    public double UsualShare { get; set; } = .5;

    /// <summary>What a screen reader calls the bar.</summary>
    public string BarName
    {
        get => AutomationProperties.GetName(bar);
        set => AutomationProperties.SetName(bar, value);
    }

    /// <summary>How much of the space the first part gets. At 0 it has disappeared, and at 1 the second one has.</summary>
    public double Share
    {
        get => share;
        set
        {
            share = Math.Max(0, Math.Min(1, value));
            ShowParts();
        }
    }

    /// <summary>The part that has everything to itself for now, or null.</summary>
    public UIElement? Only
    {
        get => only;
        set
        {
            only = value;
            ShowParts();
        }
    }

    public bool IsBarFocused => bar.IsKeyboardFocused;

    private bool IsRow => Orientation == Orientation.Horizontal;

    private UIElement First => Children[1];

    private UIElement Second => Children[2];

    private double Room => Math.Max(0, (IsRow ? ActualWidth : ActualHeight) - BarWidth);

    public bool Shows(UIElement part) =>
        only != null ? part == only
        : part == First ? share > 0
        : share < 1;

    /// <summary>
    /// The size of the first part when the bar is moved: 0 or all of the room if
    /// one of them would only get half of what it needs.
    /// </summary>
    public static double Settle(double wanted, double room, double leastFirst, double leastSecond) =>
        wanted < leastFirst / 2 ? 0
        : room - wanted < leastSecond / 2 ? room
        : Fit(wanted, room, leastFirst, leastSecond);

    /// <summary>The size of the first part when both are visible. If the room is too small, both get less.</summary>
    public static double Fit(double wanted, double room, double leastFirst, double leastSecond)
    {
        double least = leastFirst + leastSecond;
        return least >= room
            ? Math.Round(least > 0 ? room * leastFirst / least : 0)
            : Math.Round(Math.Max(leastFirst, Math.Min(room - leastSecond, wanted)));
    }

    protected override Size MeasureOverride(Size availableSize)
    {
        (Rect first, Rect middle, Rect second) = Places(availableSize);
        First.Measure(first.Size);
        bar.Measure(middle.Size);
        Second.Measure(second.Size);
        return new Size(0, 0); // it takes what it gets
    }

    protected override Size ArrangeOverride(Size finalSize)
    {
        (Rect first, Rect middle, Rect second) = Places(finalSize);
        First.Arrange(first);
        bar.Arrange(middle);
        Second.Arrange(second);
        return finalSize;
    }

    private void ShowParts()
    {
        if (Children.Count < 3) // they are not there yet
        {
            return;
        }
        foreach (UIElement part in new[] { First, Second })
        {
            part.Visibility = Shows(part) ? Visibility.Visible : Visibility.Collapsed;
        }
        bar.Visibility = only == null ? Visibility.Visible : Visibility.Collapsed;
        InvalidateMeasure();
    }

    private (Rect First, Rect Bar, Rect Second) Places(Size size)
    {
        double length = IsRow ? size.Width : size.Height;
        double across = IsRow ? size.Height : size.Width;
        Rect Place(double from, double to) =>
            IsRow ? new Rect(from, 0, Math.Max(0, to - from), across) : new Rect(0, from, across, Math.Max(0, to - from));
        if (only != null)
        {
            Rect all = Place(0, length);
            return (all, default, all);
        }
        double first = FirstOf(Math.Max(0, length - BarWidth));
        return (Place(0, first), Place(first, first + BarWidth), Place(first + BarWidth, length));
    }

    private double FirstOf(double room) => share is 0 or 1 ? share * room : Fit(share * room, room, LeastFirst, LeastSecond);

    private void Drag(double by)
    {
        if (by != 0 && Room > 0)
        {
            moved = true;
            double before = Share;
            Share = Settle(FirstOf(Room) + by, Room, LeastFirst, LeastSecond) / Room;
            if (Share is 0 or 1 != before is 0 or 1)
            {
                Changed?.Invoke(this, EventArgs.Empty); // or a part that comes back would be empty until the end
            }
        }
    }

    private void Move(double to)
    {
        Share = to;
        Changed?.Invoke(this, EventArgs.Empty);
    }

    private void OnBarKeyDown(object sender, KeyEventArgs e)
    {
        int direction =
            e.Key == (IsRow ? Key.Left : Key.Up) ? -1
            : e.Key == (IsRow ? Key.Right : Key.Down) ? 1
            : 0;
        if (direction != 0 && Room > 0)
        {
            Move(Next(FirstOf(Room), direction) / Room);
            e.Handled = true;
        }
    }

    /// <summary>Goes a little further. A part does not get smaller than it should be, but disappears.</summary>
    private double Next(double first, int direction)
    {
        const double Step = 20;
        bool larger = direction > 0;
        double room = Room;
        if (larger ? first == 0 : first >= room)
        {
            return Fit(larger ? 0 : room, room, LeastFirst, LeastSecond);
        }
        double next = Fit(first + direction * Step, room, LeastFirst, LeastSecond);
        return next != first ? next
            : larger ? room
            : 0;
    }
}
