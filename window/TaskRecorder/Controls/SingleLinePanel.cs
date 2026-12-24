using System;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Input;

namespace TaskRecorder.Controls;

/// <summary>Puts elements next to each other, and leaves out those that do not fit any more.</summary>
public sealed class SingleLinePanel : Panel
{
    protected override Size MeasureOverride(Size availableSize)
    {
        double width = 0;
        double height = 0;
        foreach (UIElement child in InternalChildren)
        {
            child.Measure(new Size(double.PositiveInfinity, availableSize.Height));
            width += child.DesiredSize.Width;
            height = Math.Max(height, child.DesiredSize.Height);
        }
        return new Size(Math.Min(width, availableSize.Width), height);
    }

    protected override Size ArrangeOverride(Size finalSize)
    {
        double left = 0;
        bool fits = true;
        foreach (UIElement child in InternalChildren)
        {
            Size size = child.DesiredSize;
            fits &= left + size.Width <= finalSize.Width;
            child.Arrange(fits ? new Rect(new Point(left, 0), size) : default);
            KeyboardNavigation.SetIsTabStop(child, fits); // what nobody can see should not get the focus
            left += size.Width;
        }
        return finalSize;
    }
}
