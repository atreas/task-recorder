using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Controls;
using TaskRecorder.Controls;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Views;

/// <summary>
/// Below the graph while nothing is chosen: two metrics side by side in a row.
/// The last one has a row for itself, with the graphics cards next to it.
/// </summary>
public sealed class SystemDetails : Grid
{
    private const double HeadingHeight = 26;
    private const double LineHeight = 19.4;
    private const double Gap = 18;

    private readonly IReadOnlyList<FactTable> tables; // by metric
    private readonly FactTable cards = NewTable();
    private Scene? scene;

    public SystemDetails()
    {
        Margin = new Thickness(0, 0, -Gap, 0);
        ClipToBounds = true;
        ColumnDefinitions.Add(new ColumnDefinition());
        ColumnDefinitions.Add(new ColumnDefinition());
        for (int row = 0; row <= RowOf(Metric.Gpu); row++)
        {
            RowDefinitions.Add(new RowDefinition());
        }
        tables = [.. Metrics.All.Select(_ => NewTable())];
        foreach (Metric metric in Metrics.All.Where(m => m != Metric.Gpu))
        {
            Add(Heading(metric), tables[(int)metric], RowOf(metric), (int)metric % 2);
        }
        Add(Heading(Metric.Gpu), cards, RowOf(Metric.Gpu), column: 0);
        Add(new Border { Height = HeadingHeight }, tables[(int)Metric.Gpu], RowOf(Metric.Gpu), column: 1);
        SizeChanged += (_, _) => Fill();
    }

    private static int RowOf(Metric metric) => (int)metric / 2;

    public void Show(Scene scene)
    {
        this.scene = scene;
        Fill();
    }

    /// <summary>Shows as many lines as there is room for. The GPU needs the fewest.</summary>
    private void Fill()
    {
        const int MostForGpu = 3;
        const int ShareOfGpu = 4;
        if (scene == null)
        {
            return;
        }
        int last = RowDefinitions.Count - 1;
        int room = (int)((ActualHeight - HeadingHeight * RowDefinitions.Count) / LineHeight);
        int forGpu = Math.Max(1, Math.Min(MostForGpu, room / ShareOfGpu));
        int forOthers = Math.Max(1, (room - forGpu) / last);
        foreach (RowDefinition row in RowDefinitions)
        {
            row.Height = new GridLength(HeadingHeight + LineHeight * (row == RowDefinitions[last] ? forGpu : forOthers), GridUnitType.Star);
        }
        var facts = new SystemFacts(scene);
        foreach (Metric metric in Metrics.All.Where(m => m != Metric.Gpu))
        {
            tables[(int)metric].Show([.. facts.For(metric).Take(forOthers)]);
        }
        Fact[] gpu = [.. facts.For(Metric.Gpu).Take(forGpu)];
        Fact[] each = [.. facts.Gpus().Take(forGpu)]; // only known for the present
        cards.Show(each.Length > 0 ? each : gpu);
        tables[(int)Metric.Gpu].Show(each.Length > 0 ? gpu : []);
    }

    private void Add(FrameworkElement heading, FactTable table, int row, int column)
    {
        var part = new StackPanel { Margin = new Thickness(0, 0, Gap, 0), ClipToBounds = true };
        part.Children.Add(heading);
        part.Children.Add(table);
        SetRow(part, row);
        SetColumn(part, column);
        Children.Add(part);
    }

    private static FactTable NewTable() =>
        new(GridLength.Auto, new GridLength(1, GridUnitType.Star)) { Numbers = true, Margin = new Thickness(0, 0, 2, 0) };

    private static StackPanel Heading(Metric metric)
    {
        var heading = new StackPanel { Orientation = Orientation.Horizontal, Height = HeadingHeight };
        heading.Children.Add(
            new Border
            {
                Width = 4,
                Height = 14,
                CornerRadius = new CornerRadius(2),
                Background = Palette.Of(metric),
                Margin = new Thickness(0, 1, 7, 0),
            }
        );
        heading.Children.Add(
            new TextBlock
            {
                Text = metric.Name(),
                FontWeight = FontWeights.SemiBold,
                VerticalAlignment = VerticalAlignment.Center,
            }
        );
        return heading;
    }
}
