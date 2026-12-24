using System.Windows;
using System.Windows.Automation;
using System.Windows.Controls;
using System.Windows.Documents;
using System.Windows.Media;
using TaskRecorder.Model;
using TaskRecorder.Theme;

namespace TaskRecorder.Controls;

/// <summary>Says when something happened, what, and who did it. A click goes there.</summary>
public sealed class IncidentButton : Button
{
    public IncidentButton(Incident incident)
    {
        Incident = incident;
        Margin = new Thickness(0, 0, 6, 4);
        Padding = new Thickness(9, 4, 9, 5);
        HorizontalContentAlignment = HorizontalAlignment.Left;
        SetResourceReference(StyleProperty, typeof(Button));

        string time = Format.Stamp(incident.Start, seconds: false);
        Brush color = incident.Color is Metric metric ? Palette.Of(metric) : Palette.Danger;
        var text = new TextBlock { TextTrimming = TextTrimming.CharacterEllipsis };
        text.Inlines.Add(new Run(time + "  ") { FontWeight = FontWeights.SemiBold });
        text.Inlines.Add(new Run(incident.Description));
        if (!string.IsNullOrEmpty(incident.Name))
        {
            text.Inlines.Add(new Run("  " + incident.Name) { Foreground = Palette.Dim });
        }
        var content = new StackPanel { Orientation = Orientation.Horizontal };
        content.Children.Add(
            new Border
            {
                Width = 9,
                Height = 9,
                CornerRadius = new CornerRadius(2),
                Background = color,
                Margin = new Thickness(0, 1, 7, 0),
            }
        );
        content.Children.Add(text);
        Content = content;
        AutomationProperties.SetName(this, $"{time} {incident.Description} {incident.Name}");
    }

    public Incident Incident { get; }
}
