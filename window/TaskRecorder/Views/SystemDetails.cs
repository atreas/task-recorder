using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Controls;
using System.Windows.Controls.Primitives;
using TaskRecorder.Controls;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Views;

/// <summary>Below the graph while nothing is chosen: a quarter of the space for each metric.</summary>
public sealed class SystemDetails : UniformGrid
{
    private const double HeadingHeight = 26;
    private const double LineHeight = 19.4;
    private const double Gap = 18;

    private readonly IReadOnlyList<FactTable> tables;
    private Scene? scene;

    public SystemDetails()
    {
        Rows = Columns = 2;
        Margin = new Thickness(0, 0, -Gap, 0);
        tables = [.. Metrics.All.Select(AddQuarter)];
        SizeChanged += (_, _) => Fill();
    }

    public void Show(Scene scene)
    {
        this.scene = scene;
        Fill();
    }

    /// <summary>Shows as many lines as there is room for.</summary>
    private void Fill()
    {
        const int AtLeast = 3;
        if (scene == null)
        {
            return;
        }
        int room = Math.Max(AtLeast, (int)((ActualHeight / Rows - HeadingHeight) / LineHeight));
        var facts = new SystemFacts(scene);
        foreach (Metric metric in Metrics.All)
        {
            tables[(int)metric].Show([.. facts.For(metric).Take(room)]);
        }
    }

    private FactTable AddQuarter(Metric metric)
    {
        var heading = new StackPanel { Orientation = Orientation.Horizontal, Margin = new Thickness(0, 0, 0, 2) };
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
        heading.Children.Add(new TextBlock { Text = metric.Name(), FontWeight = FontWeights.SemiBold });
        var table = new FactTable(GridLength.Auto, new GridLength(1, GridUnitType.Star))
        {
            Numbers = true,
            Margin = new Thickness(0, 0, 2, 0),
        };
        var quarter = new StackPanel { Margin = new Thickness(0, 0, Gap, 0), ClipToBounds = true };
        quarter.Children.Add(heading);
        quarter.Children.Add(table);
        Children.Add(quarter);
        return table;
    }
}
