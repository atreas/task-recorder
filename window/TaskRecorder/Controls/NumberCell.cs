using System;
using System.Windows;
using System.Windows.Media;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>
/// Paints one <see cref="Cell"/> of the row that it is in. A hundred of these
/// change every second. As text blocks each change would lead to a new layout
/// of the list; this way only the cell itself is painted again.
/// </summary>
/// <remarks>Screen readers get the numbers from the row, see <see cref="Row.ToString"/>.</remarks>
public sealed class NumberCell : FrameworkElement
{
    private const double Overlap = 6; // the list leaves this much free on both sides
    private const double RightMargin = 14;

    private static readonly TextCache Texts = new(size: 13, Palette.Ink);

    private Cell? cell;
    private Metric metric;

    public NumberCell()
    {
        Margin = new Thickness(-Overlap, 0, -Overlap, 0);
        IsHitTestVisible = false;
        DataContextChanged += (_, _) => Watch();
    }

    public Metric Metric
    {
        get => metric;
        set
        {
            metric = value;
            Watch();
        }
    }

    private void Watch()
    {
        if (cell != null)
        {
            cell.Changed -= Repaint;
        }
        cell = (DataContext as Row)?.Cells[(int)metric];
        if (cell != null)
        {
            cell.Changed += Repaint;
        }
        InvalidateVisual();
    }

    private void Repaint(object sender, EventArgs e) => InvalidateVisual();

    protected override void OnDpiChanged(DpiScale oldDpi, DpiScale newDpi) => InvalidateVisual();

    protected override void OnRender(DrawingContext drawingContext)
    {
        if (cell is not { Text.Length: > 0 })
        {
            return;
        }
        drawingContext.DrawRectangle(cell.Shade, null, new Rect(RenderSize));
        Texts.DrawRight(drawingContext, this, cell.Text, ActualWidth - RightMargin, ActualHeight);
    }
}
