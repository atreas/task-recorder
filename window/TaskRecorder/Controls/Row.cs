using System;
using System.Collections.Generic;
using System.Collections.ObjectModel;
using System.ComponentModel;
using System.Linq;
using System.Runtime.CompilerServices;
using System.Windows.Controls;
using System.Windows.Media;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>A number in the list, on a background that shows how high it is.</summary>
public sealed class Cell
{
    public event EventHandler? Changed;

    public string Text { get; private set; } = "";

    public Brush Shade { get; private set; } = Brushes.Transparent;

    public void Show(string text, Brush shade)
    {
        if (text != Text || shade != Shade)
        {
            (Text, Shade) = (text, shade);
            Changed?.Invoke(this, EventArgs.Empty);
        }
    }
}

/// <summary>A line of one of the two lists.</summary>
public sealed class Row : INotifyPropertyChanged
{
    private ImageSource? icon;
    private string name = "";
    private string about = "";
    private string value = "";

    public event PropertyChangedEventHandler? PropertyChanged;

    public string Key { get; set; } = "";

    /// <summary>What tells it from others with the same name.</summary>
    public string Id { get; set; } = "";

    /// <summary>The program's file, if it is on the Windows side.</summary>
    public string? WindowsFile { get; set; }

    public string? Command { get; set; }

    public ImageSource? Icon
    {
        get => icon;
        set => Set(ref icon, value);
    }

    public string Name
    {
        get => name;
        set => Set(ref name, value);
    }

    public string About
    {
        get => about;
        set => Set(ref about, value);
    }

    /// <summary>The only number of a line that has no cells.</summary>
    public string Value
    {
        get => value;
        set => Set(ref this.value, value);
    }

    /// <summary>A number for each of <see cref="Metrics.All"/>.</summary>
    public IReadOnlyList<Cell> Cells { get; } = [.. Metrics.All.Select(_ => new Cell())];

    /// <summary>The whole line in words. Screen readers say it, and the tooltip shows it.</summary>
    public override string ToString()
    {
        IEnumerable<string> numbers = Metrics.All.Where(m => Cells[(int)m].Text.Length > 0).Select(m => $"{m.Name()} {Cells[(int)m].Text}");
        return string.Join(", ", new[] { Name, Id, About, Value }.Where(t => t.Length > 0).Concat(numbers));
    }

    /// <summary>Fills the cells with what a group used.</summary>
    /// <param name="highest">What gets the strongest shade, for each metric.</param>
    public void ShowNumbers(Group group, int step, IReadOnlyList<double> highest)
    {
        foreach (Metric metric in Metrics.All)
        {
            double least = metric is Metric.Cpu or Metric.Gpu ? 5 : .5; // that is not shown as 0
            double amount = group.At(metric, step);
            bool something = amount >= least;
            Brush shade =
                something && group.Key != Group.CacheKey
                    ? Palette.Tint(metric, .06 + .62 * Math.Sqrt(Math.Min(1, amount / highest[(int)metric])))
                    : Brushes.Transparent;
            Cells[(int)metric].Show(something ? Format.Amount(metric, amount) : "", shade);
        }
    }

    private void Set<T>(ref T field, T to, [CallerMemberName] string property = "")
    {
        if (!EqualityComparer<T>.Default.Equals(field, to))
        {
            field = to;
            PropertyChanged?.Invoke(this, new PropertyChangedEventArgs(property));
        }
    }
}

/// <summary>
/// The lines of a list box. They keep their places and change their content,
/// which is cheaper than moving them around.
/// </summary>
public sealed class RowList
{
    private readonly ObservableCollection<Row> rows = [];
    private readonly ListBox list;
    private bool filling; // the program changes the selection, not the user

    public RowList(ListBox list)
    {
        this.list = list;
        list.ItemsSource = rows;
        list.SelectionChanged += (_, _) =>
        {
            if (!filling && list.SelectedItem is Row row)
            {
                Selected?.Invoke(this, row);
            }
        };
    }

    /// <summary>The user has selected a line, with the mouse or the keyboard.</summary>
    public event EventHandler<Row>? Selected;

    public int Count => rows.Count;

    public Row this[int index] => rows[index];

    /// <summary>Returns the position of a key, or -1.</summary>
    public int Find(string? key)
    {
        for (int i = 0; i < rows.Count; i++)
        {
            if (rows[i].Key == key)
            {
                return i;
            }
        }
        return -1;
    }

    /// <summary>Shows a line per group.</summary>
    /// <param name="selected">The key of the line that is selected, or null.</param>
    public void Fill<T>(IReadOnlyList<T> groups, string? selected, Action<Row, T> show)
        where T : Group
    {
        filling = true;
        for (int i = 0; i < groups.Count; i++)
        {
            Row row = i < rows.Count ? rows[i] : new Row();
            row.Key = groups[i].Key;
            show(row, groups[i]);
            if (i == rows.Count)
            {
                rows.Add(row);
            }
        }
        while (rows.Count > groups.Count)
        {
            rows.RemoveAt(rows.Count - 1);
        }
        Select(Find(selected));
        filling = false;
    }

    /// <summary>The keyboard focus has to follow, because the arrow keys go on from there.</summary>
    private void Select(int index)
    {
        bool hasFocus = list.IsKeyboardFocusWithin;
        list.SelectedIndex = index;
        if (
            hasFocus
            && index >= 0
            && list.ItemContainerGenerator.ContainerFromIndex(index) is ListBoxItem { IsKeyboardFocused: false } item
        )
        {
            item.Focus();
        }
    }

    public void ScrollTo(int index)
    {
        if (index >= 0 && index < rows.Count)
        {
            list.ScrollIntoView(rows[index]);
        }
    }
}
