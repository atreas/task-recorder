using System;
using System.Collections.Generic;
using System.Collections.ObjectModel;
using System.ComponentModel;
using System.Linq;
using System.Runtime.CompilerServices;
using System.Windows.Media;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder;

/// <summary>Tells WPF about properties, but only when they really change.</summary>
public abstract class Observable : INotifyPropertyChanged
{
    public event PropertyChangedEventHandler? PropertyChanged;

    protected void Set<T>(ref T field, T value, [CallerMemberName] string name = "")
    {
        if (!EqualityComparer<T>.Default.Equals(field, value))
        {
            field = value;
            PropertyChanged?.Invoke(this, new PropertyChangedEventArgs(name));
        }
    }
}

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
public sealed class Row : Observable
{
    private ImageSource? icon;
    private string name = "";
    private string about = "";
    private string spoken = "";
    private string value = "";

    public string Key { get; set; } = "";

    /// <summary>The program file, if it is on the Windows side.</summary>
    public string? Exe { get; set; }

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

    /// <summary>The whole line for screen readers, and for the tooltip.</summary>
    public string Spoken
    {
        get => spoken;
        set => Set(ref spoken, value);
    }

    public string Value
    {
        get => value;
        set => Set(ref this.value, value);
    }

    /// <summary>A number for each of <see cref="Metrics.All"/>.</summary>
    public IReadOnlyList<Cell> Cells { get; } = [.. Metrics.All.Select(_ => new Cell())];

    /// <summary>Fills the cells with what a group used.</summary>
    /// <param name="highest">What gets the strongest shade, for each metric.</param>
    public void ShowNumbers(Group group, int step, IReadOnlyList<double> highest)
    {
        foreach (Metric metric in Metrics.All)
        {
            double least = metric == Metric.Cpu ? 5 : .5; // that is not shown as 0
            double amount = group.At(metric, step);
            bool something = amount >= least;
            Brush shade =
                something && group.Key != Group.CacheKey
                    ? Palette.Tint(metric, .06 + .62 * Math.Sqrt(Math.Min(1, amount / highest[(int)metric])))
                    : Brushes.Transparent;
            Cells[(int)metric].Show(something ? Format.Amount(metric, amount) : "", shade);
        }
    }

    /// <summary>
    /// Puts groups into a list. The rows keep their places and change their
    /// content, which is cheaper than moving them around.
    /// </summary>
    public static void Fill(ObservableCollection<Row> rows, IReadOnlyList<Group> groups, Action<Row, Group> show)
    {
        for (int i = 0; i < groups.Count; i++)
        {
            bool isNew = i == rows.Count;
            Row row = isNew ? new Row() : rows[i];
            row.Key = groups[i].Key;
            show(row, groups[i]);
            if (isNew)
            {
                rows.Add(row);
            }
        }
        while (rows.Count > groups.Count)
        {
            rows.RemoveAt(rows.Count - 1);
        }
    }

    /// <summary>Returns the position of a key, or -1.</summary>
    public static int Find(IEnumerable<Row> rows, string? key) =>
        rows.Select((row, i) => (row.Key, i)).Where(r => r.Key == key).Select(r => r.i).DefaultIfEmpty(-1).First();
}
