using System.Linq;
using System.Windows;
using System.Windows.Automation.Peers;
using System.Windows.Controls;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>
/// The current value of a metric above the graph. It is also the legend, and
/// the button that hides and shows the line.
/// </summary>
public sealed class MetricChip : SwitchButton
{
    private readonly Border mark = new() { Height = 4, CornerRadius = new CornerRadius(2) };
    private readonly TextBlock name = new();
    private readonly TextBlock value = new() { FontWeight = FontWeights.SemiBold, HorizontalAlignment = HorizontalAlignment.Left };
    private readonly TextBlock detail = new()
    {
        FontSize = 11.5,
        Foreground = Palette.Dim,
        TextTrimming = TextTrimming.CharacterEllipsis,
    };

    public MetricChip(Metric metric)
    {
        Metric = metric;
        SetResourceReference(StyleProperty, "Chip");

        name.Text = metric.Name();
        var title = new StackPanel { Orientation = Orientation.Horizontal, VerticalAlignment = VerticalAlignment.Center };
        mark.Background = Palette.Of(metric);
        title.Children.Add(mark);
        title.Children.Add(name);

        var layout = new Grid();
        layout.ColumnDefinitions.Add(new ColumnDefinition());
        layout.ColumnDefinitions.Add(new ColumnDefinition { Width = GridLength.Auto });
        for (int i = 0; i < 3; i++)
        {
            layout.RowDefinitions.Add(new RowDefinition { Height = GridLength.Auto });
        }
        Grid.SetColumnSpan(detail, 2);
        layout.Children.Add(title);
        layout.Children.Add(value);
        layout.Children.Add(detail);
        Content = layout;
        SetSize(narrow: false, tight: false);
    }

    public Metric Metric { get; }

    /// <param name="narrow">Whether the value has to go below the name, because there is no room next to it.</param>
    /// <param name="tight">Whether there is hardly enough room even for that.</param>
    public void SetSize(bool narrow, bool tight)
    {
        mark.Width = tight ? 6 : 9;
        mark.Margin = new Thickness(0, 1, tight ? 3 : 5, 0);
        name.FontSize = tight ? 11.5 : 13;
        value.FontSize = tight ? 13 : 14.5;
        Padding = tight ? new Thickness(5, 5, 1, 6) : new Thickness(7, 5, 7, 6);
        Grid.SetRow(value, narrow ? 1 : 0);
        Grid.SetColumn(value, narrow ? 0 : 1);
        Grid.SetColumnSpan(value, narrow ? 2 : 1);
        Grid.SetRow(detail, narrow ? 2 : 1);
    }

    /// <param name="now">The value.</param>
    /// <param name="part">How much that is, or "".</param>
    /// <param name="averaged">Whether it is an average of the last seconds.</param>
    public void Show(string now, string part, bool averaged)
    {
        value.Text = now;
        detail.Text = part;
        string tip = part.Length == 0 ? now : $"{now}, {part}";
        ToolTip = tip + (averaged ? "\nAverage of the last 5 seconds" : "") + "\nClick to show or hide this line";
    }

    protected override AutomationPeer OnCreateAutomationPeer() => new Peer(this);

    private sealed class Peer(MetricChip chip) : ToggleButtonAutomationPeer(chip)
    {
        protected override string GetNameCore() =>
            string.Join(", ", new[] { chip.Metric.Name(), chip.value.Text, chip.detail.Text }.Where(t => t.Length > 0));

        protected override string GetHelpTextCore() => "Shows or hides its line in the graph";
    }
}
