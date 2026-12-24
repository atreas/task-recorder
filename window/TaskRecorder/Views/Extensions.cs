using System;
using System.Collections.Generic;
using System.Linq;
using System.Windows;
using System.Windows.Automation.Peers;
using System.Windows.Controls;
using System.Windows.Media;
using TaskRecorder.Controls;
using TaskRecorder.Model;

namespace TaskRecorder.Views;

/// <summary>What several parts of the window need.</summary>
internal static class Extensions
{
    public static void SetVisible(this UIElement element, bool visible) =>
        element.Visibility = visible ? Visibility.Visible : Visibility.Collapsed;

    /// <summary>Changes a text, and has screen readers read it out if it is marked as a live setting.</summary>
    public static void Announce(this TextBlock block, string text)
    {
        if (block.Text != text)
        {
            block.Text = text;
            UIElementAutomationPeer.FromElement(block)?.RaiseAutomationEvent(AutomationEvents.LiveRegionChanged);
        }
    }

    /// <summary>What is equal always stays in the same order.</summary>
    public static IEnumerable<T> HighestFirst<T>(this IEnumerable<T> groups, Metric metric, int step)
        where T : Group =>
        groups
            .OrderByDescending(g => g.At(metric, step))
            .ThenByDescending(g => g.At(Metric.Memory, step))
            .ThenBy(g => g.Key, StringComparer.Ordinal);

    /// <summary>The line of a list that an event comes from, or null.</summary>
    public static Row? FindRow(this object source)
    {
        var at = source as DependencyObject;
        while (at is not (null or ListBoxItem))
        {
            at = at is Visual ? VisualTreeHelper.GetParent(at) : LogicalTreeHelper.GetParent(at);
        }
        return (at as ListBoxItem)?.DataContext as Row;
    }
}
