using System;
using System.Collections.Generic;
using System.Windows;
using System.Windows.Controls;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>A line of a <see cref="FactTable"/>.</summary>
public sealed class Fact(params string[] cells)
{
    public IReadOnlyList<string> Cells { get; } = cells;

    public string? Tip { get; set; }
}

/// <summary>
/// Lines of text in columns. The cells are kept and only change their text,
/// because this happens every second.
/// </summary>
public sealed class FactTable : Grid
{
    private readonly List<FrameworkElement> cells = [];

    public FactTable(params GridLength[] columns)
    {
        foreach (GridLength width in columns)
        {
            ColumnDefinitions.Add(new ColumnDefinition { Width = width });
        }
    }

    /// <summary>Whether long texts continue on the next line.</summary>
    public bool Wrap { get; set; }

    /// <summary>Whether the columns after the first hold numbers. They are set to the right.</summary>
    public bool Numbers { get; set; }

    public void Show(IReadOnlyList<Fact> facts)
    {
        int columns = ColumnDefinitions.Count;
        while (cells.Count < facts.Count * columns)
        {
            AddRow();
        }
        for (int i = 0; i < cells.Count; i++)
        {
            Fact? fact = i / columns < facts.Count ? facts[i / columns] : null;
            string text = fact?.Cells[i % columns] ?? "";
            FrameworkElement cell = cells[i];
            if (cell is NumberText number)
            {
                number.Text = text;
            }
            else
            {
                ((TextBlock)cell).Text = text;
            }
            if (!Equals(cell.ToolTip, fact?.Tip))
            {
                cell.ToolTip = fact?.Tip;
            }
            cell.Visibility = fact != null ? Visibility.Visible : Visibility.Collapsed;
        }
    }

    private void AddRow()
    {
        int row = RowDefinitions.Count;
        RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        for (int column = 0; column < ColumnDefinitions.Count; column++)
        {
            FrameworkElement cell = Numbers && column > 0 ? new NumberText() : MakeText(first: column == 0);
            cell.Margin = new Thickness(column == 0 ? 0 : 10, 1, 0, 1);
            SetRow(cell, row);
            SetColumn(cell, column);
            Children.Add(cell);
            cells.Add(cell);
        }
    }

    private TextBlock MakeText(bool first) =>
        new()
        {
            Foreground = first ? Palette.Dim : Palette.Ink,
            TextTrimming = TextTrimming.CharacterEllipsis,
            TextWrapping = Wrap && !first ? TextWrapping.Wrap : TextWrapping.NoWrap,
        };
}
