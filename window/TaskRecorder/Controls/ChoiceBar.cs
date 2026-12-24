using System;
using System.Collections.Generic;
using System.Windows.Controls;

namespace TaskRecorder.Controls;

/// <summary>Buttons in a row, of which one is always pressed.</summary>
public sealed class ChoiceBar : StackPanel
{
    private readonly string group = Guid.NewGuid().ToString("N");
    private int index;

    public ChoiceBar() => Orientation = Orientation.Horizontal;

    /// <summary>Raised when the user chooses, not when the program does.</summary>
    public event EventHandler? Chosen;

    public int Index
    {
        get => index;
        set
        {
            index = value;
            ((RadioButton)Children[value]).IsChecked = true;
        }
    }

    public void Offer(IEnumerable<string> names)
    {
        foreach (string name in names)
        {
            int position = Children.Count;
            var button = new RadioButton
            {
                Content = name,
                GroupName = group,
                IsChecked = position == index,
            };
            button.Checked += (_, _) =>
            {
                if (index != position)
                {
                    index = position;
                    Chosen?.Invoke(this, EventArgs.Empty);
                }
            };
            Children.Add(button);
        }
    }
}
