using System;
using System.Windows;
using System.Windows.Automation.Peers;
using System.Windows.Media;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>
/// A text at the right edge of its space, that may change every second. Unlike
/// a text block it never asks for more space, so nothing around it has to be
/// laid out again.
/// </summary>
public sealed class NumberText : FrameworkElement
{
    private const double TextSize = 13;

    private static readonly TextCache Texts = new(TextSize, Palette.Ink);

    private string text = "";

    public string Text
    {
        get => text;
        set
        {
            if (value != text)
            {
                text = value;
                InvalidateVisual();
            }
        }
    }

    protected override AutomationPeer OnCreateAutomationPeer() => new PaintedPeer(this, () => text);

    protected override void OnDpiChanged(DpiScale oldDpi, DpiScale newDpi) => InvalidateVisual();

    protected override Size MeasureOverride(Size availableSize) => new(0, Math.Ceiling(TextSize * 1.33));

    protected override void OnRender(DrawingContext drawingContext)
    {
        if (text.Length > 0 && ActualWidth > 0)
        {
            Texts.DrawRight(drawingContext, this, text, ActualWidth, ActualHeight, mostWidth: ActualWidth);
        }
    }
}
