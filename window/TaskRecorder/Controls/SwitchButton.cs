using System;
using System.Windows.Controls.Primitives;

namespace TaskRecorder.Controls;

/// <summary>
/// A button that looks pressed while something is on. It does not change by
/// itself: whoever handles <see cref="Switched"/> decides what is on, and shows
/// that with <see cref="ToggleButton.IsChecked"/>.
/// </summary>
/// <remarks>A click is not enough to listen to, because there is none when a screen reader presses it.</remarks>
public class SwitchButton : ToggleButton
{
    public SwitchButton() => SetResourceReference(StyleProperty, typeof(ToggleButton));

    /// <summary>The user has pressed it.</summary>
    public event EventHandler? Switched;

    protected override void OnToggle() => Switched?.Invoke(this, EventArgs.Empty);
}
